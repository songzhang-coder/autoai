//! rc/2 远控：设备端会话层。网关下发 `runtime.rc.open {sid, path}` 后由宿主（无头运行时 / 桌面客户端）
//! 拨入数据通道，本模块负责协议编解码、帧扇出与流控、输入注入、剪贴板同步。
//! AI 截图/键鼠走 `runtime.computer.action`，经 [`RcHost`] 直接调 Backend，与人机共用同一套原语。
//! 平台差异全部收敛在 [`Backend`]。
//!
//! 数据通道帧格式：
//! - 文本帧：JSON 控制消息（hello / start / config / stop / ack / pointer / key / text / clipboard / error）。
//! - 二进制帧：`[kind u8][display u8][seq u32 BE][ts_ms u32 BE][flags u8][payload]`；kind 1 = JPEG，kind 2 = H.264 Annex-B。

pub mod h264;
pub mod image;
mod live;
#[cfg(feature = "headless")]
mod webrtc_sess;
#[cfg(target_os = "android")]
pub mod android;
#[cfg(target_os = "macos")]
pub mod macos;
#[cfg(windows)]
mod windows_dxgi;
#[cfg(windows)]
pub mod windows;
#[cfg(feature = "x11")]
pub mod x11;

use crate::Outbound;
use serde_json::{json, Value};
use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, AtomicU32, AtomicU64, AtomicU8, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, Weak};
use std::time::{Duration, Instant};

pub const PROTOCOL_VERSION: u32 = 2;
pub const FRAME_KIND_JPEG: u8 = 1;
pub const FRAME_KIND_H264: u8 = 2;
const MAX_IN_FLIGHT: u32 = 4;
const CLIPBOARD_POLL: Duration = Duration::from_millis(600);
/// fps/maxEdge 连续同向两窗后再重启采集，避免 SCStream 抖动重建。
const ADAPT_RESTART_CONFIRM: u32 = 2;

/// 取锁；先前线程 panic 毒化后仍继续，避免远控整段停死。
fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
  m.lock().unwrap_or_else(|e| e.into_inner())
}

/// 一块显示器。
#[derive(Clone, Debug)]
pub struct DisplayInfo {
  pub id: u32,
  pub width: u32,
  pub height: u32,
  pub scale: f64,
  pub primary: bool,
}

/// 推流参数。
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct StreamCfg {
  pub display: u32,
  pub max_edge: u32,
  pub fps: u32,
}

impl Default for StreamCfg {
  fn default() -> Self {
    Self { display: 0, max_edge: 1600, fps: 12 }
  }
}

/// 编码好的一帧；`rgb` 有值时人机推流可走 H.264。
pub struct Frame {
  pub jpeg: Vec<u8>,
  pub width: u32,
  pub height: u32,
  /// RGB888，与 width×height 对应；H.264 推流用。
  pub rgb: Option<Vec<u8>>,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Button {
  Left,
  Right,
  Middle,
}

/// 后端错误：code 取 `permission_denied` / `unsupported` / `capture_failed` / `input_failed` / `no_projection`。
#[derive(Debug, Clone)]
pub struct RcError {
  pub code: &'static str,
  pub message: String,
}

impl RcError {
  pub fn new(code: &'static str, message: impl Into<String>) -> Self {
    Self { code, message: message.into() }
  }
  pub fn unsupported(message: impl Into<String>) -> Self {
    Self::new("unsupported", message)
  }
  pub fn permission(message: impl Into<String>) -> Self {
    Self::new("permission_denied", message)
  }
  pub fn capture(message: impl Into<String>) -> Self {
    Self::new("capture_failed", message)
  }
  pub fn input(message: impl Into<String>) -> Self {
    Self::new("input_failed", message)
  }
}

/// 平台后端：采集、注入、剪贴板。坐标一律为所选显示器上的 0..1 归一化值。
pub trait Backend: Send + Sync + 'static {
  fn os(&self) -> &'static str;
  fn displays(&self) -> Vec<DisplayInfo>;
  /// 开始按 cfg 采集；每帧前调用 `sink.ready()`，就绪时编码并 `sink.push`。重复调用时以新参数重启。
  fn start(&self, cfg: StreamCfg, sink: FrameSink) -> Result<(), RcError>;
  fn stop(&self);
  fn snapshot(&self, display: u32, max_edge: u32) -> Result<Frame, RcError>;
  fn pointer_move(&self, display: u32, nx: f64, ny: f64) -> Result<(), RcError>;
  fn button(&self, button: Button, down: bool) -> Result<(), RcError>;
  /// 滚轮格数：dy 正数向下，dx 正数向右。
  fn wheel(&self, dx: i32, dy: i32) -> Result<(), RcError>;
  /// code 为 `KeyboardEvent.code`（如 KeyA、Enter、ControlLeft）。
  fn key(&self, code: &str, down: bool) -> Result<(), RcError>;
  fn text(&self, text: &str) -> Result<(), RcError>;
  fn clipboard_get(&self) -> Result<String, RcError>;
  fn clipboard_set(&self, text: &str) -> Result<(), RcError>;
  /// 调整虚拟显示器大小（云桌 Xvfb + xrandr）；物理屏默认忽略。
  fn set_display_size(&self, _width: u32, _height: u32) -> Result<(), RcError> {
    Ok(())
  }
  /// hello.caps.input：缺工具时如实缩小（默认 pointer/key/text）。
  fn input_caps(&self) -> Vec<&'static str> {
    vec!["pointer", "key", "text"]
  }
  /// hello.caps.clipboard：缺工具时如实缩小（默认 text）。
  fn clipboard_caps(&self) -> Vec<&'static str> {
    vec!["text"]
  }
}

/// 已建立的数据通道写端。
pub trait RcTransport: Send + Sync + 'static {
  fn send_text(&self, text: String) -> bool;
  fn send_binary(&self, data: Vec<u8>) -> bool;
  fn close(&self);
}

/// 宿主负责拨入数据通道：连上后 `conn.attach(transport)`，收到文本帧调用 `conn.on_text`，断开调用 `conn.closed()`。
pub trait RcDialer: Send + Sync + 'static {
  fn dial(&self, path: String, conn: RcConn);
}

struct Viewer {
  transport: Arc<dyn RcTransport>,
  streaming: AtomicBool,
  cfg: Mutex<StreamCfg>,
  seq: AtomicU32,
  acked: AtomicU32,
}

impl Viewer {
  fn in_flight(&self) -> u32 {
    self.seq.load(Ordering::Relaxed).wrapping_sub(self.acked.load(Ordering::Relaxed))
  }
  fn send(&self, v: Value) {
    let _ = self.transport.send_text(v.to_string());
  }
}

struct Inner {
  backend: Arc<dyn Backend>,
  dialer: Arc<dyn RcDialer>,
  viewers: Mutex<HashMap<u64, Arc<Viewer>>>,
  next_id: AtomicU64,
  buttons: AtomicU32,
  quality: AtomicU8,
  target_quality: AtomicU8,
  /// 流控自适应：在途积压时 quality → fps → maxEdge 逐级降，ack 及时后逐级回升。
  fps: AtomicU32,
  target_fps: AtomicU32,
  max_edge: AtomicU32,
  target_max_edge: AtomicU32,
  skipped: AtomicU32,
  pushed: AtomicU32,
  /// >0 表示连续要求降档重启的评估窗数；回升同理用负向计数。
  adapt_restart_streak: AtomicU32,
  adapt_boost_streak: AtomicU32,
  active_cfg: Mutex<Option<StreamCfg>>,
  clip_last: Mutex<String>,
  clip_running: AtomicBool,
  epoch: Instant,
  /// ComputerGetState 截图像素平面，供 click x,y 换算到显示器。
  shot_space_w: AtomicU32,
  shot_space_h: AtomicU32,
  /// 人机推流 codec：jpeg | h264（协商结果）。
  stream_codec: Mutex<String>,
  h264: h264::H264Enc,
  /// 下一帧强制 IDR（解码失败或切 codec 时）。
  h264_want_idr: AtomicBool,
  /// 最近一次人操作的设备单调时钟（毫秒）。live.act 的 frameTs 早于它则丢弃。
  preempt_ms: AtomicU64,
  live_gen: AtomicU64,
  live_cfg: Mutex<live::LiveCfg>,
  live_run: Mutex<Option<live::LiveRun>>,
  #[cfg(feature = "headless")]
  webrtc: Arc<webrtc_sess::WebrtcHub>,
}

/// 设备端远控宿主：持有后端与拨号器，管理全部数据通道。
#[derive(Clone)]
pub struct RcHost {
  inner: Arc<Inner>,
}

/// 一条数据通道的句柄，交给 [`RcDialer`] 回调。
#[derive(Clone)]
pub struct RcConn {
  inner: Arc<Inner>,
  id: u64,
  /// 非 0 表示模型活会话通道，不登记为人机 Viewer。
  live_gen: u64,
}

/// 帧出口：后端采集线程据此判断是否需要采集、并把帧扇出给各远控页。
#[derive(Clone)]
pub struct FrameSink {
  inner: Weak<Inner>,
}

impl FrameSink {
  /// 当前 JPEG 质量（随流控自适应）。
  pub fn quality(&self) -> u8 {
    self.inner.upgrade().map(|i| i.quality.load(Ordering::Relaxed)).unwrap_or(70)
  }

  /// 当前目标帧率（随流控自适应；轮询采集端每帧读取）。
  pub fn fps(&self) -> u32 {
    self.inner.upgrade().map(|i| i.fps.load(Ordering::Relaxed).max(1)).unwrap_or(12)
  }

  /// 当前最长边（随流控自适应）。
  pub fn max_edge(&self) -> u32 {
    self.inner.upgrade().map(|i| i.max_edge.load(Ordering::Relaxed).max(320)).unwrap_or(1600)
  }

  /// WebRTC 未 Connected 前采 JPEG 垫帧；Connected 后只走 H.264。
  pub fn want_jpeg(&self) -> bool {
    #[cfg(feature = "headless")]
    {
      if !webrtc_enabled() {
        return true;
      }
      return self
        .inner
        .upgrade()
        .map(|i| !i.webrtc.media_ready())
        .unwrap_or(true);
    }
    #[cfg(not(feature = "headless"))]
    {
      true
    }
  }

  /// 是否至少有一个远控页可以接收下一帧。
  pub fn ready(&self) -> bool {
    let Some(inner) = self.inner.upgrade() else { return false };
    let viewers = lock(&inner.viewers);
    #[cfg(feature = "headless")]
    {
      if webrtc_enabled() && inner.webrtc.media_ready() {
        return viewers.values().any(|v| v.streaming.load(Ordering::Relaxed));
      }
    }
    viewers
      .values()
      .any(|v| v.streaming.load(Ordering::Relaxed) && v.in_flight() < MAX_IN_FLIGHT)
  }

  /// 后端仍需继续采集（有远控页在看）。
  pub fn alive(&self) -> bool {
    let Some(inner) = self.inner.upgrade() else { return false };
    let viewers = lock(&inner.viewers);
    viewers.values().any(|v| v.streaming.load(Ordering::Relaxed))
  }

  pub fn push(&self, frame: Frame) {
    let Some(inner) = self.inner.upgrade() else { return };
    let fps = inner.fps.load(Ordering::Relaxed).max(1);
    let q = inner.quality.load(Ordering::Relaxed);

    #[cfg(feature = "headless")]
    {
      // 正路径：WebRTC Connected 后只推 H.264；未连通时落到下方 JPEG 垫帧。
      if webrtc_enabled() && inner.webrtc.active() {
        if let Some(rgb) = frame.rgb.as_ref() {
          if inner.h264_want_idr.swap(false, Ordering::Relaxed) {
            inner.h264.request_idr();
          }
          let br = h264::bitrate_for(q, frame.width, frame.height, fps);
          match inner.h264.encode(rgb, frame.width, frame.height, br) {
            Ok((nal, key)) => {
              inner.webrtc.push_h264(&nal, Duration::from_millis(1000 / fps as u64));
              let n = inner.pushed.fetch_add(1, Ordering::Relaxed).wrapping_add(1);
              if n > 0 && n % 60 == 0 {
                eprintln!(
                  "autoai-runtime: rc stats link=webrtc {}x{} q={} fps={} key={}",
                  frame.width, frame.height, q, fps, key as u8
                );
              }
            }
            Err(e) => eprintln!("autoai-runtime: h264 encode: {e}"),
          }
        }
        if inner.webrtc.media_ready() {
          inner.adapt_stream();
          return;
        }
      }
    }

    let list: Vec<Arc<Viewer>> = lock(&inner.viewers).values().cloned().collect();
    let ts = inner.epoch.elapsed().as_millis() as u32;
    let jpeg = if !frame.jpeg.is_empty() {
      frame.jpeg.clone()
    } else if let Some(rgb) = frame.rgb.as_ref() {
      match image::encode_jpeg(rgb, frame.width, frame.height, q) {
        Ok(j) => j,
        Err(_) => return,
      }
    } else {
      return;
    };
    for v in list {
      if !v.streaming.load(Ordering::Relaxed) {
        continue;
      }
      if v.in_flight() >= MAX_IN_FLIGHT {
        inner.skipped.fetch_add(1, Ordering::Relaxed);
        continue;
      }
      let display = lock(&v.cfg).display as u8;
      let seq = v.seq.fetch_add(1, Ordering::Relaxed).wrapping_add(1);
      let mut buf = Vec::with_capacity(11 + jpeg.len());
      buf.push(FRAME_KIND_JPEG);
      buf.push(display);
      buf.extend_from_slice(&seq.to_be_bytes());
      buf.extend_from_slice(&ts.to_be_bytes());
      buf.push(1u8);
      buf.extend_from_slice(&jpeg);
      v.transport.send_binary(buf);
    }
    let n = inner.pushed.fetch_add(1, Ordering::Relaxed).wrapping_add(1);
    if n > 0 && n % 60 == 0 {
      eprintln!(
        "autoai-runtime: rc stats link=jpeg {}x{} q={} fps={}",
        frame.width, frame.height, q, fps
      );
    }
    inner.adapt_stream();
  }
}

/// 裸机 Linux runtime 开 WebRTC；Docker 云桌（`/.dockerenv` 或 `AUTOAI_RC_WEBRTC=0`）走 JPEG。
fn webrtc_enabled() -> bool {
  if let Ok(v) = std::env::var("AUTOAI_RC_WEBRTC") {
    let v = v.trim().to_ascii_lowercase();
    if v.is_empty() {
      // fall through
    } else if matches!(v.as_str(), "0" | "false" | "no" | "off") {
      return false;
    } else if matches!(v.as_str(), "1" | "true" | "yes" | "on") {
      return true;
    }
  }
  !std::path::Path::new("/.dockerenv").exists()
}

impl RcHost {
  pub fn new(backend: Arc<dyn Backend>, dialer: Arc<dyn RcDialer>) -> Self {
    Self {
      inner: Arc::new(Inner {
        backend,
        dialer,
        viewers: Mutex::new(HashMap::new()),
        next_id: AtomicU64::new(1),
        buttons: AtomicU32::new(0),
        quality: AtomicU8::new(70),
        target_quality: AtomicU8::new(70),
        fps: AtomicU32::new(12),
        target_fps: AtomicU32::new(12),
        max_edge: AtomicU32::new(1600),
        target_max_edge: AtomicU32::new(1600),
        skipped: AtomicU32::new(0),
        pushed: AtomicU32::new(0),
        adapt_restart_streak: AtomicU32::new(0),
        adapt_boost_streak: AtomicU32::new(0),
        active_cfg: Mutex::new(None),
        clip_last: Mutex::new(String::new()),
        clip_running: AtomicBool::new(false),
        epoch: Instant::now(),
        shot_space_w: AtomicU32::new(0),
        shot_space_h: AtomicU32::new(0),
        stream_codec: Mutex::new("jpeg".into()),
        h264: h264::H264Enc::new(),
        h264_want_idr: AtomicBool::new(false),
        preempt_ms: AtomicU64::new(0),
        live_gen: AtomicU64::new(0),
        live_cfg: Mutex::new(live::LiveCfg::default()),
        live_run: Mutex::new(None),
        #[cfg(feature = "headless")]
        webrtc: Arc::new(webrtc_sess::WebrtcHub::new()),
      }),
    }
  }

  pub fn backend(&self) -> Arc<dyn Backend> {
    self.inner.backend.clone()
  }

  /// 截一帧（供 Computer* 与人远控共用同一 Backend）。
  pub fn snapshot_frame(&self, display: u32, max_edge: u32) -> Result<Frame, RcError> {
    self.inner.backend.snapshot(display, max_edge)
  }

  /// 按像素坐标注入一组输入事件（coord=pixel；未给 space 时用显示器原始分辨率）。
  pub fn inject_pixel_events(&self, display: u32, events: Vec<Value>) -> Result<(), RcError> {
    self.inner.apply_rpc_input(&json!({
      "display": display,
      "coord": "pixel",
      "events": events,
    }))
  }

  /// 记下 ComputerGetState 截图的像素平面，后续 click x,y 按这张图换算。
  pub fn remember_shot_space(&self, w: u32, h: u32) {
    self.inner.shot_space_w.store(w, Ordering::Relaxed);
    self.inner.shot_space_h.store(h, Ordering::Relaxed);
  }

  /// 按最近一次 Computer 截图的像素坐标注入（与 GetState 给模型看的那张图同一平面）。
  pub fn inject_shot_events(&self, display: u32, events: Vec<Value>) -> Result<(), RcError> {
    let w = self.inner.shot_space_w.load(Ordering::Relaxed);
    let h = self.inner.shot_space_h.load(Ordering::Relaxed);
    let mut msg = json!({
      "display": display,
      "coord": "pixel",
      "events": events,
    });
    if w > 0 && h > 0 {
      msg["spaceW"] = json!(w);
      msg["spaceH"] = json!(h);
    }
    self.inner.apply_rpc_input(&msg)
  }

  /// 处理控制连接上的 runtime.rc.*；属于远控时返回 true。
  pub fn handle(&self, _out: Arc<dyn Outbound>, obj: &Value) -> bool {
    let typ = obj.get("type").and_then(|v| v.as_str()).unwrap_or("");
    match typ {
      "runtime.rc.open" => {
        let path = crate::str_field(obj, "path");
        if path.is_empty() {
          return true;
        }
        let id = self.inner.next_id.fetch_add(1, Ordering::Relaxed);
        self.inner.dialer.dial(path, RcConn { inner: self.inner.clone(), id, live_gen: 0 });
        true
      }
      _ => false,
    }
  }

  /// 控制连接断开：关闭全部数据通道。
  pub fn close_all(&self) {
    let list: Vec<Arc<Viewer>> = lock(&self.inner.viewers).drain().map(|(_, v)| v).collect();
    for v in list {
      v.transport.close();
    }
    self.inner.backend.stop();
    *lock(&self.inner.active_cfg) = None;
    self.inner.stop_live();
  }
}

impl RcConn {
  /// 数据通道已连上：登记并发送 hello。
  pub fn attach(&self, transport: Arc<dyn RcTransport>) {
    if self.live_gen != 0 {
      self.inner.attach_live(self.live_gen, transport);
      return;
    }
    let viewer = Arc::new(Viewer {
      transport,
      streaming: AtomicBool::new(false),
      cfg: Mutex::new(StreamCfg::default()),
      seq: AtomicU32::new(0),
      acked: AtomicU32::new(0),
    });
    lock(&self.inner.viewers).insert(self.id, viewer.clone());
    let displays: Vec<Value> = self
      .inner
      .backend
      .displays()
      .iter()
      .map(|d| json!({ "id": d.id, "w": d.width, "h": d.height, "scale": d.scale, "primary": d.primary }))
      .collect();
    viewer.send(json!({
      "type": "hello",
      "v": PROTOCOL_VERSION,
      "os": self.inner.backend.os(),
      "displays": displays,
      "caps": {
        "video": ["jpeg", "h264"],
        "input": self.inner.backend.input_caps(),
        "clipboard": self.inner.backend.clipboard_caps(),
        "webrtc": cfg!(feature = "headless") && webrtc_enabled(),
      },
    }));
    Inner::ensure_clipboard_watch(&self.inner);
  }

  pub fn on_text(&self, text: &str) {
    let Ok(obj) = serde_json::from_str::<Value>(text) else { return };
    let viewer = match lock(&self.inner.viewers).get(&self.id) {
      Some(v) => v.clone(),
      None => return,
    };
    if let Err(e) = self.inner.on_viewer_message(&viewer, &obj) {
      viewer.send(json!({ "type": "error", "code": e.code, "message": e.message }));
    }
  }

  pub fn closed(&self) {
    if self.live_gen != 0 {
      self.inner.detach_live(self.live_gen);
      return;
    }
    let removed = lock(&self.inner.viewers).remove(&self.id);
    if removed.is_some() {
      // 通道断开时若仍记着按下，下一次会话的 click 边沿会被吃掉。
      if lock(&self.inner.viewers).is_empty() {
        self.inner.reset_buttons();
      }
      self.inner.reconcile_stream();
    }
  }
}

fn num(obj: &Value, key: &str) -> Option<f64> {
  obj.get(key).and_then(|v| v.as_f64())
}

impl Inner {
  fn on_viewer_message(self: &Arc<Self>, viewer: &Arc<Viewer>, obj: &Value) -> Result<(), RcError> {
    let typ = obj.get("type").and_then(|v| v.as_str()).unwrap_or("");
    match typ {
      "start" | "config" => {
        // 新开流时清掉残留按键掩码，避免重连后偶现「点了没按下」。
        if typ == "start" {
          self.reset_buttons();
        }
        let mut cfg = *lock(&viewer.cfg);
        if let Some(d) = num(obj, "display") {
          cfg.display = d as u32;
        }
        if let Some(m) = num(obj, "maxEdge") {
          cfg.max_edge = (m as u32).clamp(320, 3840);
          self.target_max_edge.store(cfg.max_edge, Ordering::Relaxed);
          self.max_edge.store(cfg.max_edge, Ordering::Relaxed);
        }
        // 云桌：按宽高改虚拟屏；成功后采集按新尺寸，maxEdge 提到长边以免再被压小。
        if let (Some(w), Some(h)) = (num(obj, "width"), num(obj, "height")) {
          let w = (w as u32).clamp(640, 3840);
          let h = (h as u32).clamp(480, 2160);
          if let Err(e) = self.backend.set_display_size(w, h) {
            eprintln!("autoai-runtime: rc set_display_size {}x{}: {} ({})", w, h, e.message, e.code);
          } else {
            let edge = w.max(h).max(cfg.max_edge);
            cfg.max_edge = edge;
            self.target_max_edge.store(edge, Ordering::Relaxed);
            self.max_edge.store(edge, Ordering::Relaxed);
          }
        }
        if let Some(f) = num(obj, "fps") {
          cfg.fps = (f as u32).clamp(1, 60);
          self.target_fps.store(cfg.fps, Ordering::Relaxed);
          self.fps.store(cfg.fps, Ordering::Relaxed);
        }
        if let Some(q) = num(obj, "quality") {
          let q = (q as u8).clamp(30, 95);
          self.target_quality.store(q, Ordering::Relaxed);
          self.quality.store(q, Ordering::Relaxed);
        }
        if let Some(c) = obj.get("codec").and_then(|v| v.as_str()) {
          let next = if c == "h264" { "h264" } else { "jpeg" };
          let prev = lock(&self.stream_codec).clone();
          if prev != next {
            *lock(&self.stream_codec) = next.into();
            self.h264.reset();
            self.h264_want_idr.store(true, Ordering::Relaxed);
          }
        }
        *lock(&viewer.cfg) = cfg;
        if typ == "start" {
          viewer.streaming.store(true, Ordering::Relaxed);
          viewer.acked.store(viewer.seq.load(Ordering::Relaxed), Ordering::Relaxed);
        }
        eprintln!(
          "autoai-runtime: rc {} q={} fps={} maxEdge={}",
          typ,
          self.quality.load(Ordering::Relaxed),
          self.fps.load(Ordering::Relaxed),
          self.max_edge.load(Ordering::Relaxed),
        );
        // start/config 都强制重建采集，分辨率与帧率立刻按新参数生效。
        *lock(&self.active_cfg) = None;
        self.reconcile_stream_checked()
      }
      "idr" => {
        self.h264_want_idr.store(true, Ordering::Relaxed);
        self.h264.request_idr();
        Ok(())
      }
      // 浏览器测 RTT：原样回 t，走 WS 或 DataChannel（DC 在 webrtc_sess 内就地回）。
      "ping" => {
        let t = obj.get("t").cloned().unwrap_or(Value::Null);
        let _ = viewer
          .transport
          .send_text(json!({ "type": "pong", "t": t }).to_string());
        Ok(())
      }
      "stats" => {
        // 浏览器用周期性 stats 反馈；暂作 ack 节奏参考，不改码率曲线。
        Ok(())
      }
      "webrtc-offer" => {
        #[cfg(feature = "headless")]
        {
          if !webrtc_enabled() {
            return Ok(());
          }
          let sdp = obj.get("sdp").and_then(|v| v.as_str()).unwrap_or("").to_string();
          if sdp.is_empty() {
            return Ok(());
          }
          let ice = obj
            .get("iceServers")
            .and_then(|v| v.as_array())
            .cloned()
            .unwrap_or_default();
          let transport = Arc::clone(&viewer.transport);
          let viewer_dc = Arc::clone(viewer);
          let inner = Arc::clone(self);
          let on_input: Arc<dyn Fn(String) + Send + Sync> = Arc::new(move |text: String| {
            if let Ok(obj) = serde_json::from_str::<Value>(&text) {
              let _ = inner.on_viewer_message(&viewer_dc, &obj);
            }
          });
          self.webrtc.handle_offer(transport, sdp, ice, on_input);
        }
        Ok(())
      }
      "webrtc-ice" => {
        #[cfg(feature = "headless")]
        if let Some(c) = obj.get("candidate") {
          self.webrtc.add_ice(c);
        }
        Ok(())
      }
      "webrtc-stop" => {
        #[cfg(feature = "headless")]
        self.webrtc.close();
        Ok(())
      }
      "stop" => {
        viewer.streaming.store(false, Ordering::Relaxed);
        self.reconcile_stream();
        Ok(())
      }
      "ack" => {
        if let Some(seq) = num(obj, "seq") {
          viewer.acked.store(seq as u32, Ordering::Relaxed);
        }
        Ok(())
      }
      "pointer" => {
        self.note_human_input();
        let display = lock(&viewer.cfg).display;
        self.apply_pointer(display, obj, None)
      }
      "key" => {
        self.note_human_input();
        let code = crate::str_field(obj, "code");
        if code.is_empty() {
          return Ok(());
        }
        let down = obj.get("down").and_then(|v| v.as_bool()).unwrap_or(false);
        self.backend.key(&code, down)
      }
      "text" => {
        self.note_human_input();
        let text = obj.get("text").and_then(|v| v.as_str()).unwrap_or("");
        if text.is_empty() {
          return Ok(());
        }
        self.backend.text(text)
      }
      "clipboard" => {
        let text = obj.get("text").and_then(|v| v.as_str()).unwrap_or("").to_string();
        *lock(&self.clip_last) = text.clone();
        self.backend.clipboard_set(&text)
      }
      _ => Ok(()),
    }
  }

  fn reset_buttons(&self) {
    let prev = self.buttons.swap(0, Ordering::Relaxed);
    if prev == 0 {
      return;
    }
    for (mask, btn) in [(1u32, Button::Left), (2, Button::Right), (4, Button::Middle)] {
      if prev & mask != 0 {
        let _ = self.backend.button(btn, false);
      }
    }
  }

  /// pointer：x/y 缺省表示不移动；buttons 与上次按键位掩码做差，发出按下/抬起；wheelX/wheelY 为格数。
  /// pixel 为 Some((w,h)) 时 x/y 是该像素平面上的坐标。
  fn apply_pointer(&self, display: u32, obj: &Value, pixel: Option<(f64, f64)>) -> Result<(), RcError> {
    if let (Some(x), Some(y)) = (num(obj, "x"), num(obj, "y")) {
      let (nx, ny) = match pixel {
        Some((w, h)) if w > 0.0 && h > 0.0 => (x / w, y / h),
        _ => (x, y),
      };
      self.backend.pointer_move(display, nx.clamp(0.0, 1.0), ny.clamp(0.0, 1.0))?;
    }
    if let Some(b) = num(obj, "buttons") {
      let next = b as u32;
      let prev = self.buttons.swap(next, Ordering::Relaxed);
      for (mask, btn) in [(1u32, Button::Left), (2, Button::Right), (4, Button::Middle)] {
        let was = prev & mask != 0;
        let now = next & mask != 0;
        if was != now {
          self.backend.button(btn, now)?;
        }
      }
    }
    let wx = num(obj, "wheelX").unwrap_or(0.0).round() as i32;
    let wy = num(obj, "wheelY").unwrap_or(0.0).round() as i32;
    if wx != 0 || wy != 0 {
      self.backend.wheel(wx, wy)?;
    }
    Ok(())
  }

  fn apply_rpc_input(&self, obj: &Value) -> Result<(), RcError> {
    let display = obj.get("display").and_then(|v| v.as_u64()).unwrap_or(0) as u32;
    let pixel = if obj.get("coord").and_then(|v| v.as_str()) == Some("pixel") {
      match (num(obj, "spaceW"), num(obj, "spaceH")) {
        (Some(w), Some(h)) if w > 0.0 && h > 0.0 => Some((w, h)),
        _ => {
          let d = self.backend.displays().into_iter().find(|d| d.id == display);
          let d = d.ok_or_else(|| RcError::input(format!("显示器 {display} 不存在")))?;
          Some((d.width as f64, d.height as f64))
        }
      }
    } else {
      None
    };
    let events = obj.get("events").and_then(|v| v.as_array()).cloned().unwrap_or_default();
    for ev in &events {
      match ev.get("type").and_then(|v| v.as_str()).unwrap_or("") {
        "pointer" => self.apply_pointer(display, ev, pixel)?,
        "key" => {
          let code = crate::str_field(ev, "code");
          let down = ev.get("down").and_then(|v| v.as_bool()).unwrap_or(false);
          self.backend.key(&code, down)?;
        }
        "text" => {
          let text = ev.get("text").and_then(|v| v.as_str()).unwrap_or("");
          if !text.is_empty() {
            self.backend.text(text)?;
          }
        }
        _ => {}
      }
      std::thread::sleep(Duration::from_millis(12));
    }
    Ok(())
  }

  fn wanted_cfg(&self) -> Option<StreamCfg> {
    let viewers = lock(&self.viewers);
    let mut out: Option<StreamCfg> = None;
    for v in viewers.values() {
      if !v.streaming.load(Ordering::Relaxed) {
        continue;
      }
      let c = *lock(&v.cfg);
      out = Some(match out {
        None => c,
        Some(o) => StreamCfg { display: o.display, max_edge: o.max_edge.max(c.max_edge), fps: o.fps.max(c.fps) },
      });
    }
    out.map(|c| StreamCfg {
      display: c.display,
      max_edge: self.max_edge.load(Ordering::Relaxed).min(c.max_edge).max(320),
      fps: self.fps.load(Ordering::Relaxed).min(c.fps).max(1),
    })
  }

  fn reconcile_stream_checked(self: &Arc<Self>) -> Result<(), RcError> {
    let want = self.wanted_cfg();
    if *lock(&self.active_cfg) == want {
      return Ok(());
    }
    // start/stop 会 join 采集线程；持锁调用会在采集线程里自 join。
    match want {
      None => {
        self.backend.stop();
        *lock(&self.active_cfg) = None;
        Ok(())
      }
      Some(cfg) => {
        let sink = FrameSink { inner: Arc::downgrade(self) };
        match self.backend.start(cfg, sink) {
          Ok(()) => {
            *lock(&self.active_cfg) = Some(cfg);
            Ok(())
          }
          Err(e) => {
            *lock(&self.active_cfg) = None;
            Err(e)
          }
        }
      }
    }
  }

  fn reconcile_stream(self: &Arc<Self>) {
    if let Err(e) = self.reconcile_stream_checked() {
      self.broadcast(json!({ "type": "error", "code": e.code, "message": e.message }));
    }
  }

  fn broadcast(&self, v: Value) {
    let list: Vec<Arc<Viewer>> = lock(&self.viewers).values().cloned().collect();
    for viewer in list {
      viewer.send(v.clone());
    }
  }

  /// 每 30 帧评估一次：积压时 quality → fps → maxEdge 降级；空闲时反向回升。
  /// fps/maxEdge 需连续两窗同向才重启采集，避免 Mac SCStream 抖动重建。
  fn adapt_stream(self: &Arc<Self>) {
    let n = self.pushed.fetch_add(1, Ordering::Relaxed) + 1;
    if n % 30 != 0 {
      return;
    }
    let skipped = self.skipped.swap(0, Ordering::Relaxed);
    let mut want_restart = false;
    let mut want_boost = false;
    if skipped > 10 {
      self.adapt_boost_streak.store(0, Ordering::Relaxed);
      let q = self.quality.load(Ordering::Relaxed);
      if q > 35 {
        self.quality.store(q.saturating_sub(10).max(35), Ordering::Relaxed);
        self.adapt_restart_streak.store(0, Ordering::Relaxed);
      } else {
        let fps = self.fps.load(Ordering::Relaxed);
        if fps > 4 {
          self.fps.store((fps - 2).max(4), Ordering::Relaxed);
          want_restart = true;
        } else {
          let edge = self.max_edge.load(Ordering::Relaxed);
          if edge > 640 {
            self.max_edge.store((edge.saturating_sub(160)).max(640), Ordering::Relaxed);
            want_restart = true;
          }
        }
      }
    } else if skipped == 0 {
      self.adapt_restart_streak.store(0, Ordering::Relaxed);
      let q = self.quality.load(Ordering::Relaxed);
      let tq = self.target_quality.load(Ordering::Relaxed);
      if q < tq {
        self.quality.store((q + 5).min(tq), Ordering::Relaxed);
        self.adapt_boost_streak.store(0, Ordering::Relaxed);
      } else {
        let fps = self.fps.load(Ordering::Relaxed);
        let tf = self.target_fps.load(Ordering::Relaxed);
        if fps < tf {
          self.fps.store((fps + 1).min(tf), Ordering::Relaxed);
          want_boost = true;
        } else {
          let edge = self.max_edge.load(Ordering::Relaxed);
          let te = self.target_max_edge.load(Ordering::Relaxed);
          if edge < te {
            self.max_edge.store((edge + 160).min(te), Ordering::Relaxed);
            want_boost = true;
          }
        }
      }
    } else {
      self.adapt_restart_streak.store(0, Ordering::Relaxed);
      self.adapt_boost_streak.store(0, Ordering::Relaxed);
    }
    let restart = if want_restart {
      let s = self.adapt_restart_streak.fetch_add(1, Ordering::Relaxed) + 1;
      s >= ADAPT_RESTART_CONFIRM
    } else if want_boost {
      let s = self.adapt_boost_streak.fetch_add(1, Ordering::Relaxed) + 1;
      s >= ADAPT_RESTART_CONFIRM
    } else {
      false
    };
    if restart {
      self.adapt_restart_streak.store(0, Ordering::Relaxed);
      self.adapt_boost_streak.store(0, Ordering::Relaxed);
      // 采集线程里不能 join 自己：另起线程重启（Mac SCK 需按新 fps/maxEdge 重建流）。
      let inner = Arc::clone(self);
      let _ = std::thread::Builder::new().name("rc-restart".into()).spawn(move || {
        *lock(&inner.active_cfg) = None;
        inner.reconcile_stream();
      });
    }
  }

  /// 有数据通道时轮询剪贴板，变化后推给全部远控页；最后一个通道关闭时停止。
  fn ensure_clipboard_watch(inner: &Arc<Self>) {
    if inner.clip_running.swap(true, Ordering::SeqCst) {
      return;
    }
    if let Ok(cur) = inner.backend.clipboard_get() {
      *lock(&inner.clip_last) = cur;
    }
    let weak = Arc::downgrade(inner);
    std::thread::spawn(move || loop {
      std::thread::sleep(CLIPBOARD_POLL);
      let Some(inner) = weak.upgrade() else { return };
      if lock(&inner.viewers).is_empty() {
        inner.clip_running.store(false, Ordering::SeqCst);
        return;
      }
      let Ok(cur) = inner.backend.clipboard_get() else { continue };
      let changed = {
        let mut last = lock(&inner.clip_last);
        if *last != cur {
          *last = cur.clone();
          true
        } else {
          false
        }
      };
      if changed && !cur.is_empty() {
        inner.broadcast(json!({ "type": "clipboard", "text": cur }));
      }
    });
  }
}
