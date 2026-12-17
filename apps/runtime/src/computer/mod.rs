//! Computer Use：承接 `runtime.computer.action`（listApps / getState / act / dispose）。
//! 控件树在各平台解析；截图与键鼠一律走 rc Backend，与人远控同一套原语。
//! Linux（x11）用 AT-SPI；macOS / Windows 用可见窗口树；Android 用 uiautomator。截图/键鼠与人远控同一套 rc 原语。

use crate::rc::RcHost;
use crate::Outbound;
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use serde_json::{json, Value};
use std::sync::Arc;
use std::thread;
use std::time::Duration;

#[cfg(target_os = "android")]
mod android;
#[cfg(all(feature = "x11", target_os = "linux"))]
mod linux;
#[cfg(target_os = "macos")]
mod macos;
#[cfg(windows)]
mod windows;

/// 处理 `runtime.computer.action`；在独立线程执行，结果回推 `runtime.computer.result`。
pub fn handle(out: Arc<dyn Outbound>, rc: &RcHost, obj: &Value) {
  let request_id = crate::str_field(obj, "requestId");
  let action = crate::str_field(obj, "action");
  let args = obj.get("args").cloned().unwrap_or(json!({}));
  let rc = rc.clone();
  thread::spawn(move || {
    let msg = match run(&rc, &action, &args) {
      Ok(body) => {
        let mut out_msg = body;
        out_msg["type"] = json!("runtime.computer.result");
        out_msg["requestId"] = json!(request_id);
        out_msg
      }
      Err(message) => json!({
        "type": "runtime.computer.result",
        "requestId": request_id,
        "ok": false,
        "error": message,
        "message": message,
      }),
    };
    out.send(msg);
  });
}

fn run(rc: &RcHost, action: &str, args: &Value) -> Result<Value, String> {
  #[cfg(target_os = "android")]
  {
    return android::run(rc, action, args);
  }
  #[cfg(all(feature = "x11", target_os = "linux"))]
  {
    return linux::run(rc, action, args);
  }
  #[cfg(target_os = "macos")]
  {
    return macos::run(rc, action, args);
  }
  #[cfg(windows)]
  {
    return windows::run(rc, action, args);
  }
  #[allow(unreachable_code)]
  {
    let _ = (rc, action, args);
    Err("该平台未实现 Computer".into())
  }
}

// —— 三端共用：截图 / 注入 / 键码 ——

pub(crate) fn snapshot_image(rc: &RcHost) -> Result<Value, String> {
  let frame = rc.snapshot_frame(0, crate::rc::image::SHOT_MAX_EDGE).map_err(|e| e.message)?;
  rc.remember_shot_space(frame.width, frame.height);
  Ok(json!({
    "mime": "image/jpeg",
    "base64": B64.encode(&frame.jpeg),
    "width": frame.width,
    "height": frame.height,
  }))
}

pub(crate) fn inject(rc: &RcHost, events: Vec<Value>) -> Result<(), String> {
  rc.inject_pixel_events(0, events).map_err(|e| e.message)
}

pub(crate) fn inject_shot(rc: &RcHost, events: Vec<Value>) -> Result<(), String> {
  rc.inject_shot_events(0, events).map_err(|e| e.message)
}

pub(crate) fn click_events(x: f64, y: f64) -> Vec<Value> {
  vec![
    json!({"type": "pointer", "x": x, "y": y, "buttons": 0}),
    json!({"type": "pointer", "x": x, "y": y, "buttons": 1}),
    json!({"type": "pointer", "x": x, "y": y, "buttons": 0}),
  ]
}

pub(crate) fn scroll_events(x: f64, y: f64, notches: i32) -> Vec<Value> {
  vec![
    json!({"type": "pointer", "x": x, "y": y, "buttons": 0}),
    json!({"type": "pointer", "x": x, "y": y, "buttons": 0, "wheelY": notches}),
  ]
}

pub(crate) fn drag_to_events(x: f64, y: f64) -> Vec<Value> {
  vec![
    json!({"type": "pointer", "buttons": 1}),
    json!({"type": "pointer", "x": x, "y": y, "buttons": 1}),
    json!({"type": "pointer", "x": x, "y": y, "buttons": 0}),
  ]
}

pub(crate) fn map_desktop_key(key: &str) -> String {
  let k = key.trim();
  if k.is_empty() {
    return String::new();
  }
  let lower = k.to_lowercase();
  #[cfg(target_os = "macos")]
  {
    return lower
      .replace("command+", "cmd+")
      .replace("meta+", "cmd+")
      .replace("option+", "alt+")
      .replace("control+", "ctrl+");
  }
  #[cfg(not(target_os = "macos"))]
  {
    lower
      .replace("cmd+", "ctrl+")
      .replace("command+", "ctrl+")
      .replace("meta+", "ctrl+")
      .replace("option+", "alt+")
  }
}

pub(crate) fn key_combo_events(combo: &str) -> Result<Vec<Value>, String> {
  let mut codes = Vec::new();
  for part in combo.split('+') {
    let p = part.trim();
    if p.is_empty() {
      continue;
    }
    codes.push(key_code(p)?);
  }
  if codes.is_empty() {
    return Err("key is required".into());
  }
  let mut out = Vec::with_capacity(codes.len() * 2);
  for c in &codes {
    out.push(json!({"type": "key", "code": c, "down": true}));
  }
  for c in codes.iter().rev() {
    out.push(json!({"type": "key", "code": c, "down": false}));
  }
  Ok(out)
}

pub(crate) fn key_code(name: &str) -> Result<String, String> {
  let lower = name.to_lowercase();
  let mapped = match lower.as_str() {
    "ctrl" | "control" => "ControlLeft",
    "shift" => "ShiftLeft",
    "alt" | "option" => "AltLeft",
    "meta" | "cmd" | "command" | "super" | "win" => "MetaLeft",
    "return" | "enter" => "Enter",
    "tab" => "Tab",
    "space" => "Space",
    "escape" | "esc" => "Escape",
    "back" | "browserback" | "goback" => "BrowserBack",
    "backspace" => "Backspace",
    "delete" | "del" => "Delete",
    "insert" => "Insert",
    "home" => "Home",
    "end" => "End",
    "pageup" | "prior" => "PageUp",
    "pagedown" | "next" => "PageDown",
    "left" => "ArrowLeft",
    "right" => "ArrowRight",
    "up" => "ArrowUp",
    "down" => "ArrowDown",
    "minus" | "-" => "Minus",
    "equal" | "=" => "Equal",
    "comma" | "," => "Comma",
    "period" | "." => "Period",
    "slash" | "/" => "Slash",
    ";" => "Semicolon",
    "'" => "Quote",
    "[" => "BracketLeft",
    "]" => "BracketRight",
    "\\" => "Backslash",
    "`" => "Backquote",
    _ => "",
  };
  if !mapped.is_empty() {
    return Ok(mapped.into());
  }
  let bytes = lower.as_bytes();
  if bytes.len() == 1 {
    let ch = bytes[0];
    if (b'a'..=b'z').contains(&ch) {
      return Ok(format!("Key{}", ch.to_ascii_uppercase() as char));
    }
    if (b'0'..=b'9').contains(&ch) {
      return Ok(format!("Digit{}", ch as char));
    }
  }
  if lower.starts_with('f') {
    let n = &lower[1..];
    if matches!(
      n,
      "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9" | "10" | "11" | "12"
    ) {
      return Ok(format!("F{n}"));
    }
  }
  Err(format!("未知按键: {name}"))
}

#[cfg_attr(not(all(feature = "x11", target_os = "linux")), allow(dead_code))]
pub(crate) fn run_bash(script: &str, timeout: Duration) -> Result<String, String> {
  run_argv(&["bash".into(), "-lc".into(), script.into()], timeout)
}

pub(crate) fn run_argv(argv: &[String], timeout: Duration) -> Result<String, String> {
  use std::process::Command;
  if argv.is_empty() {
    return Err("argv is required".into());
  }
  let mut child = Command::new(&argv[0])
    .args(&argv[1..])
    .stdout(std::process::Stdio::piped())
    .stderr(std::process::Stdio::piped())
    .spawn()
    .map_err(|e| e.to_string())?;
  let start = std::time::Instant::now();
  loop {
    match child.try_wait() {
      Ok(Some(_)) => break,
      Ok(None) if start.elapsed() > timeout => {
        let _ = child.kill();
        let _ = child.wait();
        return Err("command timed out".into());
      }
      Ok(None) => thread::sleep(Duration::from_millis(20)),
      Err(e) => return Err(e.to_string()),
    }
  }
  let out = child.wait_with_output().map_err(|e| e.to_string())?;
  let stdout = String::from_utf8_lossy(&out.stdout).to_string();
  if !out.status.success() && stdout.trim().is_empty() {
    let stderr = String::from_utf8_lossy(&out.stderr).trim().to_string();
    if stderr.is_empty() {
      return Err(format!("exit {}", out.status.code().unwrap_or(-1)));
    }
    return Err(stderr);
  }
  Ok(stdout)
}

#[cfg_attr(not(all(feature = "x11", target_os = "linux")), allow(dead_code))]
pub(crate) fn shell_quote(s: &str) -> String {
  format!("'{}'", s.replace('\'', r#"'\''"#))
}

pub(crate) fn args_str(args: &Value, key: &str) -> String {
  args
    .get(key)
    .and_then(|v| v.as_str())
    .unwrap_or("")
    .trim()
    .to_string()
}

pub(crate) fn step_str(step: &Value, key: &str) -> String {
  match step.get(key) {
    Some(Value::String(s)) => s.trim().to_string(),
    Some(Value::Number(n)) => n.to_string(),
    _ => String::new(),
  }
}

pub(crate) fn step_f64(step: &Value, key: &str) -> f64 {
  match step.get(key) {
    Some(Value::Number(n)) => n.as_f64().unwrap_or(0.0),
    Some(Value::String(s)) => s.trim().parse().unwrap_or(0.0),
    _ => 0.0,
  }
}

pub(crate) fn steps_from(args: &Value) -> Vec<Value> {
  match args.get("steps") {
    Some(Value::Array(arr)) => arr.iter().filter(|v| v.is_object()).cloned().collect(),
    _ => Vec::new(),
  }
}

pub(crate) fn step_needs_element(steps: &[Value], i: usize) -> bool {
  let Some(step) = steps.get(i) else {
    return false;
  };
  let action = step_str(step, "action").to_lowercase();
  matches!(action.as_str(), "click" | "type" | "setvalue" | "selecttext")
    && !step_str(step, "elementIndex").is_empty()
}

/// 可见窗口条目：Mac / Win 用窗口树充当 [eN]，click 打中心点。
#[derive(Clone, Debug)]
pub(crate) struct WinElem {
  pub id: String,
  pub app: String,
  pub title: String,
  pub x: i32,
  pub y: i32,
  pub w: i32,
  pub h: i32,
}

impl WinElem {
  pub fn center(&self) -> (f64, f64) {
    (self.x as f64 + self.w as f64 / 2.0, self.y as f64 + self.h as f64 / 2.0)
  }
}

pub(crate) fn desktop_app_entry() -> Value {
  json!({
    "bundleId": "desktop",
    "name": "desktop",
    "window": "Desktop (full screen)",
  })
}

pub(crate) fn apps_from_windows(wins: &[WinElem]) -> Vec<Value> {
  let mut out = vec![desktop_app_entry()];
  let mut seen = std::collections::HashSet::new();
  seen.insert("desktop".to_string());
  for w in wins {
    let key = w.app.to_lowercase();
    if key.is_empty() || !seen.insert(key) {
      continue;
    }
    out.push(json!({
      "bundleId": w.app,
      "name": w.app,
      "window": w.title,
    }));
    if out.len() >= 40 {
      break;
    }
  }
  out
}

pub(crate) fn filter_windows<'a>(wins: &'a [WinElem], app: &str) -> Vec<&'a WinElem> {
  let app = app.trim();
  if app.is_empty() || app.eq_ignore_ascii_case("desktop") {
    return wins.iter().collect();
  }
  wins
    .iter()
    .filter(|w| {
      w.app.eq_ignore_ascii_case(app)
        || w.title.to_lowercase().contains(&app.to_lowercase())
        || w.id == app
    })
    .collect()
}

pub(crate) fn dump_window_tree(wins: &[&WinElem]) -> String {
  let mut lines = vec!["mode=ax".to_string()];
  for (i, w) in wins.iter().enumerate() {
    let title = if w.title.is_empty() { &w.app } else { &w.title };
    lines.push(format!(
      "[e{}] window title={} app={} x={} y={} w={} h={}",
      i + 1,
      title.replace('\n', " "),
      w.app.replace('\n', " "),
      w.x,
      w.y,
      w.w,
      w.h
    ));
    if i + 1 >= 80 {
      lines.push(format!("(truncated at {} windows)", i + 1));
      break;
    }
  }
  if wins.is_empty() {
    lines.push("(no visible windows)".into());
  }
  lines.join("\n")
}

#[cfg_attr(not(any(test, target_os = "android")), allow(dead_code))]
pub(crate) fn parse_uiautomator_xml(xml: &str) -> Vec<WinElem> {
  let mut out = Vec::new();
  let mut seen = std::collections::HashSet::new();
  let mut i = 0;
  while let Some(rel) = xml[i..].find("<node") {
    let start = i + rel;
    let rest = &xml[start..];
    let end = rest.find('>').unwrap_or(rest.len());
    let tag = &rest[..end];
    i = start + end + 1;
    let clickable = xml_attr(tag, "clickable") == "true";
    let text = xml_unescape(&xml_attr(tag, "text"));
    let desc = xml_unescape(&xml_attr(tag, "content-desc"));
    if !clickable && text.is_empty() && desc.is_empty() {
      continue;
    }
    let Some((x1, y1, x2, y2)) = parse_uiautomator_bounds(&xml_attr(tag, "bounds")) else { continue };
    let w = x2 - x1;
    let h = y2 - y1;
    if w < 8 || h < 8 {
      continue;
    }
    if !seen.insert((x1, y1, x2, y2)) {
      continue;
    }
    let pkg = xml_attr(tag, "package");
    let class = xml_attr(tag, "class");
    let short = class.rsplit('.').next().unwrap_or("view");
    let title = if !text.is_empty() {
      text
    } else if !desc.is_empty() {
      desc
    } else {
      short.to_string()
    };
    let app = if pkg.is_empty() { "android".into() } else { pkg };
    out.push(WinElem {
      id: format!("{app}-{}", out.len()),
      app,
      title,
      x: x1,
      y: y1,
      w,
      h,
    });
    if out.len() >= 80 {
      break;
    }
  }
  out
}

fn xml_attr(tag: &str, name: &str) -> String {
  let key = format!("{name}=\"");
  let Some(pos) = tag.find(&key) else { return String::new() };
  let rest = &tag[pos + key.len()..];
  let end = rest.find('"').unwrap_or(0);
  rest[..end].to_string()
}

fn parse_uiautomator_bounds(s: &str) -> Option<(i32, i32, i32, i32)> {
  let s = s.trim().strip_prefix('[')?;
  let (a, rest) = s.split_once("][")?;
  let b = rest.strip_suffix(']')?;
  let (x1, y1) = a.split_once(',')?;
  let (x2, y2) = b.split_once(',')?;
  Some((x1.parse().ok()?, y1.parse().ok()?, x2.parse().ok()?, y2.parse().ok()?))
}

fn xml_unescape(s: &str) -> String {
  s.replace("&amp;", "&")
    .replace("&lt;", "<")
    .replace("&gt;", ">")
    .replace("&quot;", "\"")
    .replace("&#39;", "'")
}

pub(crate) fn parse_element_index(idx: &str) -> Result<usize, String> {
  let s = idx.trim().trim_start_matches('e').trim_start_matches('E');
  let n: usize = s
    .parse()
    .map_err(|_| format!("invalid elementIndex {idx:?}"))?;
  if n == 0 {
    return Err("elementIndex starts at e1".into());
  }
  Ok(n - 1)
}

pub(crate) fn window_get_state(rc: &RcHost, app: &str, wins: &[WinElem]) -> Result<Value, String> {
  let filtered = filter_windows(wins, app);
  let text = dump_window_tree(&filtered);
  let shot = snapshot_image(rc)?;
  let (sw, sh) = shot_size(&shot);
  Ok(json!({
    "ok": true,
    "result": {
      "ok": true,
      "mode": "ax",
      "app": if app.is_empty() { "desktop" } else { app },
      "text": text,
      "screenshotWidth": sw,
      "screenshotHeight": sh,
      "message": format!("screenshot {sw}x{sh}; click x,y in this pixel space, or elementIndex"),
    },
    "images": [shot],
  }))
}

pub(crate) fn window_act(
  rc: &RcHost,
  app: &str,
  args: &Value,
  list_fn: impl Fn() -> Result<Vec<WinElem>, String>,
  focus_fn: impl Fn(&str) -> Result<(), String>,
) -> Result<Value, String> {
  let _ = focus_fn(app);
  let mut steps = steps_from(args);
  if steps.is_empty() {
    return Err("steps is required".into());
  }
  if steps.len() > 20 {
    steps.truncate(20);
  }
  let mut images = Vec::new();
  let mut checklist = Vec::new();
  let mut last_tree = String::new();
  for (i, step) in steps.iter().enumerate() {
    let action = step_str(step, "action").to_lowercase();
    let err_msg = match run_window_step(rc, app, step, &list_fn) {
      Ok(()) => String::new(),
      Err(e) => e,
    };
    let need_refresh = i + 1 >= steps.len() || step_needs_element(&steps, i + 1);
    let mut entry = json!({"i": i, "action": action, "done": err_msg.is_empty()});
    if !err_msg.is_empty() {
      entry["error"] = json!(err_msg);
    }
    if err_msg.is_empty() {
      if need_refresh {
        if let Ok(wins) = list_fn() {
          last_tree = dump_window_tree(&filter_windows(&wins, app));
        }
      }
      if let Ok(img) = snapshot_image(rc) {
        images.push(img);
        entry["hasImage"] = json!(true);
      }
    }
    checklist.push(entry);
    if !err_msg.is_empty() {
      break;
    }
  }
  let acted = checklist
    .iter()
    .all(|c| c.get("done").and_then(|v| v.as_bool()).unwrap_or(false));
  let mut result = json!({
    "acted": acted,
    "mode": "ax",
    "app": if app.is_empty() { "desktop" } else { app },
    "checklist": checklist,
    "message": "action only; judge outcome from tree/screenshot via GetState",
  });
  if !last_tree.is_empty() {
    result["text"] = json!(last_tree);
  }
  Ok(json!({
    "ok": acted,
    "result": result,
    "images": images,
  }))
}

fn run_window_step(
  rc: &RcHost,
  app: &str,
  step: &Value,
  list_fn: &impl Fn() -> Result<Vec<WinElem>, String>,
) -> Result<(), String> {
  let action = step_str(step, "action").to_lowercase();
  let x = step_f64(step, "x");
  let y = step_f64(step, "y");
  let text = step_str(step, "text");
  let key = step_str(step, "key");
  let direction = step_str(step, "direction").to_lowercase();
  let mut pages = step_f64(step, "pages") as i32;
  if pages <= 0 {
    pages = 1;
  }
  match action.as_str() {
    "click" | "type" | "setvalue" | "selecttext" => {
      let (cx, cy) = click_point(step, app, list_fn)?;
      if step_xy(step).is_some() {
        inject_shot(rc, click_events(cx, cy))?;
      } else {
        inject(rc, click_events(cx, cy))?;
      }
      if matches!(action.as_str(), "type" | "setvalue") && !text.is_empty() {
        if action == "setvalue" {
          let select_all = {
            #[cfg(target_os = "macos")]
            {
              "cmd+a"
            }
            #[cfg(not(target_os = "macos"))]
            {
              "ctrl+a"
            }
          };
          let _ = inject(rc, key_combo_events(select_all)?);
        }
        inject(rc, vec![json!({"type": "text", "text": text})])?;
      }
      Ok(())
    }
    "presskey" => {
      let events = key_combo_events(&map_desktop_key(&key))?;
      inject(rc, events)
    }
    "scroll" => {
      let mut notches = pages * 5;
      if direction == "up" {
        notches = -notches;
      }
      if step_xy(step).is_some() {
        inject_shot(rc, scroll_events(x, y, notches))
      } else {
        inject(rc, vec![json!({"type": "pointer", "wheelY": notches})])
      }
    }
    "drag" => inject_shot(rc, drag_to_events(x, y)),
    _ => Err(format!("unsupported action {action:?}")),
  }
}

fn click_point(
  step: &Value,
  app: &str,
  list_fn: &impl Fn() -> Result<Vec<WinElem>, String>,
) -> Result<(f64, f64), String> {
  if let Some(pt) = step_xy(step) {
    return Ok(pt);
  }
  let idx = step_str(step, "elementIndex");
  let action = step_str(step, "action").to_lowercase();
  if idx.is_empty() {
    return Err(format!("{action} 需要 x,y 或 elementIndex"));
  }
  let wins = list_fn()?;
  let filtered = filter_windows(&wins, app);
  let i = parse_element_index(&idx)?;
  let Some(el) = filtered.get(i) else {
    return Err(format!("elementIndex {idx} out of range ({} windows)", filtered.len()));
  };
  Ok(el.center())
}

pub(crate) fn step_xy(step: &Value) -> Option<(f64, f64)> {
  if step.get("x").is_none() || step.get("y").is_none() {
    return None;
  }
  Some((step_f64(step, "x"), step_f64(step, "y")))
}

fn shot_size(shot: &Value) -> (u32, u32) {
  let w = shot.get("width").and_then(|v| v.as_u64()).unwrap_or(0) as u32;
  let h = shot.get("height").and_then(|v| v.as_u64()).unwrap_or(0) as u32;
  (w, h)
}

#[cfg(test)]
mod tests {
  use super::*;

  #[test]
  fn key_code_maps_modifiers_and_letters() {
    assert_eq!(key_code("ctrl").unwrap(), "ControlLeft");
    assert_eq!(key_code("a").unwrap(), "KeyA");
    assert_eq!(key_code("1").unwrap(), "Digit1");
    assert_eq!(key_code("f12").unwrap(), "F12");
    assert_eq!(key_code("Back").unwrap(), "BrowserBack");
    assert_eq!(key_code("browserback").unwrap(), "BrowserBack");
    assert!(key_code("unknown-key").is_err());
  }

  #[test]
  fn step_xy_reads_screenshot_pixels() {
    let step = json!({"action": "click", "x": 120.0, "y": 640.0});
    assert_eq!(step_xy(&step), Some((120.0, 640.0)));
    let by_index = json!({"action": "click", "elementIndex": "e3"});
    assert_eq!(step_xy(&by_index), None);
  }

  #[test]
  fn click_point_uses_xy_without_tree() {
    let step = json!({"action": "click", "x": 88.0, "y": 240.0, "elementIndex": "e1"});
    let unused = || -> Result<Vec<WinElem>, String> { panic!("tree unused when x,y set") };
    let pt = click_point(&step, "desktop", &unused).unwrap();
    assert_eq!(pt, (88.0, 240.0));
    let empty = || Ok(Vec::<WinElem>::new());
    let err = click_point(&json!({"action": "click"}), "desktop", &empty).unwrap_err();
    assert!(err.contains("x,y"), "{err}");
  }

  #[test]
  fn key_combo_expands_press_and_release() {
    let events = key_combo_events("ctrl+c").unwrap();
    assert_eq!(events.len(), 4);
    assert_eq!(events[0]["code"], "ControlLeft");
    assert_eq!(events[0]["down"], true);
    assert_eq!(events[1]["code"], "KeyC");
    assert_eq!(events[1]["down"], true);
    assert_eq!(events[2]["code"], "KeyC");
    assert_eq!(events[2]["down"], false);
    assert_eq!(events[3]["code"], "ControlLeft");
    assert_eq!(events[3]["down"], false);
  }

  #[test]
  fn parse_element_index_e1() {
    assert_eq!(parse_element_index("e1").unwrap(), 0);
    assert_eq!(parse_element_index("E12").unwrap(), 11);
  }

  #[test]
  fn click_events_are_down_up() {
    let ev = click_events(10.0, 20.0);
    assert_eq!(ev.len(), 3);
    assert_eq!(ev[1]["buttons"], 1);
    assert_eq!(ev[2]["buttons"], 0);
  }

  #[test]
  fn parses_uiautomator_clickable_nodes() {
    let xml = r#"<hierarchy><node clickable="false" text="" content-desc="" class="android.widget.FrameLayout" package="com.uncube.launcher3" bounds="[0,0][2560,1440]"><node clickable="true" text="Store" content-desc="" class="android.widget.TextView" package="com.uncube.launcher3" bounds="[53,248][462,595]"/></node></hierarchy>"#;
    let nodes = parse_uiautomator_xml(xml);
    assert_eq!(nodes.len(), 1);
    assert_eq!(nodes[0].title, "Store");
    assert_eq!(nodes[0].app, "com.uncube.launcher3");
    assert_eq!(nodes[0].center(), (257.5, 421.5));
  }
}
