//! 目标内文件搜索：承接网关 runtime.search.glob / grep，在目标本机遍历与匹配，结果行回推控制面。
//! 用 ripgrep 同源的 ignore / globset / grep 库实现，执行目标无需另装 rg。

use crate::Outbound;
use globset::{GlobBuilder, GlobMatcher};
use grep_regex::RegexMatcherBuilder;
use grep_searcher::sinks::Lossy;
use grep_searcher::{BinaryDetection, SearcherBuilder};
use ignore::overrides::OverrideBuilder;
use ignore::WalkBuilder;
use serde_json::{json, Value};
use std::path::Path;
use std::sync::Arc;
use std::thread;
use std::time::UNIX_EPOCH;

/// Glob 最多返回的路径数。
const GLOB_LIMIT: usize = 200;
/// Grep 单次最多收集的结果行，避免巨量命中撑爆报文。
const GREP_LINE_CAP: usize = 20_000;
/// Glob 遍历时跳过的目录名。
const GLOB_SKIP_DIRS: [&str; 3] = [".git", "node_modules", "vendor"];

/// 处理网关下发的搜索 RPC：在独立线程里完成后回推 runtime.search.result。
pub fn handle(out: Arc<dyn Outbound>, obj: &Value) {
  let typ = obj.get("type").and_then(|v| v.as_str()).unwrap_or("").to_string();
  let obj = obj.clone();
  thread::spawn(move || {
    let request_id = crate::str_field(&obj, "requestId");
    let result = match typ.as_str() {
      "runtime.search.glob" => glob(&obj),
      "runtime.search.grep" => grep(&obj),
      _ => return,
    };
    let msg = match result {
      Ok(lines) => json!({"type": "runtime.search.result", "requestId": request_id, "ok": true, "lines": lines}),
      Err(message) => json!({"type": "runtime.search.result", "requestId": request_id, "ok": false, "message": message}),
    };
    out.send(msg);
  });
}

/// 按 glob 模式找文件：模式不含 `/` 时匹配任意层级的文件名，否则匹配相对 root 的路径；
/// 跳过 .git / node_modules / vendor，按修改时间从新到旧，最多 200 条，返回相对 root 的路径。
fn glob(obj: &Value) -> Result<Vec<String>, String> {
  let root = crate::str_field(obj, "root");
  let pattern = crate::str_field(obj, "pattern");
  if root.is_empty() || pattern.is_empty() {
    return Err("root 与 pattern 不能为空".into());
  }
  let by_name = !pattern.contains('/');
  let matcher = compile_glob(&pattern)?;
  let root_path = Path::new(&root);
  let walker = WalkBuilder::new(root_path)
    .standard_filters(false)
    .filter_entry(|ent| {
      !(ent.depth() > 0
        && ent.file_type().map(|t| t.is_dir()).unwrap_or(false)
        && GLOB_SKIP_DIRS.iter().any(|d| ent.file_name() == *d))
    })
    .build();
  let mut hits: Vec<(u128, String)> = Vec::new();
  for ent in walker.flatten() {
    if !ent.file_type().map(|t| t.is_file()).unwrap_or(false) {
      continue;
    }
    let Ok(rel) = ent.path().strip_prefix(root_path) else {
      continue;
    };
    let rel = rel.to_string_lossy().replace('\\', "/");
    let matched = if by_name {
      matcher.is_match(ent.file_name())
    } else {
      matcher.is_match(&rel)
    };
    if !matched {
      continue;
    }
    let modified = ent
      .metadata()
      .ok()
      .and_then(|m| m.modified().ok())
      .and_then(|t| t.duration_since(UNIX_EPOCH).ok())
      .map(|d| d.as_nanos())
      .unwrap_or(0);
    hits.push((modified, rel));
  }
  hits.sort_by(|a, b| b.0.cmp(&a.0));
  Ok(hits.into_iter().take(GLOB_LIMIT).map(|(_, rel)| rel).collect())
}

/// `*` 不跨目录、`**` 跨任意层级的 glob 匹配器；文件名搜索大小写不敏感。
fn compile_glob(pattern: &str) -> Result<GlobMatcher, String> {
  GlobBuilder::new(pattern)
    .literal_separator(true)
    .case_insensitive(true)
    .build()
    .map(|g| g.compile_matcher())
    .map_err(|e| format!("非法 glob: {e}"))
}

/// 正则搜索文件内容（与 rg --hidden --glob !.git 同口径：含隐藏文件、遵循 .gitignore、跳过二进制）。
/// mode：files_with_matches 列文件；count 为 `路径:次数`；content 为 `路径:行号:内容`。limit > 0 时收集到该行数即停。
fn grep(obj: &Value) -> Result<Vec<String>, String> {
  let root = crate::str_field(obj, "root");
  let pattern = obj.get("pattern").and_then(|v| v.as_str()).unwrap_or("");
  if root.is_empty() || pattern.is_empty() {
    return Err("root 与 pattern 不能为空".into());
  }
  let mode = match crate::str_field(obj, "mode").as_str() {
    "" => "files_with_matches".to_string(),
    m => m.to_string(),
  };
  let insensitive = obj.get("insensitive").and_then(|v| v.as_bool()).unwrap_or(false);
  let limit = obj.get("limit").and_then(|v| v.as_u64()).unwrap_or(0) as usize;
  let cap = if limit > 0 { limit.min(GREP_LINE_CAP) } else { GREP_LINE_CAP };
  let matcher = RegexMatcherBuilder::new()
    .case_insensitive(insensitive)
    .build(pattern)
    .map_err(|e| format!("非法正则: {e}"))?;

  let root_path = Path::new(&root);
  let mut overrides = OverrideBuilder::new(root_path);
  overrides.add("!.git").map_err(|e| e.to_string())?;
  let glob = crate::str_field(obj, "glob");
  if !glob.is_empty() {
    overrides.add(&glob).map_err(|e| format!("非法 glob: {e}"))?;
  }
  let walker = WalkBuilder::new(root_path)
    .hidden(false)
    .overrides(overrides.build().map_err(|e| e.to_string())?)
    .build();
  let mut searcher = SearcherBuilder::new()
    .line_number(true)
    .binary_detection(BinaryDetection::quit(b'\x00'))
    .build();

  let mut lines: Vec<String> = Vec::new();
  for ent in walker.flatten() {
    if lines.len() >= cap {
      break;
    }
    if !ent.file_type().map(|t| t.is_file()).unwrap_or(false) {
      continue;
    }
    let display = ent.path().to_string_lossy().to_string();
    let mut count = 0usize;
    let mut content: Vec<String> = Vec::new();
    let room = cap - lines.len();
    let want_content = mode == "content";
    let first_only = mode == "files_with_matches";
    let searched = searcher.search_path(
      &matcher,
      ent.path(),
      Lossy(|line_no, text| {
        count += 1;
        if want_content {
          content.push(format!("{display}:{line_no}:{}", text.trim_end_matches(['\r', '\n'])));
          return Ok(content.len() < room);
        }
        Ok(!first_only)
      }),
    );
    if searched.is_err() || count == 0 {
      continue;
    }
    match mode.as_str() {
      "content" => lines.extend(content),
      "count" => lines.push(format!("{display}:{count}")),
      _ => lines.push(display),
    }
  }
  lines.truncate(cap);
  Ok(lines)
}
