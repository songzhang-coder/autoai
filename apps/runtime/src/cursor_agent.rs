//! Cursor CLI：网关下发 runtime.cursor.*，各平台在本机探测安装与写入鉴权配置。
//!
//! 鉴权落盘与进程环境（XDG_CONFIG_HOME / APPDATA）由 runtime 按本机约定完成，网关只下发凭据内容。

use crate::Outbound;
use serde_json::{json, Value};
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::Arc;
use std::thread;

/// 处理 runtime.cursor.*。
pub fn handle(out: Arc<dyn Outbound>, obj: &Value) {
  match obj.get("type").and_then(|v| v.as_str()).unwrap_or("") {
    "runtime.cursor.ensureAgent" => ensure_agent(out, obj),
    "runtime.cursor.prepareAuth" => prepare_auth(out, obj),
    _ => {}
  }
}

fn ensure_agent(out: Arc<dyn Outbound>, obj: &Value) {
  let request_id = crate::str_field(obj, "requestId");
  thread::spawn(move || {
    match ensure_cursor_agent() {
      Ok(bin) => out.send(json!({
        "type": "runtime.cursor.ensureAgent.result",
        "requestId": request_id,
        "ok": true,
        "bin": bin,
      })),
      Err(message) => out.send(json!({
        "type": "runtime.cursor.ensureAgent.result",
        "requestId": request_id,
        "ok": false,
        "code": "cursor_agent",
        "message": message,
        "error": message,
      })),
    }
  });
}

fn prepare_auth(out: Arc<dyn Outbound>, obj: &Value) {
  let request_id = crate::str_field(obj, "requestId");
  let workspace_root = crate::str_field(obj, "workspaceRoot");
  let auth_json = auth_json_bytes(obj);
  let use_http1 = obj
    .get("useHttp1ForAgent")
    .and_then(|v| v.as_bool())
    .unwrap_or(true);
  thread::spawn(move || match prepare_cursor_auth(&workspace_root, &auth_json, use_http1) {
    Ok(env) => out.send(json!({
      "type": "runtime.cursor.prepareAuth.result",
      "requestId": request_id,
      "ok": true,
      "env": env,
    })),
    Err(message) => out.send(json!({
      "type": "runtime.cursor.prepareAuth.result",
      "requestId": request_id,
      "ok": false,
      "code": "cursor_auth",
      "message": message,
      "error": message,
    })),
  });
}

fn auth_json_bytes(obj: &Value) -> Vec<u8> {
  match obj.get("authJson") {
    Some(Value::String(s)) => s.as_bytes().to_vec(),
    Some(v) => v.to_string().into_bytes(),
    None => Vec::new(),
  }
}

/// 在工作区写入 Cursor 鉴权与 cli-config，返回启动 cursor-agent 须合并的环境变量。
///
/// 各平台 cursor-agent 找凭据的约定不同（见 `cursor_auth_layout`），一律隔离在工作区下。
fn prepare_cursor_auth(
  workspace_root: &str,
  auth_json: &[u8],
  use_http1: bool,
) -> Result<serde_json::Map<String, Value>, String> {
  let root = PathBuf::from(workspace_root.trim());
  if root.as_os_str().is_empty() {
    return Err("workspaceRoot 为空".into());
  }
  if auth_json.iter().all(|b| b.is_ascii_whitespace()) {
    return Err("authJson 为空".into());
  }
  let parsed: Value =
    serde_json::from_slice(auth_json).map_err(|e| format!("authJson 不是合法 JSON: {e}"))?;
  if parsed
    .get("accessToken")
    .and_then(|v| v.as_str())
    .map(str::trim)
    .filter(|s| !s.is_empty())
    .is_none()
  {
    return Err("authJson 缺少 accessToken".into());
  }

  let layout = cursor_auth_layout(&root);
  fs::create_dir_all(&layout.auth_dir).map_err(|e| format!("创建 Cursor 配置目录失败: {e}"))?;
  fs::write(layout.auth_dir.join("auth.json"), auth_json)
    .map_err(|e| format!("写入 auth.json 失败: {e}"))?;
  if use_http1 {
    write_cli_config_http1(&layout.auth_dir.join("cli-config.json"))?;
  }

  let mut env = serde_json::Map::new();
  for (k, v) in layout.env {
    env.insert(k, Value::String(v));
  }
  Ok(env)
}

struct CursorAuthLayout {
  /// 存放 auth.json / cli-config.json 的目录。
  auth_dir: PathBuf,
  env: Vec<(String, String)>,
}

/// 本机 cursor-agent 的鉴权落点与须注入的环境（工作区隔离）。
fn cursor_auth_layout(workspace_root: &Path) -> CursorAuthLayout {
  cursor_auth_layout_for(workspace_root)
}

#[cfg(windows)]
fn cursor_auth_layout_for(workspace_root: &Path) -> CursorAuthLayout {
  // Windows：%APPDATA%\Cursor\auth.json
  let config_home = workspace_root
    .join(".autoai")
    .join("cursor")
    .join("config");
  let auth_dir = config_home.join("Cursor");
  CursorAuthLayout {
    auth_dir,
    env: vec![("APPDATA".into(), config_home.to_string_lossy().into_owned())],
  }
}

#[cfg(target_os = "macos")]
fn cursor_auth_layout_for(workspace_root: &Path) -> CursorAuthLayout {
  // macOS：默认 Keychain；文件路径为 $HOME/.cursor/auth.json（不认 XDG_CONFIG_HOME）。
  // 隔离：伪造 HOME + AGENT_CLI_CREDENTIAL_STORE=file；cli-config 经 CURSOR_CONFIG_DIR。
  let home = workspace_root.join(".autoai").join("cursor").join("home");
  let auth_dir = home.join(".cursor");
  CursorAuthLayout {
    auth_dir: auth_dir.clone(),
    env: vec![
      ("HOME".into(), home.to_string_lossy().into_owned()),
      (
        "AGENT_CLI_CREDENTIAL_STORE".into(),
        "file".into(),
      ),
      (
        "CURSOR_CONFIG_DIR".into(),
        auth_dir.to_string_lossy().into_owned(),
      ),
    ],
  }
}

#[cfg(all(not(windows), not(target_os = "macos")))]
fn cursor_auth_layout_for(workspace_root: &Path) -> CursorAuthLayout {
  // Linux：$XDG_CONFIG_HOME/cursor/auth.json
  let config_home = workspace_root
    .join(".autoai")
    .join("cursor")
    .join("config");
  let auth_dir = config_home.join("cursor");
  CursorAuthLayout {
    auth_dir,
    env: vec![(
      "XDG_CONFIG_HOME".into(),
      config_home.to_string_lossy().into_owned(),
    )],
  }
}

fn write_cli_config_http1(path: &Path) -> Result<(), String> {
  let mut doc = match fs::read(path) {
    Ok(raw) if !raw.is_empty() => serde_json::from_slice::<Value>(&raw).unwrap_or(json!({})),
    _ => json!({}),
  };
  let obj = doc.as_object_mut().ok_or_else(|| "cli-config.json 根须为对象".to_string())?;
  if !obj.contains_key("version") {
    obj.insert("version".into(), json!(1));
  }
  let net = obj.entry("network").or_insert_with(|| json!({}));
  let net_obj = net
    .as_object_mut()
    .ok_or_else(|| "cli-config.json network 须为对象".to_string())?;
  net_obj.insert("useHttp1ForAgent".into(), json!(true));
  let out = serde_json::to_vec_pretty(&doc).map_err(|e| format!("序列化 cli-config: {e}"))?;
  let mut with_nl = out;
  if !with_nl.ends_with(b"\n") {
    with_nl.push(b'\n');
  }
  fs::write(path, with_nl).map_err(|e| format!("写入 cli-config.json 失败: {e}"))
}

fn ensure_cursor_agent() -> Result<String, String> {
  if let Some(bin) = find_cursor_agent() {
    return Ok(bin);
  }
  install_cursor_agent()?;
  find_cursor_agent().ok_or_else(|| "安装后仍未找到 cursor-agent".to_string())
}

#[cfg(windows)]
fn find_cursor_agent() -> Option<String> {
  if let Some(path) = which("cursor-agent") {
    return Some(path);
  }
  let mut candidates = Vec::new();
  if let Some(local) = std::env::var_os("LOCALAPPDATA").map(PathBuf::from) {
    candidates.push(local.join("cursor-agent").join("cursor-agent.cmd"));
    candidates.push(local.join("cursor-agent").join("cursor-agent.exe"));
    candidates.push(local.join("cursor-agent").join("cursor-agent.ps1"));
  }
  if let Some(home) = std::env::var_os("USERPROFILE").map(PathBuf::from) {
    candidates.push(home.join(".local").join("bin").join("cursor-agent.cmd"));
    candidates.push(home.join(".autoai").join("bin").join("cursor-agent.cmd"));
    candidates.push(home.join(".autoai").join("bin").join("cursor-agent.exe"));
  }
  candidates
    .into_iter()
    .find(|p| p.is_file())
    .map(|p| p.to_string_lossy().into_owned())
}

#[cfg(not(windows))]
fn find_cursor_agent() -> Option<String> {
  if let Some(path) = which("cursor-agent") {
    return Some(path);
  }
  let mut candidates = Vec::new();
  if let Some(home) = std::env::var_os("HOME").map(PathBuf::from) {
    candidates.push(home.join(".local").join("bin").join("cursor-agent"));
    candidates.push(home.join(".autoai").join("bin").join("cursor-agent"));
  }
  // 云桌面可选只读挂载点（与官方 ~/.local 安装并存，无特殊分支）。
  candidates.push(PathBuf::from("/opt/autoai/cursor-agent/cursor-agent"));
  candidates
    .into_iter()
    .find(|p| p.is_file() && is_executable(p))
    .map(|p| p.to_string_lossy().into_owned())
}

#[cfg(windows)]
fn install_cursor_agent() -> Result<(), String> {
  let status = Command::new("powershell.exe")
    .args([
      "-NoProfile",
      "-NonInteractive",
      "-ExecutionPolicy",
      "Bypass",
      "-Command",
      "irm 'https://cursor.com/install?win32=true' | iex",
    ])
    .status()
    .map_err(|e| format!("启动安装失败: {e}"))?;
  if status.success() {
    Ok(())
  } else {
    Err(format!("Cursor CLI 安装退出码 {}", status.code().unwrap_or(-1)))
  }
}

#[cfg(not(windows))]
fn install_cursor_agent() -> Result<(), String> {
  let script = r#"set -euo pipefail
curl -fsSL 'https://cursor.com/install' | bash
mkdir -p "$HOME/.autoai/bin"
if [ -x "$HOME/.local/bin/cursor-agent" ]; then
  ln -sfn "$HOME/.local/bin/cursor-agent" "$HOME/.autoai/bin/cursor-agent"
fi"#;
  let status = Command::new("bash")
    .args(["-lc", script])
    .status()
    .map_err(|e| format!("启动安装失败: {e}"))?;
  if status.success() {
    Ok(())
  } else {
    Err(format!("Cursor CLI 安装退出码 {}", status.code().unwrap_or(-1)))
  }
}

fn which(name: &str) -> Option<String> {
  #[cfg(windows)]
  let output = Command::new("where.exe").arg(name).output().ok()?;
  #[cfg(not(windows))]
  let output = Command::new("sh").args(["-lc", &format!("command -v {name}")]).output().ok()?;
  if !output.status.success() {
    return None;
  }
  let text = String::from_utf8_lossy(&output.stdout);
  let line = text.lines().next()?.trim();
  if line.is_empty() {
    None
  } else {
    Some(line.to_string())
  }
}

#[cfg(not(windows))]
fn is_executable(path: &std::path::Path) -> bool {
  use std::os::unix::fs::PermissionsExt;
  std::fs::metadata(path)
    .map(|m| m.permissions().mode() & 0o111 != 0)
    .unwrap_or(false)
}

#[cfg(test)]
mod tests {
  use super::*;
  use std::collections::BTreeMap;
  use std::time::{SystemTime, UNIX_EPOCH};

  #[test]
  fn prepare_auth_writes_platform_layout_and_env() {
    let stamp = SystemTime::now()
      .duration_since(UNIX_EPOCH)
      .map(|d| d.as_nanos())
      .unwrap_or(0);
    let root_path = std::env::temp_dir().join(format!("autoai-cursor-auth-{stamp}"));
    fs::create_dir_all(&root_path).expect("mkdir");
    let root = root_path.to_string_lossy().into_owned();
    let auth = br#"{"accessToken":"tok-a","refreshToken":"r"}"#;
    let env = prepare_cursor_auth(&root, auth, true).expect("prepare");
    let layout = cursor_auth_layout(&root_path);
    let auth_path = layout.auth_dir.join("auth.json");
    assert!(auth_path.is_file(), "missing {}", auth_path.display());
    let cli_path = layout.auth_dir.join("cli-config.json");
    assert!(cli_path.is_file(), "missing {}", cli_path.display());
    let cli: Value = serde_json::from_slice(&fs::read(&cli_path).unwrap()).unwrap();
    assert_eq!(cli["network"]["useHttp1ForAgent"], true);

    let got: BTreeMap<String, String> = env
      .into_iter()
      .map(|(k, v)| (k, v.as_str().unwrap_or("").to_string()))
      .collect();
    assert!(!got.contains_key("CURSOR_AUTH_TOKEN"));
    for (k, v) in layout.env {
      assert_eq!(got.get(&k).map(String::as_str), Some(v.as_str()), "env {k}");
    }
    let _ = fs::remove_dir_all(&root_path);
  }
}
