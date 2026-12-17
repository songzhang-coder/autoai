//! Git：网关下发 runtime.git.ensure，各平台探测并在缺失时安装（插件 GitLab 克隆依赖）。

use crate::Outbound;
use serde_json::{json, Value};
use std::path::PathBuf;
use std::process::Command;
use std::sync::Arc;
use std::thread;

/// 处理 runtime.git.*。
pub fn handle(out: Arc<dyn Outbound>, obj: &Value) {
  match obj.get("type").and_then(|v| v.as_str()).unwrap_or("") {
    "runtime.git.ensure" => ensure_git_rpc(out, obj),
    _ => {}
  }
}

fn ensure_git_rpc(out: Arc<dyn Outbound>, obj: &Value) {
  let request_id = crate::str_field(obj, "requestId");
  thread::spawn(move || match ensure_git() {
    Ok(bin) => out.send(json!({
      "type": "runtime.git.ensure.result",
      "requestId": request_id,
      "ok": true,
      "bin": bin,
    })),
    Err(message) => out.send(json!({
      "type": "runtime.git.ensure.result",
      "requestId": request_id,
      "ok": false,
      "code": "git",
      "message": message,
      "error": message,
    })),
  });
}

fn ensure_git() -> Result<String, String> {
  if let Some(bin) = find_git() {
    return Ok(bin);
  }
  install_git()?;
  find_git().ok_or_else(|| "安装后仍未找到 git".to_string())
}

#[cfg(windows)]
fn find_git() -> Option<String> {
  if let Some(path) = which("git") {
    return Some(path);
  }
  let mut candidates = Vec::new();
  if let Some(pf) = std::env::var_os("ProgramFiles").map(PathBuf::from) {
    candidates.push(pf.join("Git").join("cmd").join("git.exe"));
    candidates.push(pf.join("Git").join("bin").join("git.exe"));
  }
  if let Some(pf86) = std::env::var_os("ProgramFiles(x86)").map(PathBuf::from) {
    candidates.push(pf86.join("Git").join("cmd").join("git.exe"));
  }
  if let Some(local) = std::env::var_os("LOCALAPPDATA").map(PathBuf::from) {
    candidates.push(local.join("Programs").join("Git").join("cmd").join("git.exe"));
  }
  candidates
    .into_iter()
    .find(|p| p.is_file())
    .map(|p| p.to_string_lossy().into_owned())
}

#[cfg(not(windows))]
fn find_git() -> Option<String> {
  if let Some(path) = which("git") {
    return Some(path);
  }
  ["/usr/bin/git", "/usr/local/bin/git", "/opt/homebrew/bin/git"]
    .into_iter()
    .map(PathBuf::from)
    .find(|p| p.is_file() && is_executable(p))
    .map(|p| p.to_string_lossy().into_owned())
}

#[cfg(windows)]
fn install_git() -> Result<(), String> {
  // 优先 winget（Win10/11 常见）；失败再下官方安装包静默安装。
  let winget = Command::new("winget")
    .args([
      "install",
      "--id",
      "Git.Git",
      "-e",
      "--source",
      "winget",
      "--accept-package-agreements",
      "--accept-source-agreements",
      "--disable-interactivity",
    ])
    .status();
  if let Ok(st) = winget {
    if st.success() {
      return Ok(());
    }
  }
  let ps = r#"
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$dest = Join-Path $env:TEMP 'Git-Installer-autoai.exe'
$headers = @{ 'User-Agent' = 'autoai-runtime' }
$rel = Invoke-RestMethod -Uri 'https://api.github.com/repos/git-for-windows/git/releases/latest' -Headers $headers
$asset = $rel.assets | Where-Object { $_.name -match '64-bit\.exe$' -and $_.name -notmatch 'BusyBox|MinGit|sha256' } | Select-Object -First 1
if (-not $asset) { throw 'Git for Windows 安装包未找到' }
Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $dest -Headers $headers
$p = Start-Process -FilePath $dest -ArgumentList '/VERYSILENT','/NORESTART','/NOCANCEL','/SP-','/CLOSEAPPLICATIONS' -Wait -PassThru
if ($p.ExitCode -ne 0) { throw "Git 安装退出码 $($p.ExitCode)" }
"#;
  let status = Command::new("powershell.exe")
    .args(["-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", ps])
    .status()
    .map_err(|e| format!("启动 Git 安装失败: {e}"))?;
  if status.success() {
    Ok(())
  } else {
    Err(format!("Git 安装退出码 {}", status.code().unwrap_or(-1)))
  }
}

#[cfg(target_os = "linux")]
fn install_git() -> Result<(), String> {
  let script = r#"set -euo pipefail
if command -v git >/dev/null 2>&1; then exit 0; fi
if command -v apt-get >/dev/null 2>&1; then
  export DEBIAN_FRONTEND=noninteractive
  if command -v sudo >/dev/null 2>&1; then
    sudo -n apt-get update -qq && sudo -n apt-get install -y -qq git
  else
    apt-get update -qq && apt-get install -y -qq git
  fi
  exit 0
fi
if command -v dnf >/dev/null 2>&1; then
  if command -v sudo >/dev/null 2>&1; then sudo -n dnf install -y git; else dnf install -y git; fi
  exit 0
fi
if command -v yum >/dev/null 2>&1; then
  if command -v sudo >/dev/null 2>&1; then sudo -n yum install -y git; else yum install -y git; fi
  exit 0
fi
if command -v apk >/dev/null 2>&1; then
  if command -v sudo >/dev/null 2>&1; then sudo -n apk add --no-cache git; else apk add --no-cache git; fi
  exit 0
fi
echo '无法自动安装 git：未找到 apt/dnf/yum/apk' >&2
exit 1
"#;
  let status = Command::new("bash")
    .args(["-lc", script])
    .status()
    .map_err(|e| format!("启动 Git 安装失败: {e}"))?;
  if status.success() {
    Ok(())
  } else {
    Err(format!("Git 安装退出码 {}", status.code().unwrap_or(-1)))
  }
}

#[cfg(target_os = "macos")]
fn install_git() -> Result<(), String> {
  if which("brew").is_some() {
    let status = Command::new("brew")
      .args(["install", "git"])
      .status()
      .map_err(|e| format!("brew 安装 git 失败: {e}"))?;
    if status.success() {
      return Ok(());
    }
  }
  Err("未找到 git。请安装 Xcode Command Line Tools（xcode-select --install）或 Homebrew 后重试".into())
}

#[cfg(target_os = "android")]
fn install_git() -> Result<(), String> {
  if which("pkg").is_some() {
    let status = Command::new("pkg")
      .args(["install", "-y", "git"])
      .status()
      .map_err(|e| format!("pkg 安装 git 失败: {e}"))?;
    if status.success() {
      return Ok(());
    }
  }
  Err("未找到 git。在 Termux 执行 pkg install git 后重试".into())
}

#[cfg(not(any(windows, target_os = "linux", target_os = "macos", target_os = "android")))]
fn install_git() -> Result<(), String> {
  Err("当前平台不支持自动安装 git".into())
}

fn which(name: &str) -> Option<String> {
  #[cfg(windows)]
  let output = Command::new("where.exe").arg(name).output().ok()?;
  #[cfg(not(windows))]
  let output = Command::new("sh")
    .args(["-lc", &format!("command -v {name}")])
    .output()
    .ok()?;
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
