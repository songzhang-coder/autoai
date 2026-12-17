//! 目标内文件系统：承接网关 runtime.fs.*，读写结果经控制面回传。
//! modTime 统一为 Unix 毫秒。
//! 大文件由网关按片下发：首片 runtime.fs.write，后续 runtime.fs.append。

use crate::Outbound;
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use serde_json::{json, Value};
use std::fs;
use std::io::Write;
use std::path::Path;
use std::time::UNIX_EPOCH;

/// 处理设备控制面下发的 fs RPC（read / write / append / stat / readdir）。
pub fn handle(out: &dyn Outbound, obj: &Value) {
  let typ = obj.get("type").and_then(|v| v.as_str()).unwrap_or("");
  let request_id = crate::str_field(obj, "requestId");
  let path = crate::str_field(obj, "path");
  let data = obj.get("data").and_then(|v| v.as_str()).unwrap_or("");
  let result = match typ {
    "runtime.fs.read" => read_file(&path),
    "runtime.fs.write" => write_file(&path, data, false),
    "runtime.fs.append" => write_file(&path, data, true),
    "runtime.fs.stat" => stat_path(&path),
    "runtime.fs.readdir" => read_dir(&path, obj.get("recurse").and_then(|v| v.as_bool()).unwrap_or(false)),
    "runtime.fs.remove" => remove_path(&path),
    "runtime.fs.mkdir" => make_dir(&path),
    _ => Err(FsError::from(format!("不支持的 fs 操作: {typ}"))),
  };
  let mut msg = json!({
    "type": "runtime.fs.result",
    "requestId": request_id,
  });
  let body = match result {
    Ok(body) => body,
    Err(err) if err.not_found => json!({"ok": false, "message": err.message, "code": "notFound"}),
    Err(err) => json!({"ok": false, "message": err.message}),
  };
  if let (Some(dst), Some(src)) = (msg.as_object_mut(), body.as_object()) {
    for (k, v) in src {
      dst.insert(k.clone(), v.clone());
    }
  }
  out.send(msg);
}

/// 文件元数据：大小、权限位、毫秒修改时间。
fn file_info(meta: &fs::Metadata, name: &str) -> Value {
  json!({
    "name": name,
    "size": meta.len(),
    "mode": mode_bits(meta),
    "modTime": mod_time_ms(meta),
    "isDir": meta.is_dir(),
  })
}

fn mod_time_ms(meta: &fs::Metadata) -> u64 {
  meta
    .modified()
    .ok()
    .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
    .map(|d| d.as_millis() as u64)
    .unwrap_or(0)
}

fn mode_bits(meta: &fs::Metadata) -> u32 {
  #[cfg(unix)]
  {
    use std::os::unix::fs::PermissionsExt;
    meta.permissions().mode()
  }
  #[cfg(not(unix))]
  {
    let _ = meta;
    0
  }
}

fn base_name(p: &Path) -> &str {
  p.file_name().and_then(|s| s.to_str()).unwrap_or("")
}

/// 文件操作失败：not_found 供网关还原成「不存在」语义。
struct FsError {
  message: String,
  not_found: bool,
}

impl From<String> for FsError {
  fn from(message: String) -> Self {
    Self { message, not_found: false }
  }
}

impl From<&str> for FsError {
  fn from(message: &str) -> Self {
    Self::from(message.to_string())
  }
}

/// 包装 IO 错误并带上操作说明。
fn io_err(op: &str) -> impl Fn(std::io::Error) -> FsError + '_ {
  move |e| FsError {
    message: format!("{op}: {e}"),
    not_found: e.kind() == std::io::ErrorKind::NotFound,
  }
}

fn require_path(path: &str) -> Result<&Path, FsError> {
  if path.is_empty() {
    return Err("path 不能为空".into());
  }
  Ok(Path::new(path))
}

fn read_file(path: &str) -> Result<Value, FsError> {
  let p = require_path(path)?;
  let bytes = fs::read(p).map_err(io_err("读文件失败"))?;
  let meta = fs::metadata(p).map_err(io_err("stat 失败"))?;
  Ok(json!({"ok": true, "data": B64.encode(bytes), "info": file_info(&meta, base_name(p))}))
}

fn write_file(path: &str, b64: &str, append: bool) -> Result<Value, FsError> {
  let p = require_path(path)?;
  let raw = B64.decode(b64).map_err(|e| FsError::from(format!("data 不是合法 base64: {e}")))?;
  if let Some(parent) = p.parent() {
    fs::create_dir_all(parent).map_err(io_err("创建目录失败"))?;
  }
  if append {
    let mut file = fs::OpenOptions::new()
      .create(true)
      .append(true)
      .open(p)
      .map_err(io_err("打开文件失败"))?;
    file.write_all(&raw).map_err(io_err("追加文件失败"))?;
    file.flush().map_err(io_err("刷新文件失败"))?;
  } else {
    fs::write(p, raw).map_err(io_err("写文件失败"))?;
  }
  let meta = fs::metadata(p).map_err(io_err("stat 失败"))?;
  Ok(json!({"ok": true, "info": file_info(&meta, base_name(p))}))
}

fn stat_path(path: &str) -> Result<Value, FsError> {
  let p = require_path(path)?;
  let meta = fs::metadata(p).map_err(io_err("stat 失败"))?;
  Ok(json!({"ok": true, "info": file_info(&meta, base_name(p))}))
}

fn read_dir(path: &str, recurse: bool) -> Result<Value, FsError> {
  let root = require_path(path)?;
  let mut entries: Vec<Value> = Vec::new();
  collect_dir(root, recurse, &mut entries)?;
  Ok(json!({"ok": true, "entries": entries}))
}

/// 列目录；recurse 时 name 为相对根的路径。
fn collect_dir(root: &Path, recurse: bool, out: &mut Vec<Value>) -> Result<(), FsError> {
  let mut stack = vec![root.to_path_buf()];
  while let Some(dir) = stack.pop() {
    let read = fs::read_dir(&dir).map_err(io_err("readdir 失败"))?;
    for ent in read {
      let ent = ent.map_err(io_err("readdir 项失败"))?;
      let meta = ent.metadata().map_err(io_err("metadata 失败"))?;
      let full = ent.path();
      let name = if recurse {
        full.strip_prefix(root).unwrap_or(&full).to_string_lossy().replace('\\', "/")
      } else {
        ent.file_name().to_string_lossy().to_string()
      };
      out.push(json!({
        "name": name,
        "isDir": meta.is_dir(),
        "size": meta.len(),
        "modTime": mod_time_ms(&meta),
      }));
      if recurse && meta.is_dir() {
        stack.push(full);
      }
    }
  }
  Ok(())
}

/// 删除文件或整个目录；路径本就不存在视为成功。
fn remove_path(path: &str) -> Result<Value, FsError> {
  let p = require_path(path)?;
  let meta = match fs::symlink_metadata(p) {
    Ok(meta) => meta,
    Err(e) if e.kind() == std::io::ErrorKind::NotFound => return Ok(json!({"ok": true})),
    Err(e) => return Err(io_err("stat 失败")(e)),
  };
  if meta.is_dir() {
    fs::remove_dir_all(p).map_err(io_err("删除目录失败"))?;
  } else {
    fs::remove_file(p).map_err(io_err("删除文件失败"))?;
  }
  Ok(json!({"ok": true}))
}

/// 递归创建目录。
fn make_dir(path: &str) -> Result<Value, FsError> {
  let p = require_path(path)?;
  fs::create_dir_all(p).map_err(io_err("创建目录失败"))?;
  Ok(json!({"ok": true}))
}
