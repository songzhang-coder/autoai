//! 稳定设备号：由本机机器标识哈希得到 `rt-` + sha256 hex 前 16 位。

use sha2::{Digest, Sha256};

/// 由原始机器标识计算 deviceId（`rt-` + 16 hex）。
pub fn device_id_from_machine_key(raw: &str) -> String {
  let key = raw.trim();
  let digest = Sha256::digest(key.as_bytes());
  let mut hex = String::with_capacity(16);
  for b in digest.iter().take(8) {
    hex.push_str(&format!("{b:02x}"));
  }
  format!("rt-{hex}")
}

/// 读取当前平台机器标识并计算 deviceId；读不到则返回错误说明。
pub fn compute_device_id() -> Result<String, String> {
  let raw = platform_machine_id()?;
  if raw.trim().is_empty() {
    return Err("机器标识为空".into());
  }
  Ok(device_id_from_machine_key(&raw))
}

#[cfg(target_os = "linux")]
fn platform_machine_id() -> Result<String, String> {
  // 云桌面以非 root 运行时写不进 /etc；entrypoint 把稳定 id 落在工作区卷里。
  let mut paths: Vec<String> = Vec::new();
  if let Ok(home) = std::env::var("HOME") {
    let home = home.trim();
    if !home.is_empty() {
      paths.push(format!("{home}/.config/autoai/machine-id"));
    }
  }
  paths.push("/etc/machine-id".into());
  paths.push("/var/lib/dbus/machine-id".into());
  for path in paths {
    if let Ok(s) = std::fs::read_to_string(&path) {
      let s = s.trim().to_string();
      if !s.is_empty() {
        return Ok(s);
      }
    }
  }
  Err("缺少机器标识（HOME/.config/autoai/machine-id 或 /etc/machine-id）".into())
}

#[cfg(target_os = "macos")]
fn platform_machine_id() -> Result<String, String> {
  let out = std::process::Command::new("ioreg")
    .args(["-rd1", "-c", "IOPlatformExpertDevice"])
    .output()
    .map_err(|e| format!("ioreg: {e}"))?;
  if !out.status.success() {
    return Err("ioreg 失败".into());
  }
  let text = String::from_utf8_lossy(&out.stdout);
  for line in text.lines() {
    let line = line.trim();
    // "IOPlatformUUID" = "XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX"
    if let Some(rest) = line.strip_prefix("\"IOPlatformUUID\"") {
      if let Some(start) = rest.find('"') {
        let rest = &rest[start + 1..];
        if let Some(end) = rest.find('"') {
          let uuid = rest[..end].trim();
          if !uuid.is_empty() {
            return Ok(uuid.to_string());
          }
        }
      }
    }
  }
  Err("未找到 IOPlatformUUID".into())
}

/// 读已有机器标识；没有则生成并写入 path，保证同机重装 id 不变。
#[cfg_attr(not(any(test, target_os = "android")), allow(dead_code))]
fn persist_machine_id_at(path: &std::path::Path) -> Result<String, String> {
  if let Ok(s) = std::fs::read_to_string(path) {
    let s = s.trim().to_string();
    if !s.is_empty() {
      return Ok(s);
    }
  }
  let raw = generate_machine_key()?;
  if let Some(parent) = path.parent() {
    std::fs::create_dir_all(parent).map_err(|e| format!("创建机器标识目录失败: {e}"))?;
  }
  std::fs::write(path, format!("{raw}\n")).map_err(|e| format!("写入机器标识失败: {e}"))?;
  Ok(raw)
}

#[cfg_attr(not(any(test, target_os = "android")), allow(dead_code))]
fn generate_machine_key() -> Result<String, String> {
  if let Ok(s) = std::fs::read_to_string("/proc/sys/kernel/random/uuid") {
    let s = s.trim().to_string();
    if !s.is_empty() {
      return Ok(s);
    }
  }
  let nanos = std::time::SystemTime::now()
    .duration_since(std::time::UNIX_EPOCH)
    .map(|d| d.as_nanos())
    .unwrap_or(0);
  Ok(format!("{nanos:032x}"))
}

#[cfg(target_os = "android")]
fn platform_machine_id() -> Result<String, String> {
  let home = std::env::var("HOME").map_err(|_| "缺少 HOME")?;
  let home = home.trim();
  if home.is_empty() {
    return Err("缺少 HOME".into());
  }
  persist_machine_id_at(&std::path::PathBuf::from(home).join(".config/autoai/machine-id"))
}

#[cfg(windows)]
fn platform_machine_id() -> Result<String, String> {
  use std::os::windows::ffi::OsStringExt;
  use windows::Win32::Foundation::ERROR_SUCCESS;
  use windows::Win32::System::Registry::{
    RegCloseKey, RegOpenKeyExW, RegQueryValueExW, HKEY_LOCAL_MACHINE, KEY_READ, REG_SZ,
  };

  let sub = windows::core::w!("SOFTWARE\\Microsoft\\Cryptography");
  let name = windows::core::w!("MachineGuid");
  let mut hkey = windows::Win32::System::Registry::HKEY::default();
  let open = unsafe { RegOpenKeyExW(HKEY_LOCAL_MACHINE, sub, Some(0), KEY_READ, &mut hkey) };
  if open != ERROR_SUCCESS {
    return Err(format!("打开 MachineGuid 注册表失败: {open:?}"));
  }
  let mut typ = windows::Win32::System::Registry::REG_VALUE_TYPE::default();
  let mut size = 0u32;
  let probe = unsafe { RegQueryValueExW(hkey, name, None, Some(&mut typ), None, Some(&mut size)) };
  if probe != ERROR_SUCCESS || size == 0 {
    unsafe {
      let _ = RegCloseKey(hkey);
    };
    return Err("读取 MachineGuid 长度失败".into());
  }
  let mut buf = vec![0u8; size as usize];
  let read = unsafe {
    RegQueryValueExW(
      hkey,
      name,
      None,
      Some(&mut typ),
      Some(buf.as_mut_ptr()),
      Some(&mut size),
    )
  };
  unsafe {
    let _ = RegCloseKey(hkey);
  };
  if read != ERROR_SUCCESS {
    return Err("读取 MachineGuid 失败".into());
  }
  if typ != REG_SZ {
    return Err("MachineGuid 类型不是 REG_SZ".into());
  }
  let wide: Vec<u16> = buf
    .chunks_exact(2)
    .map(|c| u16::from_le_bytes([c[0], c[1]]))
    .take_while(|&c| c != 0)
    .collect();
  let s = std::ffi::OsString::from_wide(&wide)
    .to_string_lossy()
    .trim()
    .to_string();
  if s.is_empty() {
    return Err("MachineGuid 为空".into());
  }
  Ok(s)
}

#[cfg(not(any(target_os = "linux", target_os = "macos", target_os = "android", windows)))]
fn platform_machine_id() -> Result<String, String> {
  Err("当前平台不支持机器标识".into())
}

#[cfg(test)]
mod tests {
  use super::*;

  #[test]
  fn hashes_stable() {
    let a = device_id_from_machine_key("abc-machine");
    let b = device_id_from_machine_key("abc-machine\n");
    assert_eq!(a, b);
    assert!(a.starts_with("rt-"));
    assert_eq!(a.len(), 3 + 16);
    assert_ne!(a, device_id_from_machine_key("other"));
  }

  #[test]
  fn persist_machine_id_reuses_file() {
    let dir = std::env::temp_dir().join(format!("autoai-machine-id-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir).unwrap();
    let path = dir.join("machine-id");
    let first = persist_machine_id_at(&path).unwrap();
    let second = persist_machine_id_at(&path).unwrap();
    assert_eq!(first, second);
    assert!(!first.is_empty());
    let _ = std::fs::remove_dir_all(&dir);
  }
}
