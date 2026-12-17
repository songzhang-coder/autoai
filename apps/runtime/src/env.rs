//! 子进程环境合成：执行目标内唯一的 PATH 来源。
//! 工作区工具链（~/.local/bin、~/.local/toolchains/bin、~/.local/toolchains/*/bin）排在最前，
//! 其后是网关下发的 PATH（未下发则用运行时进程自身 PATH），去重保序。

use std::path::PathBuf;

/// 合成子进程 PATH。
pub fn child_path(override_path: Option<String>) -> Option<String> {
  let base = crate::shell::enrich_path_for_child(override_path);
  let mut parts: Vec<PathBuf> = toolchain_dirs();
  if let Some(base) = base {
    for part in std::env::split_paths(&base) {
      if part.as_os_str().is_empty() || parts.iter().any(|p| p == &part) {
        continue;
      }
      parts.push(part);
    }
  }
  if parts.is_empty() {
    return None;
  }
  std::env::join_paths(parts)
    .ok()
    .map(|os| os.to_string_lossy().into_owned())
}

/// 工作区内的工具链 bin 目录：用户解压到 ~/.local/toolchains 的 go / node / zig 等无需再手工 export。
fn toolchain_dirs() -> Vec<PathBuf> {
  let mut out = Vec::new();
  // Termux：PREFIX/bin 是 pkg 工具链（bash / git / python）。
  if let Some(prefix) = std::env::var_os("PREFIX") {
    let bin = PathBuf::from(prefix).join("bin");
    if bin.is_dir() {
      out.push(bin);
    }
  }
  let Some(home) = home_dir() else {
    return out;
  };
  let local_bin = home.join(".local").join("bin");
  if local_bin.is_dir() {
    out.push(local_bin);
  }
  let root = home.join(".local").join("toolchains");
  let shared_bin = root.join("bin");
  if shared_bin.is_dir() {
    out.push(shared_bin);
  }
  if let Ok(read) = std::fs::read_dir(&root) {
    let mut dirs: Vec<PathBuf> = read
      .filter_map(|e| e.ok())
      .map(|e| e.path().join("bin"))
      .filter(|p| p.is_dir() && !out.contains(p))
      .collect();
    dirs.sort();
    out.extend(dirs);
  }
  out
}

fn home_dir() -> Option<PathBuf> {
  #[cfg(windows)]
  let key = "USERPROFILE";
  #[cfg(not(windows))]
  let key = "HOME";
  std::env::var_os(key)
    .filter(|v| !v.is_empty())
    .map(PathBuf::from)
}
