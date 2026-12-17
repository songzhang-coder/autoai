//! Linux 按需虚拟桌面：网关已解压组件后，本进程起 Xvfb + 桌面会话，再挂上 rc2。
//! 会话入口优先 ~/.local/bin/autoai-desktop-session，其次 startxfce4（麒麟写 UKUI、通用写 XFCE）。
//! 非 Linux / 无 x11 feature 时 ensure 返回明确不支持。

use crate::Outbound;
use serde_json::{json, Value};
use std::fs;
use std::path::Path;
use std::process::Command;
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::Duration;

#[cfg(all(feature = "x11", target_os = "linux"))]
use std::path::PathBuf;
#[cfg(all(feature = "x11", target_os = "linux"))]
use std::process::Stdio;

#[derive(Clone, Debug)]
struct SessionState {
  display: String,
  xvfb_pid: u32,
  de_pid: u32,
}

static SESSION: Mutex<Option<SessionState>> = Mutex::new(None);

/// 处理 runtime.desktop.*。ensure 成功后经 `runtime.attach_x11_backend` 挂上远控。
pub fn handle(out: Arc<dyn Outbound>, obj: &Value, runtime: Arc<crate::Runtime>) {
  match obj.get("type").and_then(|v| v.as_str()).unwrap_or("") {
    "runtime.desktop.ensure" => {
      let request_id = crate::str_field(obj, "requestId");
      thread::spawn(move || {
        match ensure_desktop(runtime) {
          Ok(status) => out.send(json!({
            "type": "runtime.desktop.ensure.result",
            "requestId": request_id,
            "ok": true,
            "display": status.display,
            "rc2": status.rc2,
            "owned": status.owned,
            "message": status.message,
          })),
          Err(message) => out.send(json!({
            "type": "runtime.desktop.ensure.result",
            "requestId": request_id,
            "ok": false,
            "code": "desktop",
            "message": message,
            "error": message,
          })),
        }
      });
    }
    "runtime.desktop.status" => {
      let request_id = crate::str_field(obj, "requestId");
      let status = current_status();
      out.send(json!({
        "type": "runtime.desktop.status.result",
        "requestId": request_id,
        "ok": true,
        "display": status.display,
        "rc2": status.rc2,
        "owned": status.owned,
        "message": status.message,
      }));
    }
    "runtime.desktop.stop" => {
      let request_id = crate::str_field(obj, "requestId");
      thread::spawn(move || {
        match stop_owned_desktop() {
          Ok(message) => out.send(json!({
            "type": "runtime.desktop.stop.result",
            "requestId": request_id,
            "ok": true,
            "message": message,
          })),
          Err(message) => out.send(json!({
            "type": "runtime.desktop.stop.result",
            "requestId": request_id,
            "ok": false,
            "code": "desktop",
            "message": message,
            "error": message,
          })),
        }
      });
    }
    _ => {}
  }
}

struct Status {
  display: String,
  rc2: bool,
  owned: bool,
  message: String,
}

fn current_status() -> Status {
  let display_env = std::env::var("DISPLAY").unwrap_or_default();
  let available = display_is_available();
  let guard = SESSION.lock().unwrap_or_else(|e| e.into_inner());
  let owned = guard.is_some();
  let display = guard
    .as_ref()
    .map(|s| s.display.clone())
    .filter(|d| !d.is_empty())
    .unwrap_or(display_env);
  Status {
    display: display.clone(),
    rc2: available,
    owned,
    message: if available {
      format!("桌面可用 DISPLAY={}", display)
    } else {
      "当前无可用 DISPLAY".into()
    },
  }
}

fn ensure_desktop(runtime: Arc<crate::Runtime>) -> Result<Status, String> {
  #[cfg(not(all(feature = "x11", target_os = "linux")))]
  {
    let _ = runtime;
    return Err("仅 Linux（x11）支持按需虚拟桌面".into());
  }
  #[cfg(all(feature = "x11", target_os = "linux"))]
  {
    let display = if display_is_available() {
      current_status().display
    } else if let Some(state) = resume_session() {
      state.display
    } else {
      start_virtual_desktop()?
    };
    let de_pid = start_desktop_session(&display)?;
    remember_de_pid(de_pid);
    runtime.attach_x11_backend()?;
    let st = current_status();
    Ok(Status {
      message: format!("已启动虚拟桌面 DISPLAY={}", st.display),
      ..st
    })
  }
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn resume_session() -> Option<SessionState> {
  let state = load_session_file()?;
  if !pid_alive(state.xvfb_pid) {
    return None;
  }
  std::env::set_var("DISPLAY", &state.display);
  if !display_is_available() {
    return None;
  }
  let mut g = SESSION.lock().unwrap_or_else(|e| e.into_inner());
  *g = Some(state.clone());
  Some(state)
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn start_virtual_desktop() -> Result<String, String> {
  let xvfb = local_bin("Xvfb")?;
  let display_num = pick_display_num()?;
  let display = format!(":{display_num}");
  let _ = fs::remove_file(format!("/tmp/.X{display_num}-lock"));
  let _ = fs::remove_file(format!("/tmp/.X11-unix/X{display_num}"));

  // nohup 后台脱离，避免 mem::forget(Child) 留下僵尸 Xvfb。
  // 虚拟桌面统一 1280x800。
  let cmd = format!(
    "nohup {} {} -screen 0 1280x800x24 -nolisten tcp -ac >/tmp/autoai-xvfb.log 2>&1 & echo $!",
    shell_quote(&xvfb),
    shell_quote(&display)
  );
  let output = Command::new("bash")
    .args(["-lc", &cmd])
    .output()
    .map_err(|e| format!("启动 Xvfb 失败: {e}"))?;
  if !output.status.success() {
    return Err(format!("启动 Xvfb 失败: {}", String::from_utf8_lossy(&output.stderr)));
  }
  let xvfb_pid: u32 = String::from_utf8_lossy(&output.stdout)
    .trim()
    .parse()
    .map_err(|_| "启动 Xvfb 失败: 未返回 pid".to_string())?;

  let sock = PathBuf::from(format!("/tmp/.X11-unix/X{display_num}"));
  for _ in 0..50 {
    if sock.exists() {
      break;
    }
    if !pid_alive(xvfb_pid) {
      return Err("Xvfb 退出".into());
    }
    thread::sleep(Duration::from_millis(100));
  }
  if !sock.exists() {
    kill_pid(xvfb_pid);
    return Err("Xvfb 未在时限内就绪".into());
  }

  std::env::set_var("DISPLAY", &display);

  let state = SessionState {
    display: display.clone(),
    xvfb_pid,
    de_pid: 0,
  };
  save_session_file(&state)?;
  {
    let mut g = SESSION.lock().unwrap_or_else(|e| e.into_inner());
    *g = Some(state);
  }
  for _ in 0..25 {
    if display_is_available() {
      return Ok(display);
    }
    thread::sleep(Duration::from_millis(200));
  }
  let _ = stop_owned_desktop();
  Err("Xvfb 已起但无法连接 DISPLAY".into())
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn start_desktop_session(display: &str) -> Result<u32, String> {
  // 回收本进程留下的僵尸，避免 pgrep 命中 defunct 后误判「桌面已在」。
  reap_zombie_children();
  if let Some(pid) = live_desktop_session_pid() {
    return Ok(pid);
  }
  let bin = local_bin("autoai-desktop-session").or_else(|_| local_bin("startxfce4"))?;
  let cmd = format!(
    "nohup env DISPLAY={} PATH=\"$HOME/.local/bin:$PATH\" {} >/tmp/autoai-desktop-boot.log 2>&1 & echo $!",
    shell_quote(display),
    shell_quote(&bin)
  );
  let output = Command::new("bash")
    .args(["-lc", &cmd])
    .output()
    .map_err(|e| format!("启动桌面会话失败: {e}"))?;
  if !output.status.success() {
    return Err(format!(
      "启动桌面会话失败: {}",
      String::from_utf8_lossy(&output.stderr)
    ));
  }
  let wrap_pid: u32 = String::from_utf8_lossy(&output.stdout)
    .trim()
    .parse()
    .map_err(|_| "启动桌面会话失败: 未返回 pid".to_string())?;
  for _ in 0..40 {
    if let Some(pid) = live_desktop_session_pid() {
      return Ok(pid);
    }
    thread::sleep(Duration::from_millis(250));
  }
  if pid_alive(wrap_pid) {
    return Ok(wrap_pid);
  }
  Err("启动桌面后未出现 ukui-session / xfce4-session".into())
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn remember_de_pid(de_pid: u32) {
  let mut g = SESSION.lock().unwrap_or_else(|e| e.into_inner());
  if let Some(state) = g.as_mut() {
    state.de_pid = de_pid;
    let _ = save_session_file(state);
  }
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn live_desktop_session_pid() -> Option<u32> {
  for name in ["ukui-session", "xfce4-session"] {
    let Ok(output) = Command::new("pgrep").args(["-x", name]).output() else {
      continue;
    };
    if !output.status.success() {
      continue;
    }
    for line in String::from_utf8_lossy(&output.stdout).lines() {
      if let Ok(pid) = line.trim().parse::<u32>() {
        if pid_alive(pid) {
          return Some(pid);
        }
      }
    }
  }
  None
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn shell_quote(s: &str) -> String {
  format!("'{}'", s.replace('\'', "'\\''"))
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn reap_zombie_children() {
  loop {
    // SAFETY: waitpid(-1, WNOHANG) 只回收本进程已退出的子进程，不阻塞。
    let mut status = 0;
    let rc = unsafe { libc::waitpid(-1, &mut status, libc::WNOHANG) };
    if rc <= 0 {
      break;
    }
  }
}

fn stop_owned_desktop() -> Result<String, String> {
  let mut g = SESSION.lock().unwrap_or_else(|e| e.into_inner());
  let Some(state) = g.take() else {
    let _ = clear_session_file();
    return Ok("没有本进程拉起的虚拟桌面".into());
  };
  if state.de_pid != 0 {
    kill_pid(state.de_pid);
  }
  kill_pid(state.xvfb_pid);
  let _ = clear_session_file();
  Ok(format!("已停止虚拟桌面 {}", state.display))
}

fn display_is_available() -> bool {
  #[cfg(all(feature = "x11", target_os = "linux"))]
  {
    crate::rc::x11::X11Backend::display_available()
  }
  #[cfg(not(all(feature = "x11", target_os = "linux")))]
  {
    false
  }
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn pick_display_num() -> Result<u32, String> {
  for n in 90..110 {
    let sock = PathBuf::from(format!("/tmp/.X11-unix/X{n}"));
    let lock = PathBuf::from(format!("/tmp/.X{n}-lock"));
    if !sock.exists() && !lock.exists() {
      return Ok(n);
    }
  }
  Err("无空闲 X display 号（:90–:109）".into())
}

fn session_path() -> std::path::PathBuf {
  let home = std::env::var("HOME").unwrap_or_else(|_| ".".into());
  std::path::PathBuf::from(home).join(".config/autoai/desktop-session.json")
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn save_session_file(state: &SessionState) -> Result<(), String> {
  let path = session_path();
  if let Some(dir) = path.parent() {
    fs::create_dir_all(dir).map_err(|e| format!("创建配置目录失败: {e}"))?;
  }
  let body = json!({
    "display": state.display,
    "xvfbPid": state.xvfb_pid,
    "dePid": state.de_pid,
  });
  fs::write(&path, body.to_string() + "\n").map_err(|e| format!("写入桌面会话失败: {e}"))
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn load_session_file() -> Option<SessionState> {
  let raw = fs::read_to_string(session_path()).ok()?;
  let v: Value = serde_json::from_str(&raw).ok()?;
  let display = v.get("display")?.as_str()?.trim().to_string();
  if display.is_empty() {
    return None;
  }
  Some(SessionState {
    display,
    xvfb_pid: v.get("xvfbPid")?.as_u64()? as u32,
    de_pid: v.get("dePid").and_then(|x| x.as_u64()).unwrap_or(0) as u32,
  })
}

fn clear_session_file() -> Result<(), String> {
  let path = session_path();
  if path.exists() {
    fs::remove_file(&path).map_err(|e| format!("删除桌面会话失败: {e}"))?;
  }
  Ok(())
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn local_bin(name: &str) -> Result<String, String> {
  let home = std::env::var("HOME").unwrap_or_else(|_| ".".into());
  let path = PathBuf::from(home).join(".local/bin").join(name);
  if is_executable(&path) {
    Ok(path.to_string_lossy().into_owned())
  } else {
    Err(format!("未找到 {name}，请先完成虚拟桌面组件安装"))
  }
}

#[cfg(all(feature = "x11", target_os = "linux"))]
fn is_executable(path: &Path) -> bool {
  use std::os::unix::fs::PermissionsExt;
  fs::metadata(path)
    .map(|m| m.is_file() && m.permissions().mode() & 0o111 != 0)
    .unwrap_or(false)
}

fn pid_alive(pid: u32) -> bool {
  if pid == 0 {
    return false;
  }
  let Ok(stat) = fs::read_to_string(format!("/proc/{pid}/stat")) else {
    return false;
  };
  // /proc/pid/stat: pid (comm) state ...；state 为 Z 时视为已死，避免 ensure 误复用僵尸会话。
  let Some(after_comm) = stat.rsplit(')').next() else {
    return Path::new(&format!("/proc/{pid}")).exists();
  };
  !after_comm.trim_start().starts_with('Z')
}

fn kill_pid(pid: u32) {
  if pid == 0 {
    return;
  }
  let _ = Command::new("kill").args(["-TERM", &pid.to_string()]).status();
  thread::sleep(Duration::from_millis(200));
  if pid_alive(pid) {
    let _ = Command::new("kill").args(["-KILL", &pid.to_string()]).status();
  }
}
