//! 目标内交互 PTY：承接网关 runtime.pty.*，把壳的字节流回传控制面。

use crate::Outbound;
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use portable_pty::{native_pty_system, ChildKiller, CommandBuilder, MasterPty, PtySize};
use serde_json::{json, Value};
use std::collections::HashMap;
use std::io::{Read, Write};
use std::sync::{Arc, Mutex};
use std::thread;

struct LivePty {
  writer: Mutex<Box<dyn Write + Send>>,
  master: Mutex<Box<dyn MasterPty + Send>>,
  killer: Mutex<Box<dyn ChildKiller + Send + Sync>>,
}

/// PTY 会话表，按网关 ptyId 索引。
pub struct PtyHub {
  sessions: Arc<Mutex<HashMap<String, Arc<LivePty>>>>,
}

impl PtyHub {
  pub fn new() -> Self {
    Self {
      sessions: Arc::new(Mutex::new(HashMap::new())),
    }
  }

  /// 处理网关下发的 runtime.pty.*。
  pub fn handle(&self, out: Arc<dyn Outbound>, obj: &Value) {
    let typ = obj.get("type").and_then(|v| v.as_str()).unwrap_or("");
    match typ {
      "runtime.pty.open" => self.open(out, obj),
      "runtime.pty.input" => self.input(obj),
      "runtime.pty.resize" => self.resize(obj),
      "runtime.pty.close" => self.close(&crate::str_field(obj, "ptyId")),
      _ => {}
    }
  }

  /// 结束全部会话进程。
  pub fn close_all(&self) {
    let ids: Vec<String> = self.sessions.lock().expect("pty sessions").keys().cloned().collect();
    for id in ids {
      self.close(&id);
    }
  }

  fn open(&self, out: Arc<dyn Outbound>, obj: &Value) {
    let pty_id = crate::str_field(obj, "ptyId");
    if pty_id.is_empty() {
      return;
    }
    if let Err(message) = self.spawn(out.clone(), &pty_id, obj) {
      out.send(json!({"type": "runtime.pty.error", "ptyId": pty_id, "message": message}));
    }
  }

  /// 起壳并登记；读线程把输出回推，进程退出后发 runtime.pty.exit 并移出会话表。
  fn spawn(&self, out: Arc<dyn Outbound>, pty_id: &str, obj: &Value) -> Result<(), String> {
    let argv: Vec<String> = obj
      .get("argv")
      .and_then(|v| v.as_array())
      .map(|arr| {
        arr
          .iter()
          .filter_map(|x| x.as_str().map(|s| s.to_string()))
          .filter(|s| !s.trim().is_empty())
          .collect()
      })
      .unwrap_or_default();
    if argv.is_empty() {
      return Err("argv 不能为空".into());
    }
    let cols = obj.get("cols").and_then(|v| v.as_u64()).unwrap_or(80) as u16;
    let rows = obj.get("rows").and_then(|v| v.as_u64()).unwrap_or(24) as u16;
    let cwd = crate::str_field(obj, "cwd");

    let pair = native_pty_system()
      .openpty(PtySize {
        rows: rows.max(1),
        cols: cols.max(1),
        pixel_width: 0,
        pixel_height: 0,
      })
      .map_err(|e| format!("打开 PTY 失败: {e}"))?;

    let mut cmd = CommandBuilder::new(crate::shell::resolve_program(&argv[0]));
    cmd.args(&argv[1..]);
    if !cwd.is_empty() {
      cmd.cwd(cwd);
    }
    let (pairs, path_override) = crate::parse_env(obj.get("env"));
    let mut has_term = false;
    for (k, v) in pairs {
      has_term |= k == "TERM";
      cmd.env(k, v);
    }
    if !has_term {
      cmd.env("TERM", "xterm-256color");
    }
    if let Some(path) = crate::env::child_path(path_override) {
      cmd.env("PATH", path);
    }

    let mut child = pair.slave.spawn_command(cmd).map_err(|e| format!("启动进程失败: {e}"))?;
    drop(pair.slave);
    let mut reader = pair.master.try_clone_reader().map_err(|e| format!("克隆 PTY reader 失败: {e}"))?;
    let writer = pair.master.take_writer().map_err(|e| format!("取得 PTY writer 失败: {e}"))?;
    let live = Arc::new(LivePty {
      writer: Mutex::new(writer),
      master: Mutex::new(pair.master),
      killer: Mutex::new(child.clone_killer()),
    });
    self.sessions.lock().expect("pty sessions").insert(pty_id.to_string(), live);
    out.send(json!({"type": "runtime.pty.opened", "ptyId": pty_id}));

    let id = pty_id.to_string();
    let sessions = self.sessions.clone();
    thread::spawn(move || {
      let mut buf = [0u8; 4096];
      loop {
        match reader.read(&mut buf) {
          Ok(0) | Err(_) => break,
          Ok(n) => out.send(json!({
            "type": "runtime.pty.output",
            "ptyId": id,
            "data": B64.encode(&buf[..n]),
          })),
        }
      }
      let _ = child.wait();
      sessions.lock().expect("pty sessions").remove(&id);
      out.send(json!({"type": "runtime.pty.exit", "ptyId": id}));
    });
    Ok(())
  }

  fn get(&self, pty_id: &str) -> Option<Arc<LivePty>> {
    self.sessions.lock().expect("pty sessions").get(pty_id).cloned()
  }

  fn input(&self, obj: &Value) {
    let pty_id = crate::str_field(obj, "ptyId");
    let Ok(raw) = B64.decode(obj.get("data").and_then(|v| v.as_str()).unwrap_or("")) else {
      return;
    };
    if raw.is_empty() {
      return;
    }
    if let Some(live) = self.get(&pty_id) {
      if let Ok(mut w) = live.writer.lock() {
        let _ = w.write_all(&raw);
        let _ = w.flush();
      }
    }
  }

  fn resize(&self, obj: &Value) {
    let pty_id = crate::str_field(obj, "ptyId");
    let cols = obj.get("cols").and_then(|v| v.as_u64()).unwrap_or(0) as u16;
    let rows = obj.get("rows").and_then(|v| v.as_u64()).unwrap_or(0) as u16;
    if cols == 0 || rows == 0 {
      return;
    }
    if let Some(live) = self.get(&pty_id) {
      if let Ok(master) = live.master.lock() {
        let _ = master.resize(PtySize {
          rows,
          cols,
          pixel_width: 0,
          pixel_height: 0,
        });
      }
    }
  }

  /// 关闭会话：结束子进程，读线程随后收到 EOF 并回推 exit。
  fn close(&self, pty_id: &str) {
    let live = self.sessions.lock().expect("pty sessions").remove(pty_id);
    if let Some(live) = live {
      if let Ok(mut killer) = live.killer.lock() {
        let _ = killer.kill();
      }
    }
  }
}

impl Default for PtyHub {
  fn default() -> Self {
    Self::new()
  }
}
