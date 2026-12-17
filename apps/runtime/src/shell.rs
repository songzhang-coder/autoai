//! 工作空间命令入口解析：网关下发 bash / python3，Windows 客户端落到内置或本机真实可执行文件。

#[cfg(windows)]
use std::path::{Path, PathBuf};
#[cfg(windows)]
use std::sync::OnceLock;

/// 内置运行时根目录（含 bin/bash.exe），由启动时注入。
#[cfg(windows)]
static RUNTIME_ROOT: OnceLock<PathBuf> = OnceLock::new();

/// 注册内置 runtime 根目录（Windows 打包进安装包的 bash）。
#[cfg(windows)]
pub fn set_runtime_root(path: PathBuf) {
  let _ = RUNTIME_ROOT.set(path);
}

/// 解析可执行入口：优先内置 bash，再落到本机 Git / Python。
pub fn resolve_program(program: &str) -> String {
  let name = program.trim();
  if name.is_empty() {
    return String::new();
  }
  #[cfg(windows)]
  {
    if is_bash_name(name) {
      if let Some(path) = find_windows_bash() {
        return path;
      }
    }
    if is_python3_name(name) {
      if let Some(path) = find_windows_python() {
        return path;
      }
    }
  }
  name.to_string()
}

/// bash 在 Windows 上是否已解析到真实可执行文件。
pub fn windows_bash_missing(program: &str) -> bool {
  #[cfg(windows)]
  {
    return is_bash_name(program) && find_windows_bash().is_none();
  }
  #[cfg(not(windows))]
  {
    let _ = program;
    false
  }
}

/// python3 在 Windows 上是否已解析到真实解释器。
pub fn windows_python_missing(program: &str) -> bool {
  #[cfg(windows)]
  {
    return is_python3_name(program) && find_windows_python().is_none();
  }
  #[cfg(not(windows))]
  {
    let _ = program;
    false
  }
}

/// 为子进程补齐内置 bash / Git / Python 目录。
pub fn enrich_path_for_child(existing: Option<String>) -> Option<String> {
  #[cfg(windows)]
  {
    let mut parts: Vec<PathBuf> = Vec::new();
    for dir in windows_tool_dirs() {
      if dir.is_dir() {
        parts.push(dir);
      }
    }
    let remainder = existing.or_else(|| std::env::var("PATH").ok()).unwrap_or_default();
    for part in std::env::split_paths(&remainder) {
      if part.as_os_str().is_empty() {
        continue;
      }
      if !parts.iter().any(|p| p == &part) {
        parts.push(part);
      }
    }
    return std::env::join_paths(parts)
      .ok()
      .map(|os| os.to_string_lossy().into_owned());
  }
  #[cfg(not(windows))]
  {
    existing.or_else(|| std::env::var("PATH").ok())
  }
}

/// 给内置 bash 补临时目录等环境，避免 msys 缺 /tmp 告警。
pub fn apply_runtime_env(cmd: &mut std::process::Command) {
  #[cfg(windows)]
  {
    if let Some(root) = RUNTIME_ROOT.get() {
      let tmp = root.join("tmp");
      let _ = std::fs::create_dir_all(&tmp);
      cmd.env("TMP", &tmp);
      cmd.env("TEMP", &tmp);
      cmd.env("TMPDIR", &tmp);
    }
  }
  #[cfg(not(windows))]
  {
    let _ = cmd;
  }
}

#[cfg(windows)]
fn is_bash_name(name: &str) -> bool {
  let base = Path::new(name)
    .file_name()
    .and_then(|s| s.to_str())
    .unwrap_or(name);
  base.eq_ignore_ascii_case("bash") || base.eq_ignore_ascii_case("bash.exe")
}

#[cfg(windows)]
fn is_python3_name(name: &str) -> bool {
  let base = Path::new(name)
    .file_name()
    .and_then(|s| s.to_str())
    .unwrap_or(name);
  base.eq_ignore_ascii_case("python3")
    || base.eq_ignore_ascii_case("python3.exe")
    || base.eq_ignore_ascii_case("python")
    || base.eq_ignore_ascii_case("python.exe")
}

#[cfg(windows)]
fn find_windows_bash() -> Option<String> {
  if let Some(root) = RUNTIME_ROOT.get() {
    let candidate = root.join("bin").join("bash.exe");
    if candidate.is_file() {
      return Some(candidate.to_string_lossy().into_owned());
    }
  }
  for root in discover_runtime_roots() {
    let candidate = root.join("bin").join("bash.exe");
    if candidate.is_file() {
      let _ = RUNTIME_ROOT.set(root);
      return Some(candidate.to_string_lossy().into_owned());
    }
  }
  if let Some(path) = which_on_path("bash.exe").or_else(|| which_on_path("bash")) {
    if looks_runnable(&path) {
      return Some(path);
    }
  }
  for dir in windows_git_dirs() {
    let candidate = dir.join("bash.exe");
    if candidate.is_file() {
      return Some(candidate.to_string_lossy().into_owned());
    }
  }
  None
}

#[cfg(windows)]
fn find_windows_python() -> Option<String> {
  for dir in windows_python_dirs() {
    for name in ["python.exe", "python3.exe"] {
      let candidate = dir.join(name);
      if candidate.is_file() && !is_windowsapps_stub(&candidate) {
        return Some(candidate.to_string_lossy().into_owned());
      }
    }
  }
  for name in ["python.exe", "python3.exe"] {
    if let Some(path) = which_on_path(name) {
      let p = PathBuf::from(&path);
      if is_windowsapps_stub(&p) {
        continue;
      }
      if looks_runnable(&path) {
        return Some(path);
      }
    }
  }
  None
}

#[cfg(windows)]
fn discover_runtime_roots() -> Vec<PathBuf> {
  let mut out = Vec::new();
  if let Ok(exe) = std::env::current_exe() {
    if let Some(dir) = exe.parent() {
      out.push(dir.join("resources").join("runtime"));
      out.push(dir.join("runtime"));
    }
  }
  out
}

#[cfg(windows)]
fn is_windowsapps_stub(path: &Path) -> bool {
  if path
    .components()
    .any(|c| c.as_os_str().eq_ignore_ascii_case("WindowsApps"))
  {
    return true;
  }
  if let Ok(meta) = std::fs::metadata(path) {
    if meta.len() == 0 {
      return true;
    }
  }
  false
}

#[cfg(windows)]
fn looks_runnable(path: &str) -> bool {
  let p = Path::new(path);
  p.is_file() && !is_windowsapps_stub(p)
}

#[cfg(windows)]
fn which_on_path(name: &str) -> Option<String> {
  let Ok(path_var) = std::env::var("PATH") else {
    return None;
  };
  for dir in std::env::split_paths(&path_var) {
    let candidate = dir.join(name);
    if candidate.is_file() {
      return Some(candidate.to_string_lossy().into_owned());
    }
  }
  None
}

#[cfg(windows)]
fn windows_python_dirs() -> Vec<PathBuf> {
  let mut out = Vec::new();
  let mut push_dir = |p: PathBuf| {
    if p.is_dir() && !out.iter().any(|x| x == &p) {
      out.push(p);
    }
  };
  if let Ok(local) = std::env::var("LOCALAPPDATA") {
    let base = PathBuf::from(local).join("Programs").join("Python");
    for ver in ["Python313", "Python312", "Python311", "Python310"] {
      push_dir(base.join(ver));
    }
  }
  if let Ok(pf) = std::env::var("PROGRAMFILES") {
    for ver in ["Python313", "Python312", "Python311", "Python310"] {
      push_dir(PathBuf::from(&pf).join(ver));
    }
  }
  out
}

#[cfg(windows)]
fn windows_git_dirs() -> Vec<PathBuf> {
  let mut out = Vec::new();
  let mut push_dir = |p: PathBuf| {
    if p.is_dir() && !out.iter().any(|x| x == &p) {
      out.push(p);
    }
  };
  if let Ok(pf) = std::env::var("PROGRAMFILES") {
    let git = PathBuf::from(pf).join("Git");
    push_dir(git.join("bin"));
    push_dir(git.join("usr").join("bin"));
  }
  if let Ok(pf86) = std::env::var("ProgramFiles(x86)") {
    let git = PathBuf::from(pf86).join("Git");
    push_dir(git.join("bin"));
    push_dir(git.join("usr").join("bin"));
  }
  if let Ok(local) = std::env::var("LOCALAPPDATA") {
    let git = PathBuf::from(local).join("Programs").join("Git");
    push_dir(git.join("bin"));
    push_dir(git.join("usr").join("bin"));
  }
  out
}

#[cfg(windows)]
fn windows_tool_dirs() -> Vec<PathBuf> {
  let mut out = Vec::new();
  let mut push_dir = |p: PathBuf| {
    if p.is_dir() && !out.iter().any(|x| x == &p) {
      out.push(p);
    }
  };
  if let Some(root) = RUNTIME_ROOT.get() {
    push_dir(root.join("bin"));
  }
  for root in discover_runtime_roots() {
    push_dir(root.join("bin"));
  }
  for dir in windows_python_dirs() {
    push_dir(dir.clone());
    push_dir(dir.join("Scripts"));
  }
  for dir in windows_git_dirs() {
    push_dir(dir);
  }
  out
}
