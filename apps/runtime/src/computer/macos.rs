//! macOS Computer Use：CGWindowList 列可见窗作 [eN]；截图/键鼠走 rc（需辅助功能 + 屏幕录制）。

use super::*;
use crate::rc::RcHost;
use serde_json::{json, Value};
use std::ffi::{c_void, CString};
use std::os::raw::{c_char, c_int, c_long, c_ulong};
use std::time::Duration;

#[repr(C)]
struct CFRange {
  location: c_long,
  length: c_long,
}

#[link(name = "CoreGraphics", kind = "framework")]
extern "C" {
  fn CGWindowListCopyWindowInfo(option: u32, relative_to_window: u32) -> *const c_void;
}

#[link(name = "CoreFoundation", kind = "framework")]
extern "C" {
  fn CFRelease(cf: *const c_void);
  fn CFArrayGetCount(arr: *const c_void) -> c_long;
  fn CFArrayGetValueAtIndex(arr: *const c_void, idx: c_long) -> *const c_void;
  fn CFDictionaryGetValue(dict: *const c_void, key: *const c_void) -> *const c_void;
  fn CFStringCreateWithCString(
    alloc: *const c_void,
    c_str: *const c_char,
    encoding: u32,
  ) -> *mut c_void;
  fn CFStringGetLength(s: *const c_void) -> c_long;
  fn CFStringGetBytes(
    s: *const c_void,
    range: CFRange,
    encoding: u32,
    loss: u8,
    is_ext: u8,
    bytes: *mut u8,
    max: c_long,
    used: *mut c_long,
  ) -> c_long;
  fn CFNumberGetValue(num: *const c_void, the_type: c_int, value_ptr: *mut c_void) -> u8;
  fn CFGetTypeID(cf: *const c_void) -> c_ulong;
  fn CFStringGetTypeID() -> c_ulong;
  fn CFNumberGetTypeID() -> c_ulong;
  fn CFDictionaryGetTypeID() -> c_ulong;
}

const K_CG_WINDOW_LIST_OPTION_ON_SCREEN_ONLY: u32 = 1 << 0;
const K_CG_WINDOW_LIST_EXCLUDE_DESKTOP_ELEMENTS: u32 = 1 << 4;
const CF_STRING_ENCODING_UTF8: u32 = 0x0800_0100;
const K_CF_NUMBER_INT_TYPE: c_int = 9;
const K_CF_NUMBER_DOUBLE_TYPE: c_int = 13;

pub(crate) fn run(rc: &RcHost, action: &str, args: &Value) -> Result<Value, String> {
  match action {
    "listApps" => Ok(json!({"ok": true, "result": {"apps": apps_from_windows(&list_windows()?)}})),
    "getState" => {
      let app = resolve_app(args_str(args, "app"));
      let _ = focus_app(&app);
      window_get_state(rc, &app, &list_windows()?)
    }
    "act" => {
      let app = resolve_app(args_str(args, "app"));
      window_act(rc, &app, args, list_windows, focus_app)
    }
    "dispose" => Ok(json!({"ok": true, "result": {"disposed": true}})),
    _ => Err(format!("unknown computer action: {action}")),
  }
}

fn resolve_app(app: String) -> String {
  let app = app.trim().to_string();
  if app.is_empty() || app.eq_ignore_ascii_case("desktop") {
    "desktop".into()
  } else {
    app
  }
}

fn focus_app(app: &str) -> Result<(), String> {
  let app = app.trim();
  if app.is_empty() || app.eq_ignore_ascii_case("desktop") {
    return Ok(());
  }
  let safe = app.replace('"', "").replace('\\', "");
  let script = format!(r#"tell application "{safe}" to activate"#);
  let _ = run_argv(
    &["osascript".into(), "-e".into(), script],
    Duration::from_secs(8),
  );
  Ok(())
}

fn list_windows() -> Result<Vec<WinElem>, String> {
  unsafe {
    let opts = K_CG_WINDOW_LIST_OPTION_ON_SCREEN_ONLY | K_CG_WINDOW_LIST_EXCLUDE_DESKTOP_ELEMENTS;
    let arr = CGWindowListCopyWindowInfo(opts, 0);
    if arr.is_null() {
      return Err("CGWindowListCopyWindowInfo failed（请确认已授权屏幕录制）".into());
    }
    let n = CFArrayGetCount(arr);
    let mut out = Vec::new();
    for i in 0..n {
      let dict = CFArrayGetValueAtIndex(arr, i);
      if dict.is_null() {
        continue;
      }
      let layer = dict_i64(dict, "kCGWindowLayer").unwrap_or(0);
      if layer != 0 {
        continue;
      }
      let alpha = dict_f64(dict, "kCGWindowAlpha").unwrap_or(1.0);
      if alpha < 0.05 {
        continue;
      }
      let owner = dict_string(dict, "kCGWindowOwnerName").unwrap_or_default();
      if owner.is_empty() {
        continue;
      }
      // 跳过本进程与系统栏噪声
      if owner == "Window Server" || owner == "Dock" || owner == "Control Center" {
        continue;
      }
      let title = dict_string(dict, "kCGWindowName").unwrap_or_default();
      let id = dict_i64(dict, "kCGWindowNumber")
        .map(|v| v.to_string())
        .unwrap_or_else(|| format!("{owner}-{i}"));
      let (x, y, w, h) = match dict_bounds(dict) {
        Some(b) => b,
        None => continue,
      };
      if w < 40 || h < 40 {
        continue;
      }
      out.push(WinElem {
        id,
        app: owner,
        title,
        x,
        y,
        w,
        h,
      });
      if out.len() >= 80 {
        break;
      }
    }
    CFRelease(arr);
    Ok(out)
  }
}

unsafe fn cfstr(key: &str) -> *const c_void {
  let c = match CString::new(key) {
    Ok(c) => c,
    Err(_) => return std::ptr::null(),
  };
  CFStringCreateWithCString(std::ptr::null(), c.as_ptr(), CF_STRING_ENCODING_UTF8)
}

unsafe fn dict_get(dict: *const c_void, key: &str) -> *const c_void {
  let k = cfstr(key);
  if k.is_null() {
    return std::ptr::null();
  }
  let v = CFDictionaryGetValue(dict, k);
  CFRelease(k);
  v
}

unsafe fn dict_string(dict: *const c_void, key: &str) -> Option<String> {
  let v = dict_get(dict, key);
  if v.is_null() || CFGetTypeID(v) != CFStringGetTypeID() {
    return None;
  }
  let len = CFStringGetLength(v);
  if len <= 0 {
    return Some(String::new());
  }
  let mut used: c_long = 0;
  let mut buf = vec![0u8; (len as usize) * 4 + 1];
  let range = CFRange {
    location: 0,
    length: len,
  };
  let n = CFStringGetBytes(
    v,
    range,
    CF_STRING_ENCODING_UTF8,
    b'?',
    0,
    buf.as_mut_ptr(),
    buf.len() as c_long - 1,
    &mut used,
  );
  if n <= 0 || used <= 0 {
    return Some(String::new());
  }
  buf.truncate(used as usize);
  String::from_utf8(buf).ok()
}

unsafe fn dict_i64(dict: *const c_void, key: &str) -> Option<i64> {
  let v = dict_get(dict, key);
  if v.is_null() || CFGetTypeID(v) != CFNumberGetTypeID() {
    return None;
  }
  let mut n: i64 = 0;
  if CFNumberGetValue(v, K_CF_NUMBER_INT_TYPE, &mut n as *mut _ as *mut c_void) == 0 {
    let mut d: f64 = 0.0;
    if CFNumberGetValue(v, K_CF_NUMBER_DOUBLE_TYPE, &mut d as *mut _ as *mut c_void) == 0 {
      return None;
    }
    return Some(d as i64);
  }
  Some(n)
}

unsafe fn dict_f64(dict: *const c_void, key: &str) -> Option<f64> {
  let v = dict_get(dict, key);
  if v.is_null() || CFGetTypeID(v) != CFNumberGetTypeID() {
    return None;
  }
  let mut d: f64 = 0.0;
  if CFNumberGetValue(v, K_CF_NUMBER_DOUBLE_TYPE, &mut d as *mut _ as *mut c_void) == 0 {
    let mut n: i64 = 0;
    if CFNumberGetValue(v, K_CF_NUMBER_INT_TYPE, &mut n as *mut _ as *mut c_void) == 0 {
      return None;
    }
    return Some(n as f64);
  }
  Some(d)
}

unsafe fn dict_bounds(dict: *const c_void) -> Option<(i32, i32, i32, i32)> {
  let bounds = dict_get(dict, "kCGWindowBounds");
  if bounds.is_null() || CFGetTypeID(bounds) != CFDictionaryGetTypeID() {
    return None;
  }
  let x = dict_f64(bounds, "X")? as i32;
  let y = dict_f64(bounds, "Y")? as i32;
  let w = dict_f64(bounds, "Width")? as i32;
  let h = dict_f64(bounds, "Height")? as i32;
  Some((x, y, w, h))
}
