//! 本机带 remote-debugging-port 的 Chrome（Agent 专用或云桌面共享 profile）。
//! 承接网关 `runtime.chrome.ensure`，供 OpenUrl / Browser* 走 CDP。

use crate::Outbound;
use serde_json::{json, Value};
use std::fs;
use std::io::{Read, Write};
use std::net::TcpStream;
#[cfg(target_os = "linux")]
use std::path::Path;
use std::path::PathBuf;
use std::process::{Command, Stdio};
use std::sync::Arc;
use std::thread;
use std::time::{Duration, Instant};

/// macOS / Windows Agent 专用 CDP 端口（与用户日常 Chrome 分离）。
pub const CDP_PORT: u16 = 9333;

/// Linux 云桌面 / 本机有头 Chrome 调试口（与 autoai-chrome、entrypoint socat 约定一致）。
#[cfg(target_os = "linux")]
const LINUX_CDP_PORT: u16 = 9222;

/// 处理 `runtime.chrome.ensure`。
pub fn handle_ensure(out: Arc<dyn Outbound>, obj: &Value) {
  let request_id = crate::str_field(obj, "requestId");
  thread::spawn(move || {
    let result = match ensure_chrome() {
      Ok(port) => json!({ "ok": true, "port": port }),
      Err(err) => json!({ "ok": false, "message": err }),
    };
    out.send(json!({
      "type": "runtime.chrome.result",
      "requestId": request_id,
      "ok": result.get("ok").and_then(|v| v.as_bool()).unwrap_or(false),
      "port": result.get("port").cloned().unwrap_or(json!(0)),
      "message": result.get("message").cloned().unwrap_or(json!("")),
    }));
  });
}

/// 本机是否具备 CDP 能力（供能力上报；Linux 还需 DISPLAY，由调用方判定）。
pub fn chrome_present() -> bool {
  chrome_launcher().is_ok()
}

/// 确保本机 CDP Chrome 可连，返回端口。
pub fn ensure_chrome() -> Result<u16, String> {
  #[cfg(target_os = "linux")]
  {
    return ensure_chrome_linux();
  }
  #[cfg(not(target_os = "linux"))]
  {
    if cdp_reachable(CDP_PORT) {
      return Ok(CDP_PORT);
    }
    let chrome = chrome_binary()?;
    let profile = profile_dir()?;
    fs::create_dir_all(&profile).map_err(|e| format!("创建 Chrome profile: {e}"))?;
    let port_arg = format!("--remote-debugging-port={CDP_PORT}");
    let profile_arg = format!("--user-data-dir={}", profile.display());
    Command::new(&chrome)
      .args([
        port_arg.as_str(),
        profile_arg.as_str(),
        "--no-first-run",
        "--no-default-browser-check",
        "--disable-sync",
        "about:blank",
      ])
      .stdin(Stdio::null())
      .stdout(Stdio::null())
      .stderr(Stdio::null())
      .spawn()
      .map_err(|e| format!("启动 Google Chrome 失败: {e}"))?;
    wait_cdp(CDP_PORT)
  }
}

#[cfg(target_os = "linux")]
fn ensure_chrome_linux() -> Result<u16, String> {
  if cdp_reachable(LINUX_CDP_PORT) {
    return Ok(LINUX_CDP_PORT);
  }
  if let Ok(wrapper) = autoai_chrome_wrapper() {
    // 脱离会话拉起；与云桌面 / 按需桌面 autoai-chrome 一致（固定 :9222 + 桌面 profile）。
    Command::new("setsid")
      .args(["-f", wrapper.as_str(), "about:blank"])
      .stdin(Stdio::null())
      .stdout(Stdio::null())
      .stderr(Stdio::null())
      .spawn()
      .or_else(|_| {
        Command::new(&wrapper)
          .arg("about:blank")
          .stdin(Stdio::null())
          .stdout(Stdio::null())
          .stderr(Stdio::null())
          .spawn()
      })
      .map_err(|e| format!("启动 autoai-chrome 失败: {e}"))?;
    return wait_cdp(LINUX_CDP_PORT);
  }
  let chrome = chrome_binary()?;
  let profile = dirs_home()?.join(".chrome-profile");
  fs::create_dir_all(&profile).map_err(|e| format!("创建 Chrome profile: {e}"))?;
  let port_arg = format!("--remote-debugging-port={LINUX_CDP_PORT}");
  let profile_arg = format!("--user-data-dir={}", profile.display());
  Command::new(&chrome)
    .args([
      port_arg.as_str(),
      profile_arg.as_str(),
      "--no-sandbox",
      "--disable-dev-shm-usage",
      "--no-first-run",
      "--no-default-browser-check",
      "--remote-allow-origins=*",
      "about:blank",
    ])
    .stdin(Stdio::null())
    .stdout(Stdio::null())
    .stderr(Stdio::null())
    .spawn()
    .map_err(|e| format!("启动 Chrome 失败: {e}"))?;
  wait_cdp(LINUX_CDP_PORT)
}

fn wait_cdp(port: u16) -> Result<u16, String> {
  let deadline = Instant::now() + Duration::from_secs(40);
  while Instant::now() < deadline {
    if cdp_reachable(port) {
      return Ok(port);
    }
    thread::sleep(Duration::from_millis(250));
  }
  Err(format!("Chrome CDP :{port} 未就绪（请确认已安装 Chrome）"))
}

pub(crate) fn cdp_reachable(port: u16) -> bool {
  let url = format!("http://127.0.0.1:{port}/json/version");
  matches!(http_exchange("GET", &url, None), Ok((status, _)) if status == 200)
}

/// 极简 HTTP/1.1 请求（本机 CDP），返回 (status, body)。
/// 按 Content-Length 读满即停，不依赖对端立刻断开（Chrome 常 keep-alive）。
pub(crate) fn http_exchange(method: &str, url: &str, body: Option<&[u8]>) -> Result<(i32, String), String> {
  let rest = url
    .strip_prefix("http://")
    .ok_or_else(|| "仅支持 http CDP".to_string())?;
  let (hostport, path) = rest
    .split_once('/')
    .map(|(h, p)| (h, format!("/{p}")))
    .unwrap_or((rest, "/".into()));
  let mut stream = TcpStream::connect_timeout(
    &hostport
      .parse()
      .map_err(|e| format!("CDP 地址无效: {e}"))?,
    Duration::from_millis(800),
  )
  .map_err(|e| e.to_string())?;
  stream
    .set_read_timeout(Some(Duration::from_secs(8)))
    .map_err(|e| e.to_string())?;
  stream
    .set_write_timeout(Some(Duration::from_secs(5)))
    .map_err(|e| e.to_string())?;
  let body = body.unwrap_or(b"");
  let req = format!(
    "{method} {path} HTTP/1.1\r\nHost: {hostport}\r\nConnection: close\r\nContent-Length: {}\r\n\r\n",
    body.len()
  );
  stream.write_all(req.as_bytes()).map_err(|e| e.to_string())?;
  if !body.is_empty() {
    stream.write_all(body).map_err(|e| e.to_string())?;
  }
  let mut buf = Vec::new();
  let mut chunk = [0u8; 4096];
  loop {
    match stream.read(&mut chunk) {
      Ok(0) => break,
      Ok(n) => {
        buf.extend_from_slice(&chunk[..n]);
        if let Some(header_end) = find_header_end(&buf) {
          let head = String::from_utf8_lossy(&buf[..header_end]);
          let content_len = head.lines().find_map(|l| {
            let l = l.trim();
            l.strip_prefix("Content-Length:")
              .or_else(|| l.strip_prefix("content-length:"))
              .and_then(|v| v.trim().parse::<usize>().ok())
          });
          if let Some(len) = content_len {
            let body_start = header_end + 4;
            if buf.len().saturating_sub(body_start) >= len {
              break;
            }
          } else if head.to_ascii_lowercase().contains("transfer-encoding: chunked") {
            // 读到连接结束或超时为止
          } else if buf.len() > header_end + 4 {
            // 无长度时有正文也先返回（version 探测够用）
            break;
          }
        }
      }
      Err(e)
        if e.kind() == std::io::ErrorKind::WouldBlock || e.kind() == std::io::ErrorKind::TimedOut =>
      {
        if find_header_end(&buf).is_some() {
          break;
        }
        return Err(e.to_string());
      }
      Err(e) => return Err(e.to_string()),
    }
  }
  let text = String::from_utf8_lossy(&buf);
  let (head, rest) = text.split_once("\r\n\r\n").unwrap_or((text.as_ref(), ""));
  let status = head
    .lines()
    .next()
    .and_then(|l| l.split_whitespace().nth(1))
    .and_then(|s| s.parse::<i32>().ok())
    .unwrap_or(0);
  Ok((status, rest.to_string()))
}

fn find_header_end(buf: &[u8]) -> Option<usize> {
  buf.windows(4).position(|w| w == b"\r\n\r\n")
}

/// 启动入口：Linux 优先 autoai-chrome（固定 9222 + 云桌面 / 按需桌面 profile），否则本机 Chrome 二进制。
fn chrome_launcher() -> Result<String, String> {
  #[cfg(target_os = "linux")]
  {
    if let Ok(wrapper) = autoai_chrome_wrapper() {
      return Ok(wrapper);
    }
    return chrome_binary();
  }
  #[cfg(not(target_os = "linux"))]
  {
    chrome_binary()
  }
}

/// Linux：云桌面 `/usr/local/bin/autoai-chrome`，按需桌面 `~/.local/bin/autoai-chrome`。
#[cfg(target_os = "linux")]
fn autoai_chrome_wrapper() -> Result<String, String> {
  const SYSTEM: &str = "/usr/local/bin/autoai-chrome";
  if Path::new(SYSTEM).is_file() {
    return Ok(SYSTEM.into());
  }
  let home = dirs_home()?;
  let local = home.join(".local/bin/autoai-chrome");
  if local.is_file() {
    return Ok(local.to_string_lossy().into_owned());
  }
  Err("未找到 autoai-chrome".into())
}

fn chrome_binary() -> Result<String, String> {
  #[cfg(target_os = "macos")]
  {
    let path = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
    if PathBuf::from(path).is_file() {
      return Ok(path.into());
    }
    return Err("未找到 Google Chrome（/Applications/Google Chrome.app）".into());
  }
  #[cfg(target_os = "windows")]
  {
    let candidates = [
      std::env::var("PROGRAMFILES")
        .map(|p| format!(r"{p}\Google\Chrome\Application\chrome.exe"))
        .unwrap_or_default(),
      std::env::var("PROGRAMFILES(X86)")
        .map(|p| format!(r"{p}\Google\Chrome\Application\chrome.exe"))
        .unwrap_or_default(),
      std::env::var("LOCALAPPDATA")
        .map(|p| format!(r"{p}\Google\Chrome\Application\chrome.exe"))
        .unwrap_or_default(),
    ];
    for path in candidates {
      if !path.is_empty() && PathBuf::from(&path).is_file() {
        return Ok(path);
      }
    }
    return Err("未找到 Google Chrome（请安装到 Program Files）".into());
  }
  #[cfg(target_os = "linux")]
  {
    for cand in [
      "google-chrome-stable",
      "google-chrome",
      "chromium-browser",
      "chromium",
    ] {
      if let Ok(path) = which_cmd(cand) {
        return Ok(path);
      }
    }
    Err("未找到 Chrome/Chromium（请安装 google-chrome-stable 或 chromium）".into())
  }
  #[cfg(not(any(target_os = "macos", target_os = "windows", target_os = "linux")))]
  {
    Err("当前平台未适配本机 Chrome CDP".into())
  }
}

#[cfg(target_os = "linux")]
fn which_cmd(name: &str) -> Result<String, ()> {
  let out = Command::new("which")
    .arg(name)
    .output()
    .map_err(|_| ())?;
  if !out.status.success() {
    return Err(());
  }
  let path = String::from_utf8_lossy(&out.stdout).trim().to_string();
  if path.is_empty() || !Path::new(&path).is_file() {
    return Err(());
  }
  Ok(path)
}

#[cfg(not(target_os = "linux"))]
fn profile_dir() -> Result<PathBuf, String> {
  let home = dirs_home()?;
  #[cfg(target_os = "macos")]
  {
    return Ok(home.join("Library/Application Support/autoai/chrome-cdp"));
  }
  #[cfg(target_os = "windows")]
  {
    let appdata = std::env::var_os("APPDATA")
      .map(PathBuf::from)
      .filter(|p| !p.as_os_str().is_empty())
      .unwrap_or_else(|| home.join("AppData").join("Roaming"));
    return Ok(appdata.join("autoai").join("chrome-cdp"));
  }
  #[cfg(not(any(target_os = "macos", target_os = "windows")))]
  {
    Ok(home.join(".autoai").join("chrome-cdp"))
  }
}

fn dirs_home() -> Result<PathBuf, String> {
  #[cfg(target_os = "windows")]
  {
    std::env::var_os("USERPROFILE")
      .or_else(|| std::env::var_os("HOME"))
      .map(PathBuf::from)
      .filter(|p| !p.as_os_str().is_empty())
      .ok_or_else(|| "USERPROFILE 未设置".into())
  }
  #[cfg(not(target_os = "windows"))]
  {
    std::env::var_os("HOME")
      .map(PathBuf::from)
      .filter(|p| !p.as_os_str().is_empty())
      .ok_or_else(|| "HOME 未设置".into())
  }
}
