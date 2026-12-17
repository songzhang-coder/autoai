//! Windows 后端：优先 DXGI Desktop Duplication，失败回退 GDI；SendInput 注入键鼠、Win32 剪贴板。

use super::image::{encode_jpeg, fit, scale_to_rgb, PixelOrder};
use super::windows_dxgi::DxgiCapture;
use super::{Backend, Button, DisplayInfo, Frame, FrameSink, RcError, StreamCfg};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};
use windows::core::BOOL;
use windows::Win32::Foundation::{HANDLE, HGLOBAL};
use windows::Win32::Graphics::Gdi::{
  CreateCompatibleBitmap, CreateCompatibleDC, DeleteDC, DeleteObject, GetDC, GetDIBits, ReleaseDC, SelectObject,
  SetStretchBltMode, StretchBlt, BITMAPINFO, BITMAPINFOHEADER, BI_RGB, DIB_RGB_COLORS, HALFTONE, HGDIOBJ, SRCCOPY,
};
use windows::Win32::System::DataExchange::{CloseClipboard, EmptyClipboard, GetClipboardData, OpenClipboard, SetClipboardData};
use windows::Win32::System::Memory::{GlobalAlloc, GlobalLock, GlobalUnlock, GMEM_MOVEABLE};
use windows::Win32::UI::Input::KeyboardAndMouse::*;
use windows::Win32::UI::WindowsAndMessaging::{GetSystemMetrics, SM_CXSCREEN, SM_CYSCREEN};

const CF_UNICODETEXT: u32 = 13;

struct Live {
  stop: Arc<AtomicBool>,
  handle: JoinHandle<()>,
}

pub struct WindowsBackend {
  live: Mutex<Option<Live>>,
}

impl Default for WindowsBackend {
  fn default() -> Self {
    Self::new()
  }
}

impl WindowsBackend {
  pub fn new() -> Self {
    Self { live: Mutex::new(None) }
  }
}

fn screen_size() -> Result<(u32, u32), RcError> {
  let (w, h) = unsafe { (GetSystemMetrics(SM_CXSCREEN), GetSystemMetrics(SM_CYSCREEN)) };
  if w <= 0 || h <= 0 {
    return Err(RcError::capture("无法读取主屏分辨率（是否在交互桌面会话？）"));
  }
  Ok((w as u32, h as u32))
}

fn frame_from_bgra(bgra: &[u8], sw: u32, sh: u32, max_edge: u32, quality: u8, want_jpeg: bool) -> Result<Frame, RcError> {
  let (ow, oh) = fit(sw, sh, max_edge);
  let rgb = scale_to_rgb(bgra, sw, sh, sw as usize * 4, PixelOrder::Bgra, ow, oh);
  let jpeg = if want_jpeg {
    encode_jpeg(&rgb, ow, oh, quality).map_err(RcError::capture)?
  } else {
    Vec::new()
  };
  Ok(Frame { jpeg, width: ow, height: oh, rgb: Some(rgb) })
}

/// 采主屏并缩放到最长边 max_edge 内，返回 BGRA 像素与尺寸（GDI）。
fn capture_bgra(max_edge: u32) -> Result<(Vec<u8>, u32, u32), RcError> {
  let (sw, sh) = screen_size()?;
  let (ow, oh) = fit(sw, sh, max_edge);
  unsafe {
    let screen = GetDC(None);
    if screen.is_invalid() {
      return Err(RcError::capture("GetDC 失败"));
    }
    let mem = CreateCompatibleDC(Some(screen));
    let bmp = CreateCompatibleBitmap(screen, ow as i32, oh as i32);
    let old = SelectObject(mem, HGDIOBJ(bmp.0));
    SetStretchBltMode(mem, HALFTONE);
    let ok = StretchBlt(mem, 0, 0, ow as i32, oh as i32, Some(screen), 0, 0, sw as i32, sh as i32, SRCCOPY);
    let mut bmi = BITMAPINFO {
      bmiHeader: BITMAPINFOHEADER {
        biSize: std::mem::size_of::<BITMAPINFOHEADER>() as u32,
        biWidth: ow as i32,
        biHeight: -(oh as i32),
        biPlanes: 1,
        biBitCount: 32,
        biCompression: BI_RGB.0,
        ..Default::default()
      },
      ..Default::default()
    };
    let mut bgra = vec![0u8; (ow * oh * 4) as usize];
    let got = if ok == BOOL(0) {
      0
    } else {
      GetDIBits(mem, bmp, 0, oh, Some(bgra.as_mut_ptr() as *mut _), &mut bmi, DIB_RGB_COLORS)
    };
    SelectObject(mem, old);
    let _ = DeleteObject(HGDIOBJ(bmp.0));
    let _ = DeleteDC(mem);
    ReleaseDC(None, screen);
    if got == 0 {
      return Err(RcError::capture("采屏失败（StretchBlt/GetDIBits）"));
    }
    Ok((bgra, ow, oh))
  }
}

fn capture_frame(max_edge: u32, quality: u8, want_jpeg: bool) -> Result<Frame, RcError> {
  let (bgra, w, h) = capture_bgra(max_edge)?;
  frame_from_bgra(&bgra, w, h, max_edge, quality, want_jpeg)
}

fn send(inputs: &[INPUT]) -> Result<(), RcError> {
  let n = unsafe { SendInput(inputs, std::mem::size_of::<INPUT>() as i32) };
  if n as usize != inputs.len() {
    return Err(RcError::input("SendInput 被拒绝（目标窗口权限更高或桌面已锁定）"));
  }
  Ok(())
}

fn mouse(flags: MOUSE_EVENT_FLAGS, dx: i32, dy: i32, data: i32) -> INPUT {
  INPUT {
    r#type: INPUT_MOUSE,
    Anonymous: INPUT_0 { mi: MOUSEINPUT { dx, dy, mouseData: data as u32, dwFlags: flags, time: 0, dwExtraInfo: 0 } },
  }
}

fn keyboard(vk: VIRTUAL_KEY, scan: u16, flags: KEYBD_EVENT_FLAGS) -> INPUT {
  INPUT {
    r#type: INPUT_KEYBOARD,
    Anonymous: INPUT_0 { ki: KEYBDINPUT { wVk: vk, wScan: scan, dwFlags: flags, time: 0, dwExtraInfo: 0 } },
  }
}

impl Backend for WindowsBackend {
  fn os(&self) -> &'static str {
    "windows"
  }

  fn displays(&self) -> Vec<DisplayInfo> {
    screen_size()
      .map(|(w, h)| vec![DisplayInfo { id: 0, width: w, height: h, scale: 1.0, primary: true }])
      .unwrap_or_default()
  }

  fn start(&self, cfg: StreamCfg, sink: FrameSink) -> Result<(), RcError> {
    self.stop();
    capture_bgra(cfg.max_edge)?;
    let stop = Arc::new(AtomicBool::new(false));
    let flag = stop.clone();
    let handle = std::thread::spawn(move || {
      let mut dxgi = DxgiCapture::open().ok();
      while !flag.load(Ordering::Relaxed) && sink.alive() {
        let tick = Instant::now();
        let interval = Duration::from_millis(1000 / sink.fps() as u64);
        if sink.ready() {
          let want_jpeg = sink.want_jpeg();
          let frame = if let Some(ref mut d) = dxgi {
            match d.capture_bgra() {
              Ok(Some(bgra)) => {
                let (sw, sh) = d.size();
                frame_from_bgra(&bgra, sw, sh, sink.max_edge(), sink.quality(), want_jpeg).ok()
              }
              Ok(None) => None,
              Err(_) => {
                dxgi = None;
                capture_frame(sink.max_edge(), sink.quality(), want_jpeg).ok()
              }
            }
          } else {
            capture_frame(sink.max_edge(), sink.quality(), want_jpeg).ok()
          };
          if let Some(frame) = frame {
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
    capture_frame(max_edge, 80, true)
  }

  fn pointer_move(&self, _display: u32, nx: f64, ny: f64) -> Result<(), RcError> {
    let ax = (nx * 65535.0).round() as i32;
    let ay = (ny * 65535.0).round() as i32;
    send(&[mouse(MOUSEEVENTF_MOVE | MOUSEEVENTF_ABSOLUTE, ax, ay, 0)])
  }

  fn button(&self, button: Button, down: bool) -> Result<(), RcError> {
    let flags = match (button, down) {
      (Button::Left, true) => MOUSEEVENTF_LEFTDOWN,
      (Button::Left, false) => MOUSEEVENTF_LEFTUP,
      (Button::Right, true) => MOUSEEVENTF_RIGHTDOWN,
      (Button::Right, false) => MOUSEEVENTF_RIGHTUP,
      (Button::Middle, true) => MOUSEEVENTF_MIDDLEDOWN,
      (Button::Middle, false) => MOUSEEVENTF_MIDDLEUP,
    };
    send(&[mouse(flags, 0, 0, 0)])
  }

  fn wheel(&self, dx: i32, dy: i32) -> Result<(), RcError> {
    if dy != 0 {
      send(&[mouse(MOUSEEVENTF_WHEEL, 0, 0, -dy * 120)])?;
    }
    if dx != 0 {
      send(&[mouse(MOUSEEVENTF_HWHEEL, 0, 0, dx * 120)])?;
    }
    Ok(())
  }

  fn key(&self, code: &str, down: bool) -> Result<(), RcError> {
    let (vk, extended) = vk_for_code(code).ok_or_else(|| RcError::input(format!("未知按键: {code}")))?;
    let mut flags = KEYBD_EVENT_FLAGS(0);
    if extended {
      flags |= KEYEVENTF_EXTENDEDKEY;
    }
    if !down {
      flags |= KEYEVENTF_KEYUP;
    }
    send(&[keyboard(vk, 0, flags)])
  }

  fn text(&self, text: &str) -> Result<(), RcError> {
    let mut inputs = Vec::new();
    for unit in text.encode_utf16() {
      inputs.push(keyboard(VIRTUAL_KEY(0), unit, KEYEVENTF_UNICODE));
      inputs.push(keyboard(VIRTUAL_KEY(0), unit, KEYEVENTF_UNICODE | KEYEVENTF_KEYUP));
    }
    for chunk in inputs.chunks(64) {
      send(chunk)?;
    }
    Ok(())
  }

  fn clipboard_get(&self) -> Result<String, RcError> {
    unsafe {
      if OpenClipboard(None).is_err() {
        return Err(RcError::input("剪贴板被占用"));
      }
      let mut out = String::new();
      if let Ok(h) = GetClipboardData(CF_UNICODETEXT) {
        let mem = HGLOBAL(h.0);
        let ptr = GlobalLock(mem) as *const u16;
        if !ptr.is_null() {
          let mut len = 0usize;
          while *ptr.add(len) != 0 {
            len += 1;
          }
          out = String::from_utf16_lossy(std::slice::from_raw_parts(ptr, len));
          let _ = GlobalUnlock(mem);
        }
      }
      let _ = CloseClipboard();
      Ok(out)
    }
  }

  fn clipboard_set(&self, text: &str) -> Result<(), RcError> {
    let wide: Vec<u16> = text.encode_utf16().chain(std::iter::once(0)).collect();
    unsafe {
      OpenClipboard(None).map_err(|e| RcError::input(format!("打开剪贴板: {e}")))?;
      let result = (|| -> Result<(), RcError> {
        EmptyClipboard().map_err(|e| RcError::input(format!("清空剪贴板: {e}")))?;
        let mem = GlobalAlloc(GMEM_MOVEABLE, wide.len() * 2).map_err(|e| RcError::input(format!("GlobalAlloc: {e}")))?;
        let ptr = GlobalLock(mem) as *mut u16;
        if ptr.is_null() {
          return Err(RcError::input("GlobalLock 失败"));
        }
        std::ptr::copy_nonoverlapping(wide.as_ptr(), ptr, wide.len());
        let _ = GlobalUnlock(mem);
        SetClipboardData(CF_UNICODETEXT, Some(HANDLE(mem.0))).map_err(|e| RcError::input(format!("写剪贴板: {e}")))?;
        Ok(())
      })();
      let _ = CloseClipboard();
      result
    }
  }
}

/// KeyboardEvent.code → (虚拟键, 是否扩展键)。
fn vk_for_code(code: &str) -> Option<(VIRTUAL_KEY, bool)> {
  if let Some(c) = code.strip_prefix("Key") {
    let ch = c.chars().next()?;
    if c.len() == 1 && ch.is_ascii_uppercase() {
      return Some((VIRTUAL_KEY(ch as u16), false));
    }
  }
  if let Some(d) = code.strip_prefix("Digit") {
    let ch = d.chars().next()?;
    if d.len() == 1 && ch.is_ascii_digit() {
      return Some((VIRTUAL_KEY(ch as u16), false));
    }
  }
  if let Some(n) = code.strip_prefix('F') {
    if let Ok(n) = n.parse::<u16>() {
      if (1..=24).contains(&n) {
        return Some((VIRTUAL_KEY(VK_F1.0 + n - 1), false));
      }
    }
  }
  if let Some(n) = code.strip_prefix("Numpad") {
    if let Ok(d) = n.parse::<u16>() {
      if d <= 9 {
        return Some((VIRTUAL_KEY(VK_NUMPAD0.0 + d), false));
      }
    }
  }
  Some(match code {
    "Enter" => (VK_RETURN, false),
    "NumpadEnter" => (VK_RETURN, true),
    "Escape" => (VK_ESCAPE, false),
    "Backspace" => (VK_BACK, false),
    "Tab" => (VK_TAB, false),
    "Space" => (VK_SPACE, false),
    "Minus" => (VK_OEM_MINUS, false),
    "Equal" => (VK_OEM_PLUS, false),
    "BracketLeft" => (VK_OEM_4, false),
    "BracketRight" => (VK_OEM_6, false),
    "Backslash" => (VK_OEM_5, false),
    "Semicolon" => (VK_OEM_1, false),
    "Quote" => (VK_OEM_7, false),
    "Backquote" => (VK_OEM_3, false),
    "Comma" => (VK_OEM_COMMA, false),
    "Period" => (VK_OEM_PERIOD, false),
    "Slash" => (VK_OEM_2, false),
    "CapsLock" => (VK_CAPITAL, false),
    "ShiftLeft" => (VK_LSHIFT, false),
    "ShiftRight" => (VK_RSHIFT, false),
    "ControlLeft" => (VK_LCONTROL, false),
    "ControlRight" => (VK_RCONTROL, true),
    "AltLeft" => (VK_LMENU, false),
    "AltRight" => (VK_RMENU, true),
    "MetaLeft" => (VK_LWIN, true),
    "MetaRight" => (VK_RWIN, true),
    "ContextMenu" => (VK_APPS, true),
    "Insert" => (VK_INSERT, true),
    "Delete" => (VK_DELETE, true),
    "Home" => (VK_HOME, true),
    "End" => (VK_END, true),
    "PageUp" => (VK_PRIOR, true),
    "PageDown" => (VK_NEXT, true),
    "ArrowLeft" => (VK_LEFT, true),
    "ArrowUp" => (VK_UP, true),
    "ArrowRight" => (VK_RIGHT, true),
    "ArrowDown" => (VK_DOWN, true),
    "PrintScreen" => (VK_SNAPSHOT, true),
    "ScrollLock" => (VK_SCROLL, false),
    "Pause" => (VK_PAUSE, false),
    "NumLock" => (VK_NUMLOCK, true),
    "NumpadAdd" => (VK_ADD, false),
    "NumpadSubtract" => (VK_SUBTRACT, false),
    "NumpadMultiply" => (VK_MULTIPLY, false),
    "NumpadDivide" => (VK_DIVIDE, true),
    "NumpadDecimal" => (VK_DECIMAL, false),
    _ => return None,
  })
}
