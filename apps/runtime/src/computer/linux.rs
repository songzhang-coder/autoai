//! Linux X11 Computer Use：AT-SPI（autoai-a11y.py）+ xdotool 列窗；截图/键鼠走 rc。

use super::*;
use crate::rc::RcHost;
use serde_json::{json, Value};
use std::path::PathBuf;
use std::time::Duration;

/// AT-SPI 控件树命令前缀：headless 按需桌面用 ~/.local/bin/autoai-a11y（run-prefix 包装），
/// 云桌面用 python3 + /usr/local/bin/autoai-a11y.py。
fn a11y_cmd() -> Result<Vec<String>, String> {
  if let Ok(home) = std::env::var("HOME") {
    let local = PathBuf::from(&home).join(".local/bin/autoai-a11y");
    if local.is_file() {
      return Ok(vec![local.to_string_lossy().into_owned()]);
    }
  }
  let sys = "/usr/local/bin/autoai-a11y.py";
  if std::path::Path::new(sys).is_file() {
    return Ok(vec!["python3".into(), sys.into()]);
  }
  Err("autoai-a11y 未安装".into())
}

pub(crate) fn run(rc: &RcHost, action: &str, args: &Value) -> Result<Value, String> {
  match action {
    "listApps" => Ok(json!({"ok": true, "result": {"apps": list_apps()?}})),
    "getState" => get_state(rc, args),
    "act" => act(rc, args),
    "dispose" => Ok(json!({"ok": true, "result": {"disposed": true}})),
    _ => Err(format!("unknown computer action: {action}")),
  }
}

fn list_apps() -> Result<Vec<Value>, String> {
  let script = r#"xdotool search --onlyvisible --name "." 2>/dev/null | while read -r id; do
  name=$(xdotool getwindowname "$id" 2>/dev/null || true)
  [ -n "$name" ] && printf '%s\t%s\n' "$id" "$name"
done"#;
  let out = run_bash(script, Duration::from_secs(15))?;
  let mut apps = Vec::new();
  for line in out.lines() {
    let line = line.trim();
    if line.is_empty() {
      continue;
    }
    let Some((id, name)) = line.split_once('\t') else {
      continue;
    };
    let id = id.trim();
    let name = name.trim();
    if id.is_empty() || name.is_empty() {
      continue;
    }
    apps.push(json!({"bundleId": id, "name": name, "window": name}));
    if apps.len() >= 40 {
      break;
    }
  }
  let mut out = vec![desktop_app_entry()];
  out.append(&mut apps);
  Ok(out)
}

fn get_state(rc: &RcHost, args: &Value) -> Result<Value, String> {
  let app = resolve_app(args_str(args, "app"));
  let _ = focus_window(&app);
  let (tree, tree_err) = dump_a11y(&app);
  let shot = snapshot_image(rc)?;
  let sw = shot.get("width").and_then(|v| v.as_u64()).unwrap_or(0);
  let sh = shot.get("height").and_then(|v| v.as_u64()).unwrap_or(0);
  let text = if tree.is_empty() {
    format!("mode=ax\na11y dump failed: {}", tree_err.unwrap_or_else(|| "empty".into()))
  } else {
    tree
  };
  Ok(json!({
    "ok": true,
    "result": {
      "ok": true,
      "mode": "ax",
      "app": app,
      "text": text,
      "screenshotWidth": sw,
      "screenshotHeight": sh,
      "message": format!("screenshot {sw}x{sh}; click x,y in this pixel space, or elementIndex"),
    },
    "images": [shot],
  }))
}

fn act(rc: &RcHost, args: &Value) -> Result<Value, String> {
  let app = resolve_app(args_str(args, "app"));
  let _ = focus_window(&app);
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
    let err_msg = match run_step(rc, &app, step) {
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
        let (tree, _) = dump_a11y(&app);
        last_tree = tree;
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
    "app": app,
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

fn run_step(rc: &RcHost, app: &str, step: &Value) -> Result<(), String> {
  let action = step_str(step, "action").to_lowercase();
  let idx = step_str(step, "elementIndex");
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
      if let Some((cx, cy)) = super::step_xy(step) {
        inject_shot(rc, click_events(cx, cy))?;
        if matches!(action.as_str(), "type" | "setvalue") && !text.is_empty() {
          if action == "setvalue" {
            let _ = inject(rc, key_combo_events("ctrl+a")?);
          }
          inject(rc, vec![json!({"type": "text", "text": text})])?;
        }
        return Ok(());
      }
      if idx.is_empty() {
        return Err(format!("{action} 需要 x,y 或 elementIndex"));
      }
      act_by_element(rc, app, &idx, &action, &text)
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

fn act_by_element(rc: &RcHost, app: &str, idx: &str, action: &str, text: &str) -> Result<(), String> {
  let act_name = match action {
    "setvalue" | "selecttext" => "setValue",
    other => other,
  };
  let mut argv = a11y_cmd()?;
  argv.push("--act".into());
  argv.push(app.into());
  argv.push(idx.into());
  argv.push(act_name.into());
  if !text.is_empty() {
    argv.push(text.into());
  }
  let out = run_argv(&argv, Duration::from_secs(20))?;
  let raw = out.trim();
  let parsed: Value = serde_json::from_str(raw).map_err(|_| {
    if raw.is_empty() {
      "a11y act failed".into()
    } else {
      raw.to_string()
    }
  })?;
  if parsed.get("ok").and_then(|v| v.as_bool()) != Some(true) {
    let err = parsed
      .get("error")
      .and_then(|v| v.as_str())
      .unwrap_or("a11y act failed");
    return Err(err.into());
  }
  let via = parsed.get("via").and_then(|v| v.as_str()).unwrap_or("");
  let cx = parsed.get("cx").and_then(|v| v.as_f64()).unwrap_or(0.0);
  let cy = parsed.get("cy").and_then(|v| v.as_f64()).unwrap_or(0.0);
  match via {
    "coords" => inject(rc, click_events(cx, cy)),
    "coords+type" => {
      if cx != 0.0 || cy != 0.0 {
        inject(rc, click_events(cx, cy))?;
      }
      let t = parsed
        .get("text")
        .and_then(|v| v.as_str())
        .unwrap_or(text);
      if parsed.get("replace").and_then(|v| v.as_bool()).unwrap_or(false) {
        if let Ok(events) = key_combo_events("ctrl+a") {
          let _ = inject(rc, events);
        }
      }
      inject(rc, vec![json!({"type": "text", "text": t})])
    }
    other => Err(format!("unsupported a11y via {other:?}")),
  }
}

fn dump_a11y(app: &str) -> (String, Option<String>) {
  let mut argv = match a11y_cmd() {
    Ok(v) => v,
    Err(e) => return (String::new(), Some(e)),
  };
  argv.push(app.to_string());
  match run_argv(&argv, Duration::from_secs(20)) {
    Ok(out) => {
      let tree = out.split("<<<HANDLES>>>").next().unwrap_or("").trim().to_string();
      if tree.is_empty() {
        (String::new(), Some("empty a11y dump".into()))
      } else {
        (tree, None)
      }
    }
    Err(e) => (String::new(), Some(e)),
  }
}

fn resolve_app(app: String) -> String {
  let app = app.trim().to_string();
  if app.is_empty() || app.eq_ignore_ascii_case("desktop") {
    return "desktop".into();
  }
  if app.parse::<i64>().is_err() {
    return app;
  }
  let script = format!("xdotool getwindowname {} 2>/dev/null", shell_quote(&app));
  match run_bash(&script, Duration::from_secs(5)) {
    Ok(name) => {
      let name = name.trim();
      if name.is_empty() {
        app
      } else {
        name.to_string()
      }
    }
    Err(_) => app,
  }
}

fn focus_window(app: &str) -> Result<(), String> {
  let app = app.trim();
  if app.is_empty() || app.eq_ignore_ascii_case("desktop") {
    return Ok(());
  }
  let script = if app.parse::<i64>().is_ok() {
    format!(
      "xdotool windowactivate --sync {} 2>/dev/null || true",
      shell_quote(app)
    )
  } else {
    format!(
      r#"id=$(xdotool search --onlyvisible --name {} 2>/dev/null | head -1); [ -n "$id" ] && xdotool windowactivate --sync "$id""#,
      shell_quote(app)
    )
  };
  let _ = run_bash(&script, Duration::from_secs(10));
  Ok(())
}
