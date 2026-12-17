//! macOS 远控后端：ScreenCaptureKit 采集、CGEvent 注入键鼠、pbcopy/pbpaste 剪贴板。
//! 屏幕录制与辅助功能权限缺失时回 permission_denied，由远控页引导用户授权。

use crate::rc::image::{encode_jpeg, fit};
use crate::rc::{Backend, Button, DisplayInfo, Frame, FrameSink, RcError, StreamCfg};
use screencapturekit::prelude::*;
use std::io::Write;
use std::os::raw::c_void;
use std::process::{Command, Stdio};
use std::sync::atomic::{AtomicBool, AtomicU32, AtomicU64, Ordering};
use std::sync::mpsc;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

#[repr(C)]
#[derive(Clone, Copy)]
struct CGPoint {
  x: f64,
  y: f64,
}

#[repr(C)]
#[derive(Clone, Copy)]
struct CGSize {
  width: f64,
  height: f64,
}

#[repr(C)]
#[derive(Clone, Copy)]
struct CGRect {
  origin: CGPoint,
  size: CGSize,
}

#[link(name = "CoreGraphics", kind = "framework")]
extern "C" {
  fn CGMainDisplayID() -> u32;
  fn CGDisplayBounds(display: u32) -> CGRect;
  fn CGDisplayPixelsWide(display: u32) -> usize;
  fn CGEventCreate(source: *const c_void) -> *mut c_void;
  fn CGEventGetLocation(event: *mut c_void) -> CGPoint;
  fn CGEventCreateMouseEvent(source: *const c_void, kind: u32, point: CGPoint, button: u32) -> *mut c_void;
  fn CGEventCreateKeyboardEvent(source: *const c_void, keycode: u16, down: bool) -> *mut c_void;
  fn CGEventCreateScrollWheelEvent2(source: *const c_void, units: u32, count: u32, w1: i32, w2: i32, w3: i32) -> *mut c_void;
  fn CGEventKeyboardSetUnicodeString(event: *mut c_void, len: usize, chars: *const u16);
  fn CGEventSetFlags(event: *mut c_void, flags: u64);
  fn CGEventSetIntegerValueField(event: *mut c_void, field: u32, value: i64);
  fn CGEventPost(tap: u32, event: *mut c_void);
}

#[link(name = "CoreFoundation", kind = "framework")]
extern "C" {
  fn CFRelease(cf: *const c_void);
}

#[link(name = "ApplicationServices", kind = "framework")]
extern "C" {
  fn AXIsProcessTrusted() -> u8;
}

const HID_TAP: u32 = 0;
const MOUSE_MOVED: u32 = 5;
const LEFT_DOWN: u32 = 1;
const LEFT_UP: u32 = 2;
const RIGHT_DOWN: u32 = 3;
const RIGHT_UP: u32 = 4;
const LEFT_DRAGGED: u32 = 6;
const RIGHT_DRAGGED: u32 = 7;
const OTHER_DOWN: u32 = 25;
const OTHER_UP: u32 = 26;
const OTHER_DRAGGED: u32 = 27;
const FIELD_CLICK_STATE: u32 = 1;
const SCROLL_UNIT_LINE: u32 = 1;

const FLAG_SHIFT: u64 = 0x20000;
const FLAG_CONTROL: u64 = 0x40000;
const FLAG_OPTION: u64 = 0x80000;
const FLAG_COMMAND: u64 = 0x100000;

struct Live {
  stream: SCStream,
}

pub struct MacBackend {
  live: Mutex<Option<Live>>,
  buttons: AtomicU32,
  flags: AtomicU64,
  click: Mutex<(Instant, u32, i64)>,
}

impl Default for MacBackend {
  fn default() -> Self {
    Self::new()
  }
}

impl MacBackend {
  pub fn new() -> Self {
    Self {
      live: Mutex::new(None),
      buttons: AtomicU32::new(0),
      flags: AtomicU64::new(0),
      click: Mutex::new((Instant::now() - Duration::from_secs(10), 0, 0)),
    }
  }

  fn require_accessibility(&self) -> Result<(), RcError> {
    if unsafe { AXIsProcessTrusted() } == 0 {
      return Err(RcError::permission("请在「系统设置 → 隐私与安全性 → 辅助功能」中允许 AutoAI Runtime，远控才能操作本机"));
    }
    Ok(())
  }

  fn post(&self, event: *mut c_void) -> Result<(), RcError> {
    if event.is_null() {
      return Err(RcError::input("创建输入事件失败"));
    }
    unsafe {
      CGEventSetFlags(event, self.flags.load(Ordering::Relaxed));
      CGEventPost(HID_TAP, event);
      CFRelease(event as *const c_void);
    }
    Ok(())
  }

  fn cursor() -> CGPoint {
    unsafe {
      let ev = CGEventCreate(std::ptr::null());
      if ev.is_null() {
        return CGPoint { x: 0.0, y: 0.0 };
      }
      let p = CGEventGetLocation(ev);
      CFRelease(ev as *const c_void);
      p
    }
  }
}

fn main_bounds() -> CGRect {
  unsafe { CGDisplayBounds(CGMainDisplayID()) }
}

impl Backend for MacBackend {
  fn os(&self) -> &'static str {
    "macos"
  }

  fn displays(&self) -> Vec<DisplayInfo> {
    let b = main_bounds();
    let px = unsafe { CGDisplayPixelsWide(CGMainDisplayID()) } as f64;
    let scale = if b.size.width > 0.0 { (px / b.size.width).max(1.0) } else { 1.0 };
    vec![DisplayInfo { id: 0, width: b.size.width as u32, height: b.size.height as u32, scale, primary: true }]
  }

  fn start(&self, cfg: StreamCfg, sink: FrameSink) -> Result<(), RcError> {
    self.stop();
    let content = SCShareableContent::get()
      .map_err(|e| RcError::permission(format!("请在「系统设置 → 隐私与安全性 → 屏幕录制」中允许 AutoAI Runtime：{e:?}")))?;
    let display = content
      .displays()
      .into_iter()
      .next()
      .ok_or_else(|| RcError::capture("没有可用显示器"))?;
    let self_pid = std::process::id() as i32;
    let self_apps: Vec<_> = content.applications().into_iter().filter(|a| a.process_id() == self_pid).collect();
    let filter = if self_apps.is_empty() {
      SCContentFilter::create()
        .with_display(&display)
        .with_excluding_windows(&[])
        .build()
        .map_err(|e| RcError::capture(format!("SCContentFilter: {e:?}")))?
    } else {
      let refs: Vec<&_> = self_apps.iter().collect();
      SCContentFilter::create()
        .with_display(&display)
        .with_excluding_applications(&refs, &[])
        .build()
        .map_err(|e| RcError::capture(format!("SCContentFilter: {e:?}")))?
    };
    let b = main_bounds();
    let px = unsafe { CGDisplayPixelsWide(CGMainDisplayID()) } as f64;
    let scale = if b.size.width > 0.0 { (px / b.size.width).max(1.0) } else { 1.0 };
    let (width, height) = fit((b.size.width * scale) as u32, (b.size.height * scale) as u32, cfg.max_edge);
    let interval = CMTime::new(1, cfg.fps.max(1) as i32);
    let config = SCStreamConfiguration::new()
      .with_width(width)
      .with_height(height)
      .with_pixel_format(PixelFormat::BGRA)
      .with_minimum_frame_interval(&interval);
    let mut stream = SCStream::new(&filter, &config).map_err(|e| RcError::capture(format!("SCStream: {e:?}")))?;
    stream
      .add_output_handler(FrameHandler { sink }, SCStreamOutputType::Screen)
      .map_err(|e| RcError::capture(format!("add_output_handler: {e:?}")))?;
    stream.start_capture().map_err(|e| RcError::capture(format!("start_capture: {e:?}")))?;
    *self.live.lock().unwrap_or_else(|e| e.into_inner()) = Some(Live { stream });
    Ok(())
  }

  fn stop(&self) {
    if let Some(live) = self.live.lock().unwrap_or_else(|e| e.into_inner()).take() {
      let _ = live.stream.stop_capture();
    }
  }

  fn snapshot(&self, _display: u32, max_edge: u32) -> Result<Frame, RcError> {
    // 与推流同一路径：ScreenCaptureKit 单帧，避免 screencapture CLI 双路径。
    let content = SCShareableContent::get()
      .map_err(|e| RcError::permission(format!("请在「系统设置 → 隐私与安全性 → 屏幕录制」中允许 AutoAI Runtime：{e:?}")))?;
    let display = content
      .displays()
      .into_iter()
      .next()
      .ok_or_else(|| RcError::capture("没有可用显示器"))?;
    let filter = SCContentFilter::create()
      .with_display(&display)
      .with_excluding_windows(&[])
      .build()
      .map_err(|e| RcError::capture(format!("SCContentFilter: {e:?}")))?;
    let b = main_bounds();
    let px = unsafe { CGDisplayPixelsWide(CGMainDisplayID()) } as f64;
    let scale = if b.size.width > 0.0 { (px / b.size.width).max(1.0) } else { 1.0 };
    let edge = if max_edge == 0 { 1600 } else { max_edge };
    let (width, height) = fit((b.size.width * scale) as u32, (b.size.height * scale) as u32, edge);
    let config = SCStreamConfiguration::new()
      .with_width(width)
      .with_height(height)
      .with_pixel_format(PixelFormat::BGRA)
      .with_minimum_frame_interval(&CMTime::new(1, 30));
    let (tx, rx) = mpsc::sync_channel::<Result<Frame, String>>(1);
    let taken = Arc::new(AtomicBool::new(false));
    let mut stream = SCStream::new(&filter, &config).map_err(|e| RcError::capture(format!("SCStream: {e:?}")))?;
    stream
      .add_output_handler(SnapshotHandler { tx, taken, quality: 80, max_edge: edge }, SCStreamOutputType::Screen)
      .map_err(|e| RcError::capture(format!("add_output_handler: {e:?}")))?;
    stream.start_capture().map_err(|e| RcError::capture(format!("start_capture: {e:?}")))?;
    let frame = rx.recv_timeout(Duration::from_secs(3)).map_err(|_| RcError::capture("截图超时"))?;
    let _ = stream.stop_capture();
    frame.map_err(RcError::capture)
  }

  fn pointer_move(&self, _display: u32, nx: f64, ny: f64) -> Result<(), RcError> {
    self.require_accessibility()?;
    let b = main_bounds();
    let p = CGPoint { x: b.origin.x + nx * b.size.width, y: b.origin.y + ny * b.size.height };
    let held = self.buttons.load(Ordering::Relaxed);
    let (kind, button) = if held & 1 != 0 {
      (LEFT_DRAGGED, 0)
    } else if held & 2 != 0 {
      (RIGHT_DRAGGED, 1)
    } else if held & 4 != 0 {
      (OTHER_DRAGGED, 2)
    } else {
      (MOUSE_MOVED, 0)
    };
    self.post(unsafe { CGEventCreateMouseEvent(std::ptr::null(), kind, p, button) })
  }

  fn button(&self, button: Button, down: bool) -> Result<(), RcError> {
    self.require_accessibility()?;
    let (mask, cg_button, kind) = match (button, down) {
      (Button::Left, true) => (1, 0, LEFT_DOWN),
      (Button::Left, false) => (1, 0, LEFT_UP),
      (Button::Right, true) => (2, 1, RIGHT_DOWN),
      (Button::Right, false) => (2, 1, RIGHT_UP),
      (Button::Middle, true) => (4, 2, OTHER_DOWN),
      (Button::Middle, false) => (4, 2, OTHER_UP),
    };
    if down {
      self.buttons.fetch_or(mask, Ordering::Relaxed);
    } else {
      self.buttons.fetch_and(!mask, Ordering::Relaxed);
    }
    let p = Self::cursor();
    let count = {
      let mut c = self.click.lock().unwrap_or_else(|e| e.into_inner());
      let key = (p.x as i64) << 20 ^ (p.y as i64);
      if down {
        if c.0.elapsed() < Duration::from_millis(400) && c.2 == key {
          c.1 += 1;
        } else {
          c.1 = 1;
        }
        c.0 = Instant::now();
        c.2 = key;
      }
      c.1.max(1)
    };
    let ev = unsafe { CGEventCreateMouseEvent(std::ptr::null(), kind, p, cg_button) };
    if !ev.is_null() {
      unsafe { CGEventSetIntegerValueField(ev, FIELD_CLICK_STATE, count as i64) };
    }
    self.post(ev)
  }

  fn wheel(&self, dx: i32, dy: i32) -> Result<(), RcError> {
    self.require_accessibility()?;
    self.post(unsafe { CGEventCreateScrollWheelEvent2(std::ptr::null(), SCROLL_UNIT_LINE, 2, -dy, -dx, 0) })
  }

  fn key(&self, code: &str, down: bool) -> Result<(), RcError> {
    self.require_accessibility()?;
    let keycode = mac_keycode(code).ok_or_else(|| RcError::input(format!("未知按键: {code}")))?;
    let flag = match code {
      "ShiftLeft" | "ShiftRight" => FLAG_SHIFT,
      "ControlLeft" | "ControlRight" => FLAG_CONTROL,
      "AltLeft" | "AltRight" => FLAG_OPTION,
      "MetaLeft" | "MetaRight" => FLAG_COMMAND,
      _ => 0,
    };
    if flag != 0 {
      if down {
        self.flags.fetch_or(flag, Ordering::Relaxed);
      } else {
        self.flags.fetch_and(!flag, Ordering::Relaxed);
      }
    }
    self.post(unsafe { CGEventCreateKeyboardEvent(std::ptr::null(), keycode, down) })
  }

  fn text(&self, text: &str) -> Result<(), RcError> {
    self.require_accessibility()?;
    let units: Vec<u16> = text.encode_utf16().collect();
    for chunk in units.chunks(16) {
      for down in [true, false] {
        let ev = unsafe { CGEventCreateKeyboardEvent(std::ptr::null(), 0, down) };
        if ev.is_null() {
          return Err(RcError::input("创建输入事件失败"));
        }
        unsafe {
          CGEventKeyboardSetUnicodeString(ev, chunk.len(), chunk.as_ptr());
          CGEventSetFlags(ev, 0);
          CGEventPost(HID_TAP, ev);
          CFRelease(ev as *const c_void);
        }
      }
      std::thread::sleep(Duration::from_millis(4));
    }
    Ok(())
  }

  fn clipboard_get(&self) -> Result<String, RcError> {
    let out = Command::new("pbpaste")
      .env("LANG", "en_US.UTF-8")
      .stderr(Stdio::null())
      .output()
      .map_err(|e| RcError::unsupported(format!("pbpaste: {e}")))?;
    Ok(String::from_utf8_lossy(&out.stdout).into_owned())
  }

  fn clipboard_set(&self, text: &str) -> Result<(), RcError> {
    let mut child = Command::new("pbcopy")
      .env("LANG", "en_US.UTF-8")
      .stdin(Stdio::piped())
      .spawn()
      .map_err(|e| RcError::unsupported(format!("pbcopy: {e}")))?;
    if let Some(mut stdin) = child.stdin.take() {
      stdin.write_all(text.as_bytes()).map_err(|e| RcError::input(format!("pbcopy: {e}")))?;
    }
    let _ = child.wait();
    Ok(())
  }
}

struct FrameHandler {
  sink: FrameSink,
}

impl SCStreamOutputTrait for FrameHandler {
  fn did_output_sample_buffer(&self, sample: CMSampleBuffer, output_type: SCStreamOutputType) {
    if !matches!(output_type, SCStreamOutputType::Screen) || !self.sink.ready() {
      return;
    }
    let Some(pixel_buffer) = sample.pixel_buffer() else {
      return;
    };
    if let Ok(frame) =
      encode_pixel_buffer(&pixel_buffer, self.sink.quality(), self.sink.want_jpeg(), self.sink.max_edge())
    {
      self.sink.push(frame);
    }
  }
}

struct SnapshotHandler {
  tx: mpsc::SyncSender<Result<Frame, String>>,
  taken: Arc<AtomicBool>,
  quality: u8,
  max_edge: u32,
}

impl SCStreamOutputTrait for SnapshotHandler {
  fn did_output_sample_buffer(&self, sample: CMSampleBuffer, output_type: SCStreamOutputType) {
    if !matches!(output_type, SCStreamOutputType::Screen) {
      return;
    }
    if self.taken.swap(true, Ordering::SeqCst) {
      return;
    }
    let Some(pixel_buffer) = sample.pixel_buffer() else {
      let _ = self.tx.send(Err("无像素缓冲".into()));
      return;
    };
    let _ = self.tx.send(encode_pixel_buffer(&pixel_buffer, self.quality, true, self.max_edge));
  }
}

fn encode_pixel_buffer(
  pb: &apple_cf::cv::CVPixelBuffer,
  quality: u8,
  want_jpeg: bool,
  max_edge: u32,
) -> Result<Frame, String> {
  let guard = pb.lock_read_only().map_err(|e| format!("lock pixel buffer: {e}"))?;
  let (w, h, stride) = (guard.width(), guard.height(), guard.bytes_per_row());
  if w == 0 || h == 0 || w > 8192 || h > 8192 {
    return Err("invalid size".into());
  }
  let src = unsafe { guard.as_slice() }.ok_or_else(|| "pixel slice".to_string())?;
  let (ow, oh) = fit(w as u32, h as u32, max_edge);
  let rgb = crate::rc::image::scale_to_rgb(
    src,
    w as u32,
    h as u32,
    stride,
    crate::rc::image::PixelOrder::Bgra,
    ow,
    oh,
  );
  let jpeg = if want_jpeg {
    encode_jpeg(&rgb, ow, oh, quality)?
  } else {
    Vec::new()
  };
  Ok(Frame { jpeg, width: ow, height: oh, rgb: Some(rgb) })
}

/// KeyboardEvent.code → macOS 虚拟键码（ANSI 布局）。
fn mac_keycode(code: &str) -> Option<u16> {
  const LETTERS: [u16; 26] = [0, 11, 8, 2, 14, 3, 5, 4, 34, 38, 40, 37, 46, 45, 31, 35, 12, 15, 1, 17, 32, 9, 13, 7, 16, 6];
  const DIGITS: [u16; 10] = [29, 18, 19, 20, 21, 23, 22, 26, 28, 25];
  const FKEYS: [u16; 12] = [122, 120, 99, 118, 96, 97, 98, 100, 101, 109, 103, 111];
  const NUMPAD: [u16; 10] = [82, 83, 84, 85, 86, 87, 88, 89, 91, 92];
  if let Some(c) = code.strip_prefix("Key") {
    let ch = c.chars().next()?;
    if c.len() == 1 && ch.is_ascii_uppercase() {
      return Some(LETTERS[(ch as u8 - b'A') as usize]);
    }
  }
  if let Some(d) = code.strip_prefix("Digit") {
    let n: usize = d.parse().ok()?;
    return DIGITS.get(n).copied();
  }
  if let Some(n) = code.strip_prefix("Numpad").and_then(|n| n.parse::<usize>().ok()) {
    return NUMPAD.get(n).copied();
  }
  if let Some(n) = code.strip_prefix('F').and_then(|n| n.parse::<usize>().ok()) {
    return FKEYS.get(n.checked_sub(1)?).copied();
  }
  Some(match code {
    "Enter" => 36,
    "NumpadEnter" => 76,
    "Tab" => 48,
    "Space" => 49,
    "Backspace" => 51,
    "Escape" => 53,
    "Delete" => 117,
    "Insert" => 114,
    "Home" => 115,
    "End" => 119,
    "PageUp" => 116,
    "PageDown" => 121,
    "ArrowLeft" => 123,
    "ArrowRight" => 124,
    "ArrowDown" => 125,
    "ArrowUp" => 126,
    "Minus" => 27,
    "Equal" => 24,
    "BracketLeft" => 33,
    "BracketRight" => 30,
    "Backslash" => 42,
    "Semicolon" => 41,
    "Quote" => 39,
    "Backquote" => 50,
    "Comma" => 43,
    "Period" => 47,
    "Slash" => 44,
    "CapsLock" => 57,
    "ShiftLeft" => 56,
    "ShiftRight" => 60,
    "ControlLeft" => 59,
    "ControlRight" => 62,
    "AltLeft" => 58,
    "AltRight" => 61,
    "MetaLeft" => 55,
    "MetaRight" => 54,
    "NumpadAdd" => 69,
    "NumpadSubtract" => 78,
    "NumpadMultiply" => 67,
    "NumpadDivide" => 75,
    "NumpadDecimal" => 65,
    _ => return None,
  })
}
