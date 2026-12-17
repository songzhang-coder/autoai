//! 目标内长驻管道进程：承接网关 runtime.proc.*，stdin 由网关逐块写入，stdout / stderr 逐块回推，
//! 进程退出后回推退出码。供 Cursor ACP 这类 JSON-RPC over stdio 的代理进程使用。

use crate::Outbound;
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use serde_json::{json, Value};
use std::collections::HashMap;
use std::io::{Read, Write};
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::{Arc, Mutex};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};

/// 主进程退出后等待输出读尽的最长时间：后台孙进程继承了管道时按已读内容收尾。
const DRAIN_GRACE: Duration = Duration::from_secs(2);

struct LiveProc {
  stdin: Mutex<Option<ChildStdin>>,
  child: Arc<Mutex<Child>>,
}

/// 管道进程表，按网关 procId 索引。
pub struct ProcHub {
  procs: Arc<Mutex<HashMap<String, Arc<LiveProc>>>>,
}

impl ProcHub {
  pub fn new() -> Self {
    Self {
      procs: Arc::new(Mutex::new(HashMap::new())),
    }
  }

  /// 处理网关下发的 runtime.proc.*。
  pub fn handle(&self, out: Arc<dyn Outbound>, obj: &Value) {
    let typ = obj.get("type").and_then(|v| v.as_str()).unwrap_or("");
    let proc_id = crate::str_field(obj, "procId");
    if proc_id.is_empty() {
      return;
    }
    match typ {
      "runtime.proc.start" => {
        if let Err(message) = self.start(out.clone(), &proc_id, obj) {
          out.send(json!({"type": "runtime.proc.error", "procId": proc_id, "message": message}));
        }
      }
      "runtime.proc.stdin" => self.stdin(&proc_id, obj),
      "runtime.proc.stdin.close" => self.close_stdin(&proc_id),
      "runtime.proc.kill" => self.kill(&proc_id),
      _ => {}
    }
  }

  /// 结束全部管道进程：控制面断开后网关侧已无人读写，留着只会成为孤儿进程。
  pub fn close_all(&self) {
    let ids: Vec<String> = self.procs.lock().expect("proc table").keys().cloned().collect();
    for id in ids {
      self.kill(&id);
    }
  }

  /// 起进程并登记：stdout / stderr 各一条读线程回推；两路读尽且进程退出后回推 runtime.proc.exit 并移出进程表。
  fn start(&self, out: Arc<dyn Outbound>, proc_id: &str, obj: &Value) -> Result<(), String> {
    let argv: Vec<String> = obj
      .get("argv")
      .and_then(|v| v.as_array())
      .map(|arr| arr.iter().filter_map(|x| x.as_str().map(|s| s.to_string())).collect())
      .unwrap_or_default();
    if argv.is_empty() {
      return Err("argv 不能为空".into());
    }
    if self.procs.lock().expect("proc table").contains_key(proc_id) {
      return Err(format!("procId 已存在: {proc_id}"));
    }
    let mut cmd = Command::new(crate::shell::resolve_program(&argv[0]));
    cmd.args(&argv[1..]);
    let cwd = crate::str_field(obj, "cwd");
    if !cwd.is_empty() {
      cmd.current_dir(cwd);
    }
    let (pairs, path_override) = crate::parse_env(obj.get("env"));
    for (k, v) in pairs {
      cmd.env(k, v);
    }
    if let Some(path) = crate::env::child_path(path_override) {
      cmd.env("PATH", path);
    }
    crate::shell::apply_runtime_env(&mut cmd);
    crate::exec::isolate_process_group(&mut cmd);
    cmd.stdin(Stdio::piped()).stdout(Stdio::piped()).stderr(Stdio::piped());
    let mut child = cmd.spawn().map_err(|e| format!("启动进程失败: {e}"))?;
    let stdin = child.stdin.take();
    let stdout = child.stdout.take().expect("piped stdout");
    let stderr = child.stderr.take().expect("piped stderr");
    let child = Arc::new(Mutex::new(child));
    self.procs.lock().expect("proc table").insert(
      proc_id.to_string(),
      Arc::new(LiveProc {
        stdin: Mutex::new(stdin),
        child: child.clone(),
      }),
    );
    let os_pid = child.lock().expect("proc child").id();
    out.send(json!({"type": "runtime.proc.started", "procId": proc_id, "pid": os_pid}));

    let out_reader = pump(out.clone(), proc_id, "runtime.proc.stdout", stdout);
    let err_reader = pump(out.clone(), proc_id, "runtime.proc.stderr", stderr);
    let id = proc_id.to_string();
    let procs = self.procs.clone();
    thread::spawn(move || {
      let code = loop {
        let polled = child.lock().expect("proc child").try_wait();
        match polled {
          Ok(Some(status)) => break crate::exec::exit_code(&status),
          Ok(None) => thread::sleep(Duration::from_millis(50)),
          Err(_) => break -1,
        }
      };
      let deadline = Instant::now() + DRAIN_GRACE;
      while !(out_reader.is_finished() && err_reader.is_finished()) && Instant::now() < deadline {
        thread::sleep(Duration::from_millis(10));
      }
      procs.lock().expect("proc table").remove(&id);
      out.send(json!({"type": "runtime.proc.exit", "procId": id, "exitCode": code}));
    });
    Ok(())
  }

  fn get(&self, proc_id: &str) -> Option<Arc<LiveProc>> {
    self.procs.lock().expect("proc table").get(proc_id).cloned()
  }

  /// 把网关写来的字节原样写进子进程 stdin。
  fn stdin(&self, proc_id: &str, obj: &Value) {
    let Ok(raw) = B64.decode(obj.get("data").and_then(|v| v.as_str()).unwrap_or("")) else {
      return;
    };
    if raw.is_empty() {
      return;
    }
    if let Some(live) = self.get(proc_id) {
      if let Some(w) = live.stdin.lock().expect("proc stdin").as_mut() {
        let _ = w.write_all(&raw);
        let _ = w.flush();
      }
    }
  }

  /// 关闭子进程 stdin，子进程读到 EOF 自行收尾。
  fn close_stdin(&self, proc_id: &str) {
    if let Some(live) = self.get(proc_id) {
      live.stdin.lock().expect("proc stdin").take();
    }
  }

  /// 结束子进程及其进程组；退出事件由等待线程回推。
  fn kill(&self, proc_id: &str) {
    if let Some(live) = self.get(proc_id) {
      live.stdin.lock().expect("proc stdin").take();
      crate::exec::kill_tree(&mut live.child.lock().expect("proc child"));
    }
  }
}

impl Default for ProcHub {
  fn default() -> Self {
    Self::new()
  }
}

/// 一路输出的读线程：读到即回推，EOF 后结束。
fn pump<R: Read + Send + 'static>(out: Arc<dyn Outbound>, proc_id: &str, typ: &'static str, mut src: R) -> JoinHandle<()> {
  let id = proc_id.to_string();
  thread::spawn(move || {
    let mut buf = [0u8; 32 * 1024];
    loop {
      match src.read(&mut buf) {
        Ok(0) | Err(_) => break,
        Ok(n) => out.send(json!({"type": typ, "procId": id, "data": B64.encode(&buf[..n])})),
      }
    }
  })
}
