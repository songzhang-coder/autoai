//! Android 远控后端：screencap 取画面，input 点按/滑动/按键。
//! Termux 无 DUMP 权限时走 `su -c`（模拟器 / 已 root 真机）。

use super::image::{touch_scroll, PixelOrder};
use super::{Backend, Button, DisplayInfo, Frame, FrameSink, RcError, StreamCfg};
use std::io::Cursor;
use std::process::{Command, Output, Stdio};
use std::sync::atomic::{AtomicBool, AtomicI32, AtomicU32, Ordering};
use std::sync::{Arc, Mutex};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};

struct Live {
  stop: Arc<AtomicBool>,
  handle: JoinHandle<()>,
}

pub struct AndroidBackend {
  live: Mutex<Option<Live>>,
  width: AtomicU32,
  height: AtomicU32,
  last_x: AtomicI32,
  last_y: AtomicI32,
  down_x: AtomicI32,
  down_y: AtomicI32,
  buttons: AtomicU32,
}

impl Default for AndroidBackend {
  fn default() -> Self {
    Self::new()
  }
}

impl AndroidBackend {
  pub fn new() -> Self {
    let (w, h) = display_size();
    Self {
      live: Mutex::new(None),
      width: AtomicU32::new(w),
      height: AtomicU32::new(h),
      last_x: AtomicI32::new(w as i32 / 2),
      last_y: AtomicI32::new(h as i32 / 2),
      down_x: AtomicI32::new(0),
      down_y: AtomicI32::new(0),
      buttons: AtomicU32::new(0),
    }
  }

  fn px(&self, nx: f64, ny: f64) -> (i32, i32) {
    let w = self.width.load(Ordering::Relaxed).max(1) as f64;
    let h = self.height.load(Ordering::Relaxed).max(1) as f64;
    let x = (nx.clamp(0.0, 1.0) * (w - 1.0)).round() as i32;
    let y = (ny.clamp(0.0, 1.0) * (h - 1.0)).round() as i32;
    (x, y)
  }

  fn remember_native(&self, w: u32, h: u32) {
    if w > 0 && h > 0 {
      self.width.store(w, Ordering::Relaxed);
      self.height.store(h, Ordering::Relaxed);
    }
  }
}

impl Backend for AndroidBackend {
  fn os(&self) -> &'static str {
    "android"
  }

  fn clipboard_caps(&self) -> Vec<&'static str> {
    vec![]
  }

  fn displays(&self) -> Vec<DisplayInfo> {
    let (w, h) = display_size();
    vec![DisplayInfo { id: 0, width: w, height: h, scale: 1.0, primary: true }]
  }

  fn start(&self, _cfg: StreamCfg, sink: FrameSink) -> Result<(), RcError> {
    self.stop();
    let (probe, nw, nh) = capture_jpeg(sink.max_edge(), sink.quality())?;
    self.remember_native(nw, nh);
    let _ = probe;
    let stop = Arc::new(AtomicBool::new(false));
    let flag = stop.clone();
    let handle = thread::spawn(move || {
      while !flag.load(Ordering::Relaxed) && sink.alive() {
        let tick = Instant::now();
        let interval = Duration::from_millis(1000 / sink.fps() as u64);
        if sink.ready() {
          if let Ok((frame, _, _)) = capture_jpeg(sink.max_edge(), sink.quality()) {
            sink.push(frame);
          }
        }
        let spent = tick.elapsed();
        thread::sleep(if spent < interval { interval - spent } else { Duration::from_millis(8) });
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
    let (frame, nw, nh) = capture_jpeg(max_edge, 80)?;
    self.remember_native(nw, nh);
    Ok(frame)
  }

  fn pointer_move(&self, _display: u32, nx: f64, ny: f64) -> Result<(), RcError> {
    let (x, y) = self.px(nx, ny);
    self.last_x.store(x, Ordering::Relaxed);
    self.last_y.store(y, Ordering::Relaxed);
    Ok(())
  }

  fn button(&self, button: Button, down: bool) -> Result<(), RcError> {
    if button != Button::Left {
      return Ok(());
    }
    let x = self.last_x.load(Ordering::Relaxed);
    let y = self.last_y.load(Ordering::Relaxed);
    if down {
      self.down_x.store(x, Ordering::Relaxed);
      self.down_y.store(y, Ordering::Relaxed);
      self.buttons.store(1, Ordering::Relaxed);
      return Ok(());
    }
    self.buttons.store(0, Ordering::Relaxed);
    let x0 = self.down_x.load(Ordering::Relaxed);
    let y0 = self.down_y.load(Ordering::Relaxed);
    let dist = (x - x0).abs().max((y - y0).abs());
    if dist < 8 {
      inject_tap(x, y)
    } else {
      inject_swipe(x0, y0, x, y, 120)
    }
  }

  fn wheel(&self, _dx: i32, dy: i32) -> Result<(), RcError> {
    if dy == 0 {
      return Ok(());
    }
    let x = self.last_x.load(Ordering::Relaxed);
    let y = self.last_y.load(Ordering::Relaxed);
    let h = self.height.load(Ordering::Relaxed) as i32;
    let (y2, dur) = touch_scroll(y, h, dy);
    inject_swipe(x, y, x, y2, dur)
  }

  fn key(&self, code: &str, down: bool) -> Result<(), RcError> {
    if !down {
      return Ok(());
    }
    let keycode = android_key(code).ok_or_else(|| RcError::input(format!("未知按键: {code}")))?;
    inject_key(keycode)
  }

  fn text(&self, text: &str) -> Result<(), RcError> {
    for chunk in text.split('\n') {
      if !chunk.is_empty() {
        inject_text(chunk)?;
      }
      if text.contains('\n') {
        inject_key(66)?;
      }
    }
    Ok(())
  }

  fn clipboard_get(&self) -> Result<String, RcError> {
    Err(RcError::unsupported("该设备不支持剪贴板"))
  }

  fn clipboard_set(&self, _text: &str) -> Result<(), RcError> {
    Err(RcError::unsupported("该设备不支持剪贴板"))
  }
}

fn capture_jpeg(max_edge: u32, quality: u8) -> Result<(Frame, u32, u32), RcError> {
  // Flutter App 用 MediaProjection 写 JPEG；App UID 跑不了 /system/bin/screencap。
  if let Ok(path) = std::env::var("AUTOAI_FRAME_JPEG") {
    if let Ok(jpeg) = std::fs::read(&path) {
      if jpeg.len() > 100 && jpeg[0] == 0xFF && jpeg[1] == 0xD8 {
        let (w, h) = jpeg_size(&jpeg).unwrap_or_else(display_size);
        let _ = (max_edge, quality);
        return Ok((Frame { jpeg, width: w, height: h, rgb: None }, w, h));
      }
    }
  }
  let png = run_out("screencap", &["-p"])?;
  if png.len() < 24 || &png[..8] != b"\x89PNG\r\n\x1a\n" {
    return Err(RcError::capture("screencap 未返回 PNG"));
  }
  let (rgba, w, h) = decode_png_rgba(&png)?;
  let stride = w as usize * 4;
  let (ow, oh) = crate::rc::image::fit(w, h, max_edge);
  let rgb = crate::rc::image::scale_to_rgb(&rgba, w, h, stride, PixelOrder::Rgba, ow, oh);
  let jpeg = crate::rc::image::encode_jpeg(&rgb, ow, oh, quality).map_err(RcError::capture)?;
  Ok((Frame { jpeg, width: ow, height: oh, rgb: Some(rgb) }, w, h))
}

fn jpeg_size(jpeg: &[u8]) -> Option<(u32, u32)> {
  let mut i = 2usize;
  while i + 9 < jpeg.len() {
    if jpeg[i] != 0xFF {
      return None;
    }
    let marker = jpeg[i + 1];
    if marker == 0xD9 || marker == 0xDA {
      return None;
    }
    let len = u16::from_be_bytes([jpeg[i + 2], jpeg[i + 3]]) as usize;
    if len < 2 || i + 2 + len > jpeg.len() {
      return None;
    }
    // SOF0 / SOF2
    if matches!(marker, 0xC0 | 0xC2) && len >= 7 {
      let h = u16::from_be_bytes([jpeg[i + 5], jpeg[i + 6]]) as u32;
      let w = u16::from_be_bytes([jpeg[i + 7], jpeg[i + 8]]) as u32;
      if w > 0 && h > 0 {
        return Some((w, h));
      }
    }
    i += 2 + len;
  }
  None
}

fn decode_png_rgba(png: &[u8]) -> Result<(Vec<u8>, u32, u32), RcError> {
  let mut dec = png::Decoder::new(Cursor::new(png));
  dec.set_transformations(png::Transformations::EXPAND | png::Transformations::STRIP_16);
  let mut reader = dec.read_info().map_err(|e| RcError::capture(format!("PNG: {e}")))?;
  let mut buf = vec![0u8; reader.output_buffer_size()];
  let info = reader.next_frame(&mut buf).map_err(|e| RcError::capture(format!("PNG: {e}")))?;
  let (w, h) = (info.width, info.height);
  match info.color_type {
    png::ColorType::Rgba => Ok((buf[..info.buffer_size()].to_vec(), w, h)),
    png::ColorType::Rgb => {
      let rgb = &buf[..info.buffer_size()];
      let mut rgba = Vec::with_capacity(w as usize * h as usize * 4);
      for px in rgb.chunks(3) {
        rgba.extend_from_slice(&[px[0], px[1], px[2], 255]);
      }
      Ok((rgba, w, h))
    }
    other => Err(RcError::capture(format!("PNG 色型 {other:?}"))),
  }
}

/// 本机分辨率（`wm size`，失败则试截一帧）。Computer* 与远控共用。
pub(crate) fn display_size() -> (u32, u32) {
  if let Ok(out) = run_out("wm", &["size"]) {
    let text = String::from_utf8_lossy(&out);
    for line in text.lines().rev() {
      if let Some((_, rest)) = line.split_once(':') {
        let rest = rest.trim();
        if let Some((w, h)) = rest.split_once('x') {
          if let (Ok(w), Ok(h)) = (w.trim().parse::<u32>(), h.trim().parse::<u32>()) {
            if w > 0 && h > 0 {
              return (w, h);
            }
          }
        }
      }
    }
  }
  if let Ok((_, w, h)) = capture_jpeg(0, 40) {
    return (w, h);
  }
  (1280, 720)
}

/// 跑系统命令并取 stdout 文本；权限不足时自动 `su -c`。Computer* 与远控共用。
pub(crate) fn shell_stdout(bin: &str, args: &[&str]) -> Result<String, String> {
  let out = run(bin, args).map_err(|e| e.message)?;
  let stdout = String::from_utf8_lossy(&out.stdout).into_owned();
  if out.status.success() {
    return Ok(stdout);
  }
  let err = String::from_utf8_lossy(&out.stderr);
  let msg = err.trim();
  if msg.is_empty() {
    Ok(stdout)
  } else {
    Err(msg.to_string())
  }
}

fn inject_tap(x: i32, y: i32) -> Result<(), RcError> {
  if input_ready() && queue_input(&format!(r#"{{"op":"tap","x":{x},"y":{y}}}"#)).is_ok() {
    return Ok(());
  }
  run_ok("input", &["tap", &x.to_string(), &y.to_string()])
}

fn inject_swipe(x0: i32, y0: i32, x1: i32, y1: i32, ms: i32) -> Result<(), RcError> {
  if input_ready()
    && queue_input(&format!(
      r#"{{"op":"swipe","x0":{x0},"y0":{y0},"x1":{x1},"y1":{y1},"ms":{ms}}}"#
    ))
    .is_ok()
  {
    return Ok(());
  }
  run_ok(
    "input",
    &[
      "swipe",
      &x0.to_string(),
      &y0.to_string(),
      &x1.to_string(),
      &y1.to_string(),
      &ms.to_string(),
    ],
  )
}

fn inject_key(code: i32) -> Result<(), RcError> {
  // Escape 在 Android 远控里当返回键用（无障碍 / keyevent BACK）。
  let code = if code == 111 { 4 } else { code };
  if input_ready() && queue_input(&format!(r#"{{"op":"key","code":{code}}}"#)).is_ok() {
    return Ok(());
  }
  run_ok("input", &["keyevent", &code.to_string()])
}

fn inject_text(text: &str) -> Result<(), RcError> {
  let escaped = text.replace('\\', "\\\\").replace('"', "\\\"");
  if input_ready() && queue_input(&format!(r#"{{"op":"text","t":"{escaped}"}}"#)).is_ok() {
    return Ok(());
  }
  let shell_esc = text.replace(' ', "%s");
  run_ok("input", &["text", &shell_esc])
}

/// 无障碍服务连上后写 `input.ready`；未就绪时写队列会「成功」但无人消费。
fn input_ready() -> bool {
  let Ok(queue) = std::env::var("AUTOAI_INPUT_QUEUE") else {
    return false;
  };
  let ready = std::path::Path::new(&queue)
    .parent()
    .map(|p| p.join("input.ready"))
    .unwrap_or_else(|| std::path::PathBuf::from("input.ready"));
  ready.is_file()
}

/// App 无障碍服务队列（AUTOAI_INPUT_QUEUE）；仅在 input.ready 存在时走这里。
fn queue_input(line: &str) -> Result<(), RcError> {
  let path = std::env::var("AUTOAI_INPUT_QUEUE").map_err(|_| RcError::input("无障碍输入未配置"))?;
  use std::io::Write;
  let mut f = std::fs::OpenOptions::new()
    .create(true)
    .append(true)
    .open(&path)
    .map_err(|e| RcError::input(format!("写输入队列: {e}")))?;
  writeln!(f, "{line}").map_err(|e| RcError::input(format!("写输入队列: {e}")))?;
  let _ = f.flush();
  Ok(())
}

fn run_ok(bin: &str, args: &[&str]) -> Result<(), RcError> {
  let out = run(bin, args)?;
  if out.status.success() {
    return Ok(());
  }
  let err = String::from_utf8_lossy(&out.stderr);
  Err(RcError::input(err.trim().to_string()))
}

fn run_out(bin: &str, args: &[&str]) -> Result<Vec<u8>, RcError> {
  let out = run(bin, args)?;
  if out.status.success() && !out.stdout.is_empty() {
    return Ok(out.stdout);
  }
  let err = String::from_utf8_lossy(&out.stderr);
  Err(RcError::capture(if err.trim().is_empty() { format!("{bin} 失败") } else { err.trim().into() }))
}

fn su_path() -> Option<&'static str> {
  for p in ["/system/xbin/su", "/system/bin/su", "/sbin/su"] {
    if std::path::Path::new(p).is_file() {
      return Some(p);
    }
  }
  None
}

fn run(bin: &str, args: &[&str]) -> Result<Output, RcError> {
  let path = tool_path(bin);
  match invoke(&path, args) {
    Ok(out) if out.status.success() => return Ok(out),
    Ok(out) if !needs_root(&out) => return Ok(out),
    Ok(_) | Err(_) => {}
  }
  let Some(su) = su_path() else {
    return Err(RcError::input(format!(
      "{bin} 权限不足，且设备无 root；请在系统设置开启 AutoAI 无障碍（远控键鼠）"
    )));
  };
  let quoted = std::iter::once(path.as_str())
    .chain(args.iter().copied())
    .map(sh_quote)
    .collect::<Vec<_>>()
    .join(" ");
  invoke(su, &["-c", &quoted]).map_err(|e| RcError::capture(format!("su {bin}: {}", e.message)))
}

fn invoke(bin: &str, args: &[&str]) -> Result<Output, RcError> {
  Command::new(bin)
    .args(args)
    .stdin(Stdio::null())
    .output()
    .map_err(|e| RcError::capture(format!("{bin}: {e}")))
}

fn needs_root(out: &Output) -> bool {
  let err = String::from_utf8_lossy(&out.stderr).to_ascii_lowercase();
  err.contains("permission") || err.contains("denied")
}

fn tool_path(bin: &str) -> String {
  for dir in ["/system/bin", "/system/xbin"] {
    let p = format!("{dir}/{bin}");
    if std::path::Path::new(&p).is_file() {
      return p;
    }
  }
  if let Ok(prefix) = std::env::var("PREFIX") {
    let p = format!("{prefix}/bin/{bin}");
    if std::path::Path::new(&p).is_file() {
      return p;
    }
  }
  bin.to_string()
}

fn sh_quote(s: &str) -> String {
  if s.bytes().all(|b| b.is_ascii_alphanumeric() || matches!(b, b'-' | b'_' | b'.' | b'/' | b':')) {
    return s.to_string();
  }
  format!("'{}'", s.replace('\'', r"'\''"))
}

fn android_key(code: &str) -> Option<i32> {
  Some(match code {
    "Enter" | "NumpadEnter" => 66,
    "Backspace" => 67,
    "Tab" => 61,
    "Space" => 62,
    "Delete" => 112,
    "Home" | "BrowserHome" => 3,
    "BrowserBack" | "GoBack" | "Back" | "Escape" => 4,
    "AppSwitch" => 187,
    "End" => 123,
    "PageUp" => 92,
    "PageDown" => 93,
    "ArrowLeft" => 21,
    "ArrowUp" => 19,
    "ArrowRight" => 22,
    "ArrowDown" => 20,
    "F1" => 131,
    "F2" => 132,
    "F3" => 133,
    "F4" => 134,
    "F5" => 135,
    "F6" => 136,
    "F7" => 137,
    "F8" => 138,
    "F9" => 139,
    "F10" => 140,
    "F11" => 141,
    "F12" => 142,
    "ShiftLeft" | "ShiftRight" => 59,
    "ControlLeft" | "ControlRight" => 113,
    "AltLeft" | "AltRight" => 57,
    "MetaLeft" | "MetaRight" => 117,
    other => {
      if let Some(c) = other.strip_prefix("Key") {
        if c.len() == 1 {
          let ch = c.as_bytes()[0];
          if ch.is_ascii_uppercase() {
            return Some(i32::from(ch - b'A') + 29);
          }
        }
      }
      if let Some(d) = other.strip_prefix("Digit") {
        if d.len() == 1 && d.as_bytes()[0].is_ascii_digit() {
          return Some(i32::from(d.as_bytes()[0] - b'0') + 7);
        }
      }
      return None;
    }
  })
}
