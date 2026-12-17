//! 云桌面 X11 后端：GetImage 采集根窗口、XTest 注入键鼠、xdotool 输入文本、xclip 读写剪贴板。

use super::image::PixelOrder;
use super::{Backend, Button, DisplayInfo, Frame, FrameSink, RcError, StreamCfg};
use std::collections::HashMap;
use std::io::Write;
use std::path::PathBuf;
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::mpsc;
use std::sync::{Arc, Mutex};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};
use x11rb::connection::Connection;
use x11rb::protocol::xproto::{ConnectionExt as _, ImageFormat, Window};
use x11rb::protocol::xtest::ConnectionExt as _;
use x11rb::rust_connection::RustConnection;

const KEY_PRESS: u8 = 2;
const KEY_RELEASE: u8 = 3;
const BUTTON_PRESS: u8 = 4;
const BUTTON_RELEASE: u8 = 5;
const MOTION_NOTIFY: u8 = 6;

struct Conn {
  conn: RustConnection,
  root: Window,
  width: u16,
  height: u16,
  keycodes: HashMap<u32, u8>,
}

impl Conn {
  fn open() -> Result<Self, RcError> {
    let (conn, screen_num) = x11rb::connect(None).map_err(|e| RcError::capture(format!("连接 X 显示失败: {e}")))?;
    let screen = &conn.setup().roots[screen_num];
    let (root, width, height) = (screen.root, screen.width_in_pixels, screen.height_in_pixels);
    let min = conn.setup().min_keycode;
    let max = conn.setup().max_keycode;
    let mut keycodes = HashMap::new();
    if let Ok(cookie) = conn.get_keyboard_mapping(min, max - min + 1) {
      if let Ok(map) = cookie.reply() {
        let per = map.keysyms_per_keycode as usize;
        for (i, chunk) in map.keysyms.chunks(per.max(1)).enumerate() {
          for sym in chunk.iter().take(2) {
            if *sym != 0 {
              keycodes.entry(*sym).or_insert(min + i as u8);
            }
          }
        }
      }
    }
    Ok(Self { conn, root, width, height, keycodes })
  }

  fn capture(&self, max_edge: u32, quality: u8, want_jpeg: bool) -> Result<Frame, RcError> {
    let reply = self
      .conn
      .get_image(ImageFormat::Z_PIXMAP, self.root, 0, 0, self.width, self.height, !0)
      .map_err(|e| RcError::capture(format!("GetImage: {e}")))?
      .reply()
      .map_err(|e| RcError::capture(format!("GetImage: {e}")))?;
    let (w, h) = (self.width as u32, self.height as u32);
    let stride = w as usize * 4;
    if reply.data.len() < stride * h as usize {
      return Err(RcError::capture("X 显示不是 32 位像素格式"));
    }
    let (ow, oh) = crate::rc::image::fit(w, h, max_edge);
    let rgb = crate::rc::image::scale_to_rgb(&reply.data, w, h, stride, PixelOrder::Bgra, ow, oh);
    let jpeg = if want_jpeg {
      crate::rc::image::encode_jpeg(&rgb, ow, oh, quality).map_err(RcError::capture)?
    } else {
      Vec::new()
    };
    Ok(Frame { jpeg, width: ow, height: oh, rgb: Some(rgb) })
  }

  fn fake(&self, kind: u8, detail: u8, x: i16, y: i16) -> Result<(), RcError> {
    self
      .conn
      .xtest_fake_input(kind, detail, 0, self.root, x, y, 0)
      .map_err(|e| RcError::input(format!("XTest: {e}")))?;
    self.conn.flush().map_err(|e| RcError::input(format!("XTest: {e}")))?;
    Ok(())
  }
}

struct Live {
  stop: Arc<AtomicBool>,
  handle: JoinHandle<()>,
}

pub struct X11Backend {
  input: Mutex<Option<Conn>>,
  live: Mutex<Option<Live>>,
}

impl Default for X11Backend {
  fn default() -> Self {
    Self::new()
  }
}

impl X11Backend {
  pub fn new() -> Self {
    Self { input: Mutex::new(None), live: Mutex::new(None) }
  }

  /// 当前进程能否连上 DISPLAY（无桌面 Linux / SSH headless 为 false）。
  /// DISPLAY 未设时直接 false，避免 x11rb 默认连 :0；探测带超时，避免心跳被死套接字卡住。
  pub fn display_available() -> bool {
    match std::env::var("DISPLAY") {
      Ok(d) if !d.trim().is_empty() => Self::display_available_within(Duration::from_millis(300)),
      _ => false,
    }
  }

  fn display_available_within(timeout: Duration) -> bool {
    let (tx, rx) = mpsc::channel();
    let _ = thread::Builder::new().name("x11-probe".into()).spawn(move || {
      let _ = tx.send(Conn::open().is_ok());
    });
    rx.recv_timeout(timeout).unwrap_or(false)
  }

  /// hello.caps：按本机是否有 xdotool / xclip 如实缩小。
  pub fn probe_input_caps() -> Vec<&'static str> {
    let mut caps = vec!["pointer", "key"];
    if command_exists("xdotool") {
      caps.push("text");
    }
    caps
  }

  pub fn probe_clipboard_caps() -> Vec<&'static str> {
    if command_exists("xclip") {
      vec!["text"]
    } else {
      vec![]
    }
  }

  fn with_conn<T>(&self, f: impl FnOnce(&Conn) -> Result<T, RcError>) -> Result<T, RcError> {
    let mut guard = self.input.lock().unwrap_or_else(|e| e.into_inner());
    if guard.is_none() {
      *guard = Some(Conn::open()?);
    }
    let res = f(guard.as_ref().expect("x11 conn"));
    if res.is_err() {
      *guard = None;
    }
    res
  }

  fn is_virtual_desktop() -> bool {
    if std::path::Path::new("/.dockerenv").exists() {
      return true;
    }
    let home = std::env::var("HOME").unwrap_or_else(|_| ".".into());
    std::path::Path::new(&home)
      .join(".config/autoai/desktop-session.json")
      .is_file()
  }

  /// 用 xrandr 改 framebuffer；成功后丢掉缓存连接，下次按新尺寸重开。
  fn resize_fb(width: u32, height: u32) -> Result<(), RcError> {
    let mode = format!("{width}x{height}");
    let out = Command::new("xrandr")
      .args(["--fb", &mode])
      .output()
      .map_err(|e| RcError::capture(format!("xrandr: {e}")))?;
    if !out.status.success() {
      let err = String::from_utf8_lossy(&out.stderr);
      let err = if err.trim().is_empty() {
        String::from_utf8_lossy(&out.stdout).into_owned()
      } else {
        err.into_owned()
      };
      return Err(RcError::capture(format!("xrandr --fb {mode}: {err}")));
    }
    // 等 X 服务器应用新尺寸。
    thread::sleep(Duration::from_millis(120));
    let c = Conn::open()?;
    if (c.width as u32) < width.saturating_sub(16) || (c.height as u32) < height.saturating_sub(16) {
      return Err(RcError::capture(format!(
        "虚拟屏仍为 {}x{}，未能升到 {mode}（Xvfb 初始 framebuffer 不够大）",
        c.width, c.height
      )));
    }
    Ok(())
  }
}

impl Backend for X11Backend {
  fn os(&self) -> &'static str {
    "linux"
  }

  fn input_caps(&self) -> Vec<&'static str> {
    Self::probe_input_caps()
  }

  fn clipboard_caps(&self) -> Vec<&'static str> {
    Self::probe_clipboard_caps()
  }

  fn displays(&self) -> Vec<DisplayInfo> {
    self
      .with_conn(|c| Ok(vec![DisplayInfo { id: 0, width: c.width as u32, height: c.height as u32, scale: 1.0, primary: true }]))
      .unwrap_or_default()
  }

  fn set_display_size(&self, width: u32, height: u32) -> Result<(), RcError> {
    let width = width.clamp(640, 3840);
    let height = height.clamp(480, 2160);
    Self::resize_fb(width, height)?;
    if let Ok(mut guard) = self.input.lock() {
      *guard = None;
    }
    Ok(())
  }

  fn start(&self, cfg: StreamCfg, sink: FrameSink) -> Result<(), RcError> {
    self.stop();
    // 虚拟桌面（云桌 / 本机 Xvfb 会话）统一 1280x800。
    if Self::is_virtual_desktop() {
      let _ = Self::resize_fb(1280, 800);
    }
    let conn = Conn::open()?;
    let stop = Arc::new(AtomicBool::new(false));
    let flag = stop.clone();
    let _ = cfg;
    let handle = std::thread::spawn(move || {
      while !flag.load(Ordering::Relaxed) && sink.alive() {
        let tick = Instant::now();
        let interval = Duration::from_millis(1000 / sink.fps() as u64);
        if sink.ready() {
          if let Ok(frame) = conn.capture(sink.max_edge(), sink.quality(), sink.want_jpeg()) {
            sink.push(frame);
          }
        }
        let spent = tick.elapsed();
        std::thread::sleep(if spent < interval { interval - spent } else { Duration::from_millis(5) });
      }
    });
    *self.live.lock().unwrap_or_else(|e| e.into_inner()) = Some(Live { stop, handle });
    Ok(())
  }

  fn stop(&self) {
    if let Some(live) = self.live.lock().unwrap_or_else(|e| e.into_inner()).take() {
      live.stop.store(true, Ordering::Relaxed);
      if live.handle.thread().id() != thread::current().id() {
        let _ = live.handle.join();
      }
    }
  }

  fn snapshot(&self, _display: u32, max_edge: u32) -> Result<Frame, RcError> {
    self.with_conn(|c| c.capture(max_edge, 80, true))
  }

  fn pointer_move(&self, _display: u32, nx: f64, ny: f64) -> Result<(), RcError> {
    self.with_conn(|c| {
      let x = (nx * (c.width as f64 - 1.0)).round() as i16;
      let y = (ny * (c.height as f64 - 1.0)).round() as i16;
      c.fake(MOTION_NOTIFY, 0, x, y)
    })
  }

  fn button(&self, button: Button, down: bool) -> Result<(), RcError> {
    let detail = match button {
      Button::Left => 1,
      Button::Middle => 2,
      Button::Right => 3,
    };
    self.with_conn(|c| c.fake(if down { BUTTON_PRESS } else { BUTTON_RELEASE }, detail, 0, 0))
  }

  fn wheel(&self, dx: i32, dy: i32) -> Result<(), RcError> {
    self.with_conn(|c| {
      let click = |btn: u8, n: i32| -> Result<(), RcError> {
        for _ in 0..n.unsigned_abs().min(50) {
          c.fake(BUTTON_PRESS, btn, 0, 0)?;
          c.fake(BUTTON_RELEASE, btn, 0, 0)?;
        }
        Ok(())
      };
      if dy != 0 {
        click(if dy > 0 { 5 } else { 4 }, dy)?;
      }
      if dx != 0 {
        click(if dx > 0 { 7 } else { 6 }, dx)?;
      }
      Ok(())
    })
  }

  fn key(&self, code: &str, down: bool) -> Result<(), RcError> {
    let sym = keysym_for_code(code).ok_or_else(|| RcError::input(format!("未知按键: {code}")))?;
    self.with_conn(|c| {
      let kc = *c.keycodes.get(&sym).ok_or_else(|| RcError::input(format!("当前键盘布局没有按键: {code}")))?;
      c.fake(if down { KEY_PRESS } else { KEY_RELEASE }, kc, 0, 0)
    })
  }

  fn text(&self, text: &str) -> Result<(), RcError> {
    let bin = resolve_tool("xdotool").ok_or_else(|| RcError::input("xdotool 未安装"))?;
    let out = Command::new(&bin)
      .args(["type", "--clearmodifiers", "--delay", "8", "--", text])
      .output()
      .map_err(|e| RcError::input(format!("xdotool: {e}")))?;
    if !out.status.success() {
      return Err(RcError::input(String::from_utf8_lossy(&out.stderr).trim().to_string()));
    }
    Ok(())
  }

  fn clipboard_get(&self) -> Result<String, RcError> {
    let bin = resolve_tool("xclip").ok_or_else(|| RcError::unsupported("xclip 未安装"))?;
    let out = Command::new(&bin)
      .args(["-selection", "clipboard", "-o"])
      .stderr(Stdio::null())
      .output()
      .map_err(|e| RcError::unsupported(format!("xclip: {e}")))?;
    if !out.status.success() {
      return Ok(String::new());
    }
    Ok(String::from_utf8_lossy(&out.stdout).into_owned())
  }

  /// 同时写 CLIPBOARD 与 PRIMARY：终端（VTE/xterm）的 Shift+Insert 取 PRIMARY，GTK/Chrome 取 CLIPBOARD。
  /// xclip 先 fork 再占有选区，返回前轮询到内容生效，紧随其后的粘贴键才能取到新内容。
  fn clipboard_set(&self, text: &str) -> Result<(), RcError> {
    let bin = resolve_tool("xclip").ok_or_else(|| RcError::unsupported("xclip 未安装"))?;
    for selection in ["clipboard", "primary"] {
      let mut child = Command::new(&bin)
        .args(["-selection", selection, "-i"])
        .stdin(Stdio::piped())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .map_err(|e| RcError::unsupported(format!("xclip: {e}")))?;
      if let Some(mut stdin) = child.stdin.take() {
        stdin.write_all(text.as_bytes()).map_err(|e| RcError::input(format!("xclip: {e}")))?;
      }
      let _ = child.wait();
    }
    let deadline = Instant::now() + Duration::from_millis(800);
    while Instant::now() < deadline {
      if self.clipboard_get().map(|cur| cur == text).unwrap_or(false) {
        break;
      }
      std::thread::sleep(Duration::from_millis(20));
    }
    Ok(())
  }
}

/// 解析工具二进制：优先 `~/.local/bin/<name>`（按需桌面写入的包装，含 LD_LIBRARY_PATH），
/// 否则回退 PATH（云桌面 / 系统 apt 装的 `which`）。
fn resolve_tool(name: &str) -> Option<String> {
  if let Ok(home) = std::env::var("HOME") {
    let local = PathBuf::from(home).join(".local/bin").join(name);
    if local.is_file() {
      return Some(local.to_string_lossy().into_owned());
    }
  }
  let out = Command::new("which")
    .arg(name)
    .stdout(Stdio::piped())
    .stderr(Stdio::null())
    .output()
    .ok()?;
  if !out.status.success() {
    return None;
  }
  let p = String::from_utf8_lossy(&out.stdout).trim().to_string();
  if p.is_empty() {
    None
  } else {
    Some(p)
  }
}

fn command_exists(name: &str) -> bool {
  resolve_tool(name).is_some()
}

/// KeyboardEvent.code → X keysym。
fn keysym_for_code(code: &str) -> Option<u32> {
  if let Some(c) = code.strip_prefix("Key") {
    let ch = c.chars().next()?;
    if c.len() == 1 && ch.is_ascii_uppercase() {
      return Some(ch.to_ascii_lowercase() as u32);
    }
  }
  if let Some(d) = code.strip_prefix("Digit") {
    let ch = d.chars().next()?;
    if d.len() == 1 && ch.is_ascii_digit() {
      return Some(ch as u32);
    }
  }
  if let Some(n) = code.strip_prefix('F') {
    if let Ok(n) = n.parse::<u32>() {
      if (1..=24).contains(&n) {
        return Some(0xffbd + n);
      }
    }
  }
  if let Some(n) = code.strip_prefix("Numpad") {
    if let Ok(d) = n.parse::<u32>() {
      if d <= 9 {
        return Some(0xffb0 + d);
      }
    }
  }
  Some(match code {
    "Enter" | "NumpadEnter" => 0xff0d,
    "Escape" => 0xff1b,
    "Backspace" => 0xff08,
    "Tab" => 0xff09,
    "Space" => 0x20,
    "Minus" => 0x2d,
    "Equal" => 0x3d,
    "BracketLeft" => 0x5b,
    "BracketRight" => 0x5d,
    "Backslash" => 0x5c,
    "Semicolon" => 0x3b,
    "Quote" => 0x27,
    "Backquote" => 0x60,
    "Comma" => 0x2c,
    "Period" => 0x2e,
    "Slash" => 0x2f,
    "CapsLock" => 0xffe5,
    "ShiftLeft" => 0xffe1,
    "ShiftRight" => 0xffe2,
    "ControlLeft" => 0xffe3,
    "ControlRight" => 0xffe4,
    "AltLeft" => 0xffe9,
    "AltRight" => 0xffea,
    "MetaLeft" => 0xffeb,
    "MetaRight" => 0xffec,
    "ContextMenu" => 0xff67,
    "Insert" => 0xff63,
    "Delete" => 0xffff,
    "Home" => 0xff50,
    "End" => 0xff57,
    "PageUp" => 0xff55,
    "PageDown" => 0xff56,
    "ArrowLeft" => 0xff51,
    "ArrowUp" => 0xff52,
    "ArrowRight" => 0xff53,
    "ArrowDown" => 0xff54,
    "PrintScreen" => 0xff61,
    "ScrollLock" => 0xff14,
    "Pause" => 0xff13,
    "NumLock" => 0xff7f,
    "NumpadAdd" => 0xffab,
    "NumpadSubtract" => 0xffad,
    "NumpadMultiply" => 0xffaa,
    "NumpadDivide" => 0xffaf,
    "NumpadDecimal" => 0xffae,
    _ => return None,
  })
}

#[cfg(test)]
mod tests {
  use super::keysym_for_code;
  use super::{Backend, X11Backend};

  #[test]
  fn empty_display_is_unavailable() {
    let old = std::env::var("DISPLAY").ok();
    std::env::remove_var("DISPLAY");
    assert!(!X11Backend::display_available());
    match old {
      Some(v) => std::env::set_var("DISPLAY", v),
      None => std::env::remove_var("DISPLAY"),
    }
  }

  /// 需要 DISPLAY：`cargo test --features x11 -- --ignored live_display`
  #[test]
  #[ignore]
  fn live_display() {
    let b = X11Backend::new();
    let d = b.displays();
    assert_eq!(d.len(), 1);
    let f = b.snapshot(0, 640).expect("snapshot");
    assert!(f.width <= 640 && f.height <= 640);
    assert_eq!(&f.jpeg[..2], &[0xff, 0xd8]);
    b.pointer_move(0, 0.5, 0.5).expect("move");
    b.key("ShiftLeft", true).expect("key down");
    b.key("ShiftLeft", false).expect("key up");
    b.wheel(0, 1).expect("wheel");
  }

  #[test]
  fn maps_common_codes() {
    assert_eq!(keysym_for_code("KeyA"), Some(0x61));
    assert_eq!(keysym_for_code("Digit7"), Some(0x37));
    assert_eq!(keysym_for_code("F1"), Some(0xffbe));
    assert_eq!(keysym_for_code("F12"), Some(0xffc9));
    assert_eq!(keysym_for_code("Enter"), Some(0xff0d));
    assert_eq!(keysym_for_code("Nope"), None);
  }
}
