//! Android Computer Use：uiautomator 出控件树，截图/键鼠走 rc（screencap + input）。
//! 系统命令一律走 `rc::android`（含 `su -c`），与人远控同一套。

use super::*;
use crate::rc::android::{display_size, shell_stdout};
use crate::rc::RcHost;
use serde_json::{json, Value};
use std::time::Duration;

const DUMP_PATH: &str = "/data/local/tmp/autoai-uidump.xml";

pub(crate) fn run(rc: &RcHost, action: &str, args: &Value) -> Result<Value, String> {
  match action {
    "listApps" => Ok(json!({"ok": true, "result": {"apps": apps_from_windows(&list_nodes()?)}})),
    "getState" => {
      let app = resolve_app(args_str(args, "app"));
      let _ = focus_app(&app);
      window_get_state(rc, &app, &list_nodes()?)
    }
    "act" => {
      let app = resolve_app(args_str(args, "app"));
      window_act(rc, &app, args, list_nodes, focus_app)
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
  // desktop = 当前前台全屏，保持原窗口。
  if app.is_empty() || app.eq_ignore_ascii_case("desktop") {
    return Ok(());
  }
  let pkg = app.split('/').next().unwrap_or(app).replace('"', "").replace('\\', "");
  if pkg.is_empty() {
    return Ok(());
  }
  if current_package().is_some_and(|cur| cur.eq_ignore_ascii_case(&pkg)) {
    return Ok(());
  }
  let _ = shell_stdout(
    "monkey",
    &[
      "-p",
      &pkg,
      "-c",
      "android.intent.category.LAUNCHER",
      "1",
    ],
  );
  std::thread::sleep(Duration::from_millis(400));
  Ok(())
}

fn current_package() -> Option<String> {
  let out = shell_stdout("dumpsys", &["window"]).ok()?;
  for line in out.lines() {
    let line = line.trim();
    if !line.contains("mCurrentFocus=") && !line.contains("mFocusedApp=") {
      continue;
    }
    if let Some(pkg) = package_from_focus(line) {
      return Some(pkg);
    }
  }
  None
}

fn package_from_focus(line: &str) -> Option<String> {
  let bytes = line.as_bytes();
  let mut i = 0;
  while i + 2 < bytes.len() {
    if bytes[i].is_ascii_lowercase()
      && bytes[i + 1] == b'o'
      && bytes[i + 2] == b'm'
      && (i == 0 || bytes[i - 1] == b' ' || bytes[i - 1] == b'{')
    {
      let rest = &line[i..];
      let end = rest.find([' ', '/', '}']).unwrap_or(rest.len());
      let pkg = &rest[..end];
      if pkg.contains('.') {
        return Some(pkg.to_string());
      }
    }
    i += 1;
  }
  None
}

fn list_nodes() -> Result<Vec<WinElem>, String> {
  let xml = dump_ui()?;
  let mut nodes = parse_uiautomator_xml(&xml);
  if nodes.is_empty() {
    let (w, h) = display_size();
    nodes.push(WinElem {
      id: "desktop".into(),
      app: "desktop".into(),
      title: "Android".into(),
      x: 0,
      y: 0,
      w: w as i32,
      h: h as i32,
    });
  }
  Ok(nodes)
}

fn dump_ui() -> Result<String, String> {
  let _ = std::fs::remove_file(DUMP_PATH);
  let out = shell_stdout("uiautomator", &["dump", DUMP_PATH])?;
  let xml = std::fs::read_to_string(DUMP_PATH).map_err(|e| format!("读 uiautomator dump: {e}"))?;
  if xml.len() < 32 {
    return Err(format!("uiautomator dump 为空: {}", out.trim()));
  }
  Ok(xml)
}
