//! 模型活会话：独立于人机 Viewer 的定时截图，按帧像素注入，人操作抢占。

use super::{lock, Frame, Inner, Outbound, RcConn, RcHost, RcTransport, FRAME_KIND_JPEG};
use serde_json::{json, Value};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use std::thread::JoinHandle;
use std::time::Duration;

pub(super) const DEFAULT_FPS: u32 = 2;
pub(super) const DEFAULT_MAX_EDGE: u32 = 1280;

#[derive(Clone, Copy)]
pub(super) struct LiveCfg {
  pub fps: u32,
  pub max_edge: u32,
  pub display: u32,
}

impl Default for LiveCfg {
  fn default() -> Self {
    Self { fps: DEFAULT_FPS, max_edge: DEFAULT_MAX_EDGE, display: 0 }
  }
}

pub(super) struct LiveRun {
  gen: u64,
  stop: Arc<AtomicBool>,
  transport: Arc<dyn RcTransport>,
  thread: Option<JoinHandle<()>>,
}

/// frameTs 早于最近一次人操作则丢掉。preempt 为 0 表示还没有人操作。
pub(crate) fn live_act_dropped(frame_ts: u64, preempt_ms: u64) -> bool {
  preempt_ms > 0 && frame_ts < preempt_ms
}

pub(crate) fn encode_jpeg_frame(display: u8, seq: u32, ts: u32, jpeg: &[u8]) -> Vec<u8> {
  let mut buf = Vec::with_capacity(11 + jpeg.len());
  buf.push(FRAME_KIND_JPEG);
  buf.push(display);
  buf.extend_from_slice(&seq.to_be_bytes());
  buf.extend_from_slice(&ts.to_be_bytes());
  buf.push(1);
  buf.extend_from_slice(jpeg);
  buf
}

impl RcHost {
  /// 控制面 runtime.live.*。
  pub fn handle_live(&self, out: Arc<dyn Outbound>, obj: &Value) -> bool {
    let typ = obj.get("type").and_then(|v| v.as_str()).unwrap_or("");
    match typ {
      "runtime.live.open" => {
        self.open_live(obj);
        true
      }
      "runtime.live.close" => {
        self.inner.stop_live();
        true
      }
      "runtime.live.act" => {
        self.act_live(out, obj);
        true
      }
      _ => true,
    }
  }

  fn open_live(&self, obj: &Value) {
    let path = crate::str_field(obj, "path");
    if path.is_empty() {
      return;
    }
    let fps = obj.get("fps").and_then(|v| v.as_u64()).unwrap_or(DEFAULT_FPS as u64) as u32;
    let max_edge = obj.get("maxEdge").and_then(|v| v.as_u64()).unwrap_or(DEFAULT_MAX_EDGE as u64) as u32;
    let display = obj.get("display").and_then(|v| v.as_u64()).unwrap_or(0) as u32;
    let fps = fps.clamp(1, 8);
    let max_edge = max_edge.clamp(320, 1920);
    self.inner.stop_live();
    let gen = self.inner.live_gen.fetch_add(1, Ordering::Relaxed) + 1;
    *lock(&self.inner.live_cfg) = LiveCfg { fps, max_edge, display };
    let id = self.inner.next_id.fetch_add(1, Ordering::Relaxed);
    self.inner.dialer.dial(
      path,
      RcConn { inner: self.inner.clone(), id, live_gen: gen },
    );
  }

  fn act_live(&self, out: Arc<dyn Outbound>, obj: &Value) {
    let request_id = crate::str_field(obj, "requestId");
    let frame_ts = obj.get("frameTs").and_then(|v| v.as_u64()).unwrap_or(0);
    let preempt = self.inner.preempt_ms.load(Ordering::Relaxed);
    if live_act_dropped(frame_ts, preempt) {
      live_result(&out, &request_id, true, true, "");
      return;
    }
    let display = obj.get("display").and_then(|v| v.as_u64()).unwrap_or(0) as u32;
    let space_w = obj.get("spaceW").and_then(|v| v.as_f64()).unwrap_or(0.0);
    let space_h = obj.get("spaceH").and_then(|v| v.as_f64()).unwrap_or(0.0);
    let events = obj.get("events").and_then(|v| v.as_array()).cloned().unwrap_or_default();
    let mut msg = json!({
      "display": display,
      "coord": "pixel",
      "events": events,
    });
    if space_w > 0.0 && space_h > 0.0 {
      msg["spaceW"] = json!(space_w);
      msg["spaceH"] = json!(space_h);
    }
    match self.inner.apply_rpc_input(&msg) {
      Ok(()) => live_result(&out, &request_id, true, false, ""),
      Err(e) => live_result(&out, &request_id, false, false, &e.message),
    }
  }
}

fn live_result(out: &Arc<dyn Outbound>, request_id: &str, ok: bool, dropped: bool, message: &str) {
  out.send(json!({
    "type": "runtime.live.result",
    "requestId": request_id,
    "ok": ok,
    "dropped": dropped,
    "message": message,
  }));
}

impl Inner {
  pub(super) fn note_human_input(self: &Arc<Self>) {
    let mut ms = self.epoch.elapsed().as_millis() as u64;
    if ms == 0 {
      ms = 1;
    }
    self.preempt_ms.store(ms, Ordering::Relaxed);
    self.send_live_text(json!({"type":"runtime.live.preempt","monoMs": ms}).to_string());
  }

  fn send_live_text(&self, text: String) {
    let run = lock(&self.live_run);
    if let Some(run) = run.as_ref() {
      let _ = run.transport.send_text(text);
    }
  }

  pub(super) fn attach_live(self: &Arc<Self>, gen: u64, transport: Arc<dyn RcTransport>) {
    if self.live_gen.load(Ordering::Relaxed) != gen {
      transport.close();
      return;
    }
    let cfg = *lock(&self.live_cfg);
    let stop = Arc::new(AtomicBool::new(false));
    let stop_flag = Arc::clone(&stop);
    let transport_loop = Arc::clone(&transport);
    let inner = Arc::clone(self);
    let thread = std::thread::Builder::new()
      .name("live-snap".into())
      .spawn(move || inner.live_loop(gen, cfg, transport_loop, stop_flag))
      .ok();
    *lock(&self.live_run) = Some(LiveRun { gen, stop, transport, thread });
  }

  pub(super) fn detach_live(&self, gen: u64) {
    if self.live_gen.load(Ordering::Relaxed) != gen {
      return;
    }
    self.stop_live();
  }

  pub(super) fn stop_live(&self) {
    let run = lock(&self.live_run).take();
    if let Some(mut run) = run {
      let _ = run.gen;
      run.stop.store(true, Ordering::Relaxed);
      run.transport.close();
      if let Some(handle) = run.thread.take() {
        if handle.thread().id() != std::thread::current().id() {
          let _ = handle.join();
        }
      }
    }
  }

  fn live_loop(self: &Arc<Self>, gen: u64, cfg: LiveCfg, transport: Arc<dyn RcTransport>, stop: Arc<AtomicBool>) {
    let period = Duration::from_millis(1000 / cfg.fps.max(1) as u64);
    let mut seq = 0u32;
    let mut failures = 0u32;
    while !stop.load(Ordering::Relaxed) && self.live_gen.load(Ordering::Relaxed) == gen {
      let tick = std::time::Instant::now();
      match self.backend.snapshot(cfg.display, cfg.max_edge) {
        Ok(frame) => {
          failures = 0;
          if let Some(jpeg) = jpeg_of(frame) {
            seq = seq.wrapping_add(1);
            let ts = self.epoch.elapsed().as_millis() as u32;
            let buf = encode_jpeg_frame(cfg.display as u8, seq, ts, &jpeg);
            if !transport.send_binary(buf) {
              break;
            }
          }
        }
        Err(e) => {
          failures += 1;
          eprintln!("autoai-runtime: live snapshot: {} ({})", e.message, e.code);
          if failures >= 8 {
            let _ = transport.send_text(
              json!({"type":"error","code": e.code, "message": e.message}).to_string(),
            );
            break;
          }
        }
      }
      let spent = tick.elapsed();
      if spent < period {
        std::thread::sleep(period - spent);
      }
    }
  }
}

fn jpeg_of(frame: Frame) -> Option<Vec<u8>> {
  if !frame.jpeg.is_empty() {
    return Some(frame.jpeg);
  }
  let rgb = frame.rgb?;
  super::image::encode_jpeg(&rgb, frame.width, frame.height, 70).ok()
}

#[cfg(test)]
mod tests {
  use super::*;
  use crate::rc::{Backend, Button, DisplayInfo, RcDialer, RcError, StreamCfg};
  use crate::Outbound;
  use std::sync::Mutex as StdMutex;

  struct RecOut {
    last: StdMutex<Value>,
  }
  impl Outbound for RecOut {
    fn send(&self, msg: Value) {
      *self.last.lock().unwrap() = msg;
    }
  }

  struct RecBackend {
    moves: StdMutex<Vec<(f64, f64)>>,
  }
  impl Backend for RecBackend {
    fn os(&self) -> &'static str { "test" }
    fn displays(&self) -> Vec<DisplayInfo> {
      vec![DisplayInfo { id: 0, width: 1000, height: 800, scale: 1.0, primary: true }]
    }
    fn start(&self, _: StreamCfg, _: crate::rc::FrameSink) -> Result<(), RcError> { Ok(()) }
    fn stop(&self) {}
    fn snapshot(&self, _: u32, _: u32) -> Result<Frame, RcError> {
      Err(RcError::capture("no capture in test"))
    }
    fn pointer_move(&self, _: u32, nx: f64, ny: f64) -> Result<(), RcError> {
      self.moves.lock().unwrap().push((nx, ny));
      Ok(())
    }
    fn button(&self, _: Button, _: bool) -> Result<(), RcError> { Ok(()) }
    fn wheel(&self, _: i32, _: i32) -> Result<(), RcError> { Ok(()) }
    fn key(&self, _: &str, _: bool) -> Result<(), RcError> { Ok(()) }
    fn text(&self, _: &str) -> Result<(), RcError> { Ok(()) }
    fn clipboard_get(&self) -> Result<String, RcError> { Ok(String::new()) }
    fn clipboard_set(&self, _: &str) -> Result<(), RcError> { Ok(()) }
  }

  struct NoDial;
  impl RcDialer for NoDial {
    fn dial(&self, _: String, _: RcConn) {}
  }

  #[test]
  fn stale_act_uses_frame_time() {
    assert!(live_act_dropped(10, 20));
    assert!(!live_act_dropped(20, 20));
    assert!(!live_act_dropped(21, 20));
    assert!(!live_act_dropped(5, 0));
  }

  #[test]
  fn jpeg_frame_header_matches_rc2() {
    let buf = encode_jpeg_frame(0, 7, 99, &[1, 2, 3]);
    assert_eq!(buf[0], FRAME_KIND_JPEG);
    assert_eq!(buf[1], 0);
    assert_eq!(&buf[2..6], &7u32.to_be_bytes());
    assert_eq!(&buf[6..10], &99u32.to_be_bytes());
    assert_eq!(buf[10], 1);
    assert_eq!(&buf[11..], &[1, 2, 3]);
  }

  #[test]
  fn act_uses_frame_pixels_and_leaves_shot_space() {
    let backend = Arc::new(RecBackend { moves: StdMutex::new(vec![]) });
    let host = RcHost::new(backend.clone(), Arc::new(NoDial));
    host.remember_shot_space(640, 480);
    let out = Arc::new(RecOut { last: StdMutex::new(Value::Null) });
    host.handle_live(
      out.clone(),
      &json!({
        "type": "runtime.live.act",
        "requestId": "a1",
        "frameTs": 50,
        "spaceW": 100,
        "spaceH": 80,
        "events": [{"type":"pointer","x":10,"y":20,"buttons":0}]
      }),
    );
    let msg = out.last.lock().unwrap().clone();
    assert_eq!(msg["ok"], json!(true));
    assert_eq!(msg["dropped"], json!(false));
    let moves = backend.moves.lock().unwrap().clone();
    assert_eq!(moves, vec![(0.1, 0.25)]);
    assert_eq!(host.inner.shot_space_w.load(Ordering::Relaxed), 640);
    assert_eq!(host.inner.shot_space_h.load(Ordering::Relaxed), 480);
  }

  #[test]
  fn preempt_drops_earlier_frame_without_inject() {
    let backend = Arc::new(RecBackend { moves: StdMutex::new(vec![]) });
    let host = RcHost::new(backend.clone(), Arc::new(NoDial));
    host.inner.preempt_ms.store(80, Ordering::Relaxed);
    let out = Arc::new(RecOut { last: StdMutex::new(Value::Null) });
    host.handle_live(
      out.clone(),
      &json!({
        "type": "runtime.live.act",
        "requestId": "a2",
        "frameTs": 40,
        "spaceW": 100,
        "spaceH": 80,
        "events": [{"type":"pointer","x":1,"y":1,"buttons":1}]
      }),
    );
    let msg = out.last.lock().unwrap().clone();
    assert_eq!(msg["dropped"], json!(true));
    assert!(backend.moves.lock().unwrap().is_empty());
    assert_eq!(host.inner.shot_space_w.load(Ordering::Relaxed), 0);
  }
}
