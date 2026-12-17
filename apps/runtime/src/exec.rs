//! 目标内命令执行：承接网关 runtime.exec.run / cancel / killTagged，把 stdout / stderr / exitCode 回传控制面。

use crate::Outbound;
use serde_json::{json, Value};
use std::io::Read;
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::collections::HashMap;
use std::sync::{Arc, Mutex, OnceLock};
use std::thread;
use std::time::{Duration, Instant};

/// 单路输出保留上限：超出部分丢弃并在末尾标注，避免巨量输出撑爆内存与控制面报文。
const OUTPUT_CAP: usize = 8 * 1024 * 1024;
/// 主进程退出后等待输出管道读尽的最长时间：后台子进程继承了管道时不再无限等下去。
const DRAIN_GRACE: Duration = Duration::from_millis(500);

/// 运行中的命令：按 requestId 索引，携带其附加环境，供取消与按标记清理。
struct Running {
  child: Arc<Mutex<Child>>,
  env: Vec<(String, String)>,
}

fn running() -> &'static Mutex<HashMap<String, Running>> {
  static RUNNING: OnceLock<Mutex<HashMap<String, Running>>> = OnceLock::new();
  RUNNING.get_or_init(|| Mutex::new(HashMap::new()))
}

/// 处理设备控制面下发的 exec 消息。
pub fn handle(out: Arc<dyn Outbound>, obj: &Value) {
  match obj.get("type").and_then(|v| v.as_str()).unwrap_or("") {
    "runtime.exec.run" => run(out, obj),
    "runtime.exec.cancel" => cancel(&crate::str_field(obj, "requestId")),
    "runtime.exec.killTagged" => kill_tagged(&crate::str_field(obj, "key"), &crate::str_field(obj, "value")),
    _ => {}
  }
}

/// 网关侧已放弃等待（turn 被打断等）：结束该请求的整个进程组。
fn cancel(request_id: &str) {
  if let Some(run) = running().lock().expect("exec running").get(request_id) {
    kill_tree(&mut run.child.lock().expect("exec child"));
  }
}

/// 结束附加环境里带标记的进程：先结束运行中的命令进程组，
/// Linux 上再扫 /proc/*/environ，收掉 nohup / & 脱离进程组后仍继承该标记的后台进程。
/// value 非空时匹配 key=value；value 为空时匹配任意 key=…（清扫某类标记的全部残留）。
fn kill_tagged(key: &str, value: &str) {
  if key.is_empty() {
    return;
  }
  for run in running().lock().expect("exec running").values() {
    let hit = if value.is_empty() {
      run.env.iter().any(|(k, _)| k == key)
    } else {
      run.env.iter().any(|(k, v)| k == key && v == value)
    };
    if hit {
      kill_tree(&mut run.child.lock().expect("exec child"));
    }
  }
  #[cfg(any(target_os = "linux", target_os = "android"))]
  {
    let prefix = format!("{key}=").into_bytes();
    let needle = if value.is_empty() {
      None
    } else {
      Some(format!("{key}={value}").into_bytes())
    };
    let own = std::process::id();
    let Ok(entries) = std::fs::read_dir("/proc") else {
      return;
    };
    for ent in entries.flatten() {
      let Ok(pid) = ent.file_name().to_string_lossy().parse::<u32>() else {
        continue;
      };
      if pid <= 1 || pid == own {
        continue;
      }
      let Ok(environ) = std::fs::read(ent.path().join("environ")) else {
        continue;
      };
      let matched = environ.split(|b| *b == 0).any(|kv| {
        if let Some(ref exact) = needle {
          kv == exact.as_slice()
        } else {
          kv.starts_with(prefix.as_slice())
        }
      });
      if matched {
        unsafe {
          libc::kill(pid as i32, libc::SIGKILL);
        }
      }
    }
  }
}

/// 在独立线程里跑完进程后回推 runtime.exec.result。
fn run(out: Arc<dyn Outbound>, obj: &Value) {
  let request_id = crate::str_field(obj, "requestId");
  let argv: Vec<String> = obj
    .get("argv")
    .and_then(|v| v.as_array())
    .map(|arr| arr.iter().filter_map(|x| x.as_str().map(|s| s.to_string())).collect())
    .unwrap_or_default();
  let dir = crate::str_field(obj, "dir");
  let timeout_ms = obj.get("timeoutMs").and_then(|v| v.as_u64()).unwrap_or(120_000);
  let env_val = obj.get("env").cloned();
  thread::spawn(move || {
    let result = run_argv(&request_id, &argv, &dir, timeout_ms, env_val.as_ref());
    out.send(json!({
      "type": "runtime.exec.result",
      "requestId": request_id,
      "ok": result.ok,
      "message": result.message,
      "stdout": result.stdout,
      "stderr": result.stderr,
      "exitCode": result.exit_code,
      "timedOut": result.timed_out,
    }));
  });
}

struct ExecOutcome {
  ok: bool,
  message: String,
  stdout: String,
  stderr: String,
  exit_code: i32,
  timed_out: bool,
}

impl ExecOutcome {
  fn fail(message: impl Into<String>) -> Self {
    Self {
      ok: false,
      message: message.into(),
      stdout: String::new(),
      stderr: String::new(),
      exit_code: -1,
      timed_out: false,
    }
  }
}

/// 一路输出的后台读取：边读边存，读到 EOF 置 done。
struct Drain {
  buf: Arc<Mutex<Vec<u8>>>,
  truncated: Arc<AtomicBool>,
  done: Arc<AtomicBool>,
}

impl Drain {
  fn spawn<R: Read + Send + 'static>(mut src: R) -> Self {
    let buf = Arc::new(Mutex::new(Vec::new()));
    let truncated = Arc::new(AtomicBool::new(false));
    let done = Arc::new(AtomicBool::new(false));
    let (b, t, d) = (buf.clone(), truncated.clone(), done.clone());
    thread::spawn(move || {
      let mut chunk = [0u8; 16 * 1024];
      loop {
        match src.read(&mut chunk) {
          Ok(0) | Err(_) => break,
          Ok(n) => {
            let mut guard = b.lock().expect("exec drain buffer");
            let room = OUTPUT_CAP.saturating_sub(guard.len());
            if room < n {
              t.store(true, Ordering::SeqCst);
            }
            guard.extend_from_slice(&chunk[..n.min(room)]);
          }
        }
      }
      d.store(true, Ordering::SeqCst);
    });
    Self { buf, truncated, done }
  }

  fn is_done(&self) -> bool {
    self.done.load(Ordering::SeqCst)
  }

  fn text(&self) -> String {
    let guard = self.buf.lock().expect("exec drain buffer");
    let mut s = String::from_utf8_lossy(&guard).into_owned();
    if self.truncated.load(Ordering::SeqCst) {
      s.push_str("\n[output truncated]");
    }
    s
  }
}

/// 在工作目录下跑 argv：输出并发读取，超时结束整个进程组。
fn run_argv(request_id: &str, argv: &[String], dir: &str, timeout_ms: u64, env: Option<&Value>) -> ExecOutcome {
  if argv.is_empty() {
    return ExecOutcome::fail("argv 不能为空");
  }
  if crate::shell::windows_bash_missing(&argv[0]) {
    return ExecOutcome::fail("未找到 bash（客户端内置运行时缺失）");
  }
  if crate::shell::windows_python_missing(&argv[0]) {
    return ExecOutcome::fail("未找到 Python 3。请安装 python.org 官方 Python，或改用云桌面工作空间");
  }
  let program = crate::shell::resolve_program(&argv[0]);
  let mut cmd = Command::new(&program);
  cmd.args(&argv[1..]);
  if !dir.is_empty() {
    cmd.current_dir(dir);
  }
  let (pairs, path_override) = crate::parse_env(env);
  for (k, v) in &pairs {
    cmd.env(k, v);
  }
  if let Some(path) = crate::env::child_path(path_override) {
    cmd.env("PATH", path);
  }
  crate::shell::apply_runtime_env(&mut cmd);
  isolate_process_group(&mut cmd);
  cmd.stdin(Stdio::null()).stdout(Stdio::piped()).stderr(Stdio::piped());
  let mut child = match cmd.spawn() {
    Ok(c) => c,
    Err(err) => return ExecOutcome::fail(format!("启动进程失败: {err}")),
  };
  let stdout = Drain::spawn(child.stdout.take().expect("piped stdout"));
  let stderr = Drain::spawn(child.stderr.take().expect("piped stderr"));
  let child = Arc::new(Mutex::new(child));
  running().lock().expect("exec running").insert(
    request_id.to_string(),
    Running {
      child: child.clone(),
      env: pairs,
    },
  );
  let outcome = wait_outcome(&child, &stdout, &stderr, timeout_ms);
  running().lock().expect("exec running").remove(request_id);
  outcome
}

/// 等进程结束并收集输出；超时结束整个进程组并返回已读到的输出。
fn wait_outcome(child: &Mutex<Child>, stdout: &Drain, stderr: &Drain, timeout_ms: u64) -> ExecOutcome {

  let timeout = Duration::from_millis(timeout_ms.max(1));
  let started = Instant::now();
  let status = loop {
    let polled = child.lock().expect("exec child").try_wait();
    match polled {
      Ok(Some(status)) => break status,
      Ok(None) => {
        if started.elapsed() >= timeout {
          let mut guard = child.lock().expect("exec child");
          kill_tree(&mut guard);
          let _ = guard.wait();
          drop(guard);
          wait_drained(stdout, stderr);
          return ExecOutcome {
            ok: false,
            message: "执行超时".into(),
            stdout: stdout.text(),
            stderr: stderr.text(),
            exit_code: -1,
            timed_out: true,
          };
        }
        thread::sleep(Duration::from_millis(20));
      }
      Err(err) => return ExecOutcome::fail(format!("等待进程失败: {err}")),
    }
  };
  wait_drained(stdout, stderr);
  let code = exit_code(&status);
  ExecOutcome {
    ok: status.success(),
    message: if status.success() { String::new() } else { format!("exit code {code}") },
    stdout: stdout.text(),
    stderr: stderr.text(),
    exit_code: code,
    timed_out: false,
  }
}

/// 主进程结束后给输出管道一个短暂读尽窗口；后台进程仍持有管道时按已读内容返回。
fn wait_drained(stdout: &Drain, stderr: &Drain) {
  let deadline = Instant::now() + DRAIN_GRACE;
  while !(stdout.is_done() && stderr.is_done()) && Instant::now() < deadline {
    thread::sleep(Duration::from_millis(10));
  }
}

/// 让子进程自成进程组（Unix），超时可一并结束其派生的孙进程；Windows 关掉控制台黑框。
pub(crate) fn isolate_process_group(cmd: &mut Command) {
  #[cfg(unix)]
  {
    use std::os::unix::process::CommandExt;
    cmd.process_group(0);
  }
  #[cfg(windows)]
  {
    use std::os::windows::process::CommandExt;
    use windows::Win32::System::Threading::CREATE_NO_WINDOW;
    cmd.creation_flags(CREATE_NO_WINDOW.0);
  }
}

/// 结束子进程及其进程组。
pub(crate) fn kill_tree(child: &mut Child) {
  #[cfg(unix)]
  {
    let pgid = child.id() as i32;
    unsafe {
      libc::kill(-pgid, libc::SIGKILL);
    }
  }
  let _ = child.kill();
}

/// 退出码；被信号结束时按 shell 惯例返回 128+signal。
pub(crate) fn exit_code(status: &std::process::ExitStatus) -> i32 {
  if let Some(code) = status.code() {
    return code;
  }
  #[cfg(unix)]
  {
    use std::os::unix::process::ExitStatusExt;
    if let Some(sig) = status.signal() {
      return 128 + sig;
    }
  }
  -1
}
