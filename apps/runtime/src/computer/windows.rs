//! Windows Computer Use：EnumWindows 列可见窗作 [eN]；截图/键鼠走 rc Backend。

use super::*;
use crate::rc::RcHost;
use serde_json::{json, Value};
use std::path::Path;
use std::sync::Mutex;
use ::windows::core::BOOL;
use ::windows::Win32::Foundation::{CloseHandle, HANDLE, HWND, LPARAM, RECT};
use ::windows::Win32::System::ProcessStatus::K32GetModuleBaseNameW;
use ::windows::Win32::System::Threading::{OpenProcess, PROCESS_QUERY_LIMITED_INFORMATION, PROCESS_VM_READ};
use ::windows::Win32::UI::WindowsAndMessaging::{
  EnumWindows, GetWindowRect, GetWindowTextW, GetWindowThreadProcessId, IsIconic, IsWindowVisible,
  SetForegroundWindow,
};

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
  let wins = list_windows()?;
  let filtered = filter_windows(&wins, app);
  let Some(el) = filtered.first() else {
    return Ok(());
  };
  let hwnd = el.id.parse::<isize>().unwrap_or(0);
  if hwnd == 0 {
    return Ok(());
  }
  unsafe {
    let _ = SetForegroundWindow(HWND(hwnd as *mut _));
  }
  Ok(())
}

fn list_windows() -> Result<Vec<WinElem>, String> {
  let acc = Mutex::new(Vec::<WinElem>::new());
  unsafe {
    EnumWindows(Some(enum_proc), LPARAM(&acc as *const _ as isize)).map_err(|e| e.to_string())?;
  }
  Ok(acc.into_inner().unwrap_or_default())
}

unsafe extern "system" fn enum_proc(hwnd: HWND, lparam: LPARAM) -> BOOL {
  let acc = &*(lparam.0 as *const Mutex<Vec<WinElem>>);
  if !IsWindowVisible(hwnd).as_bool() || IsIconic(hwnd).as_bool() {
    return BOOL(1);
  }
  let mut buf = [0u16; 512];
  let n = GetWindowTextW(hwnd, &mut buf);
  if n <= 0 {
    return BOOL(1);
  }
  let title = String::from_utf16_lossy(&buf[..n as usize]);
  if title.is_empty() {
    return BOOL(1);
  }
  let mut rect = RECT::default();
  if GetWindowRect(hwnd, &mut rect).is_err() {
    return BOOL(1);
  }
  let w = rect.right - rect.left;
  let h = rect.bottom - rect.top;
  if w < 40 || h < 40 {
    return BOOL(1);
  }
  let app = process_name(hwnd).unwrap_or_else(|| title.clone());
  if let Ok(mut g) = acc.lock() {
    if g.len() < 80 {
      g.push(WinElem {
        id: (hwnd.0 as isize).to_string(),
        app,
        title,
        x: rect.left,
        y: rect.top,
        w,
        h,
      });
    }
  }
  BOOL(1)
}

unsafe fn process_name(hwnd: HWND) -> Option<String> {
  let mut pid: u32 = 0;
  GetWindowThreadProcessId(hwnd, Some(&mut pid));
  if pid == 0 {
    return None;
  }
  let proc = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION | PROCESS_VM_READ, false, pid).ok()?;
  let mut name = [0u16; 260];
  let n = K32GetModuleBaseNameW(proc, None, &mut name);
  let _ = CloseHandle(HANDLE(proc.0));
  if n == 0 {
    return None;
  }
  let raw = String::from_utf16_lossy(&name[..n as usize]);
  let stem = Path::new(&raw)
    .file_stem()
    .map(|s| s.to_string_lossy().to_string())
    .unwrap_or(raw);
  if stem.is_empty() {
    None
  } else {
    Some(stem)
  }
}
