//! 本机声卡 loopback：网关下发 `runtime.audio.open` 后拨 `/ws/device/audio`，
//! 采集 PCM16 上行、播放下行（与 `/ws/voice` 二进制帧一致）。
//! 需编译 feature `audio`（macOS/Windows 商店默认开；Linux 商店关，云桌面镜像开）。

use crate::str_field;
use crate::Outbound;
use serde_json::{json, Value};
use std::sync::atomic::{AtomicBool, AtomicU32, Ordering};
use std::sync::{Arc, Mutex};

#[cfg(feature = "audio")]
mod cpal_io;

/// 数据通道写端（与 rc 相同语义）。
pub trait AudioTransport: Send + Sync + 'static {
  fn send_text(&self, text: String) -> bool;
  fn send_binary(&self, data: Vec<u8>) -> bool;
  fn close(&self);
}

/// 宿主拨入音频通道。
pub trait AudioDialer: Send + Sync + 'static {
  fn dial(&self, path: String, conn: AudioConn);
}

struct Session {
  transport: Arc<dyn AudioTransport>,
  stop: AtomicBool,
  input_hz: AtomicU32,
  output_hz: AtomicU32,
  device_hz: AtomicU32,
  capture_name: String,
  playback_name: String,
  #[cfg(feature = "audio")]
  io: Mutex<Option<cpal_io::Handle>>,
}

/// 一次音频拨号会话句柄。
#[derive(Clone)]
pub struct AudioConn {
  inner: Arc<AudioHostInner>,
  id: u64,
}

struct AudioHostInner {
  dialer: Arc<dyn AudioDialer>,
  sessions: Mutex<std::collections::HashMap<u64, Arc<Session>>>,
  next_id: AtomicU32,
}

/// 音频宿主：处理 runtime.audio.*。
#[derive(Clone)]
pub struct AudioHost {
  inner: Arc<AudioHostInner>,
}

impl AudioHost {
  pub fn new(dialer: Arc<dyn AudioDialer>) -> Self {
    Self {
      inner: Arc::new(AudioHostInner {
        dialer,
        sessions: Mutex::new(std::collections::HashMap::new()),
        next_id: AtomicU32::new(1),
      }),
    }
  }

  pub fn available() -> bool {
    cfg!(feature = "audio")
  }

  pub fn handle(&self, _out: Arc<dyn Outbound>, obj: &Value) -> bool {
    let typ = obj.get("type").and_then(|v| v.as_str()).unwrap_or("");
    match typ {
      "runtime.audio.open" => {
        let path = str_field(obj, "path");
        if path.is_empty() {
          return true;
        }
        let id = self.inner.next_id.fetch_add(1, Ordering::Relaxed) as u64;
        let capture = str_field(obj, "captureDevice");
        let playback = str_field(obj, "playbackDevice");
        let conn = AudioConn {
          inner: self.inner.clone(),
          id,
        };
        {
          let mut map = self.inner.sessions.lock().expect("audio sessions");
          map.insert(
            id,
            Arc::new(Session {
              transport: Arc::new(NullTransport),
              stop: AtomicBool::new(false),
              input_hz: AtomicU32::new(16000),
              output_hz: AtomicU32::new(24000),
              device_hz: AtomicU32::new(48000),
              capture_name: capture,
              playback_name: playback,
              #[cfg(feature = "audio")]
              io: Mutex::new(None),
            }),
          );
        }
        self.inner.dialer.dial(path, conn);
        true
      }
      "runtime.audio.close" => {
        self.close_all();
        true
      }
      _ => false,
    }
  }

  pub fn close_all(&self) {
    let list: Vec<Arc<Session>> = self
      .inner
      .sessions
      .lock()
      .expect("audio sessions")
      .drain()
      .map(|(_, s)| s)
      .collect();
    for s in list {
      s.stop.store(true, Ordering::Relaxed);
      #[cfg(feature = "audio")]
      {
        if let Ok(mut g) = s.io.lock() {
          if let Some(h) = g.take() {
            h.close();
          }
        }
      }
      s.transport.close();
    }
  }
}

struct NullTransport;
impl AudioTransport for NullTransport {
  fn send_text(&self, _: String) -> bool {
    false
  }
  fn send_binary(&self, _: Vec<u8>) -> bool {
    false
  }
  fn close(&self) {}
}

impl AudioConn {
  pub fn attach(&self, transport: Arc<dyn AudioTransport>) {
    let mut map = self.inner.sessions.lock().expect("audio sessions");
    let Some(old) = map.get(&self.id).cloned() else {
      return;
    };
    let session = Arc::new(Session {
      transport: transport.clone(),
      stop: AtomicBool::new(false),
      input_hz: AtomicU32::new(old.input_hz.load(Ordering::Relaxed)),
      output_hz: AtomicU32::new(old.output_hz.load(Ordering::Relaxed)),
      device_hz: AtomicU32::new(old.device_hz.load(Ordering::Relaxed)),
      capture_name: old.capture_name.clone(),
      playback_name: old.playback_name.clone(),
      #[cfg(feature = "audio")]
      io: Mutex::new(None),
    });
    map.insert(self.id, session.clone());
    drop(map);

    let _ = transport.send_text(
      json!({
        "type": "hello",
        "caps": { "audio": ["pcm16"] },
      })
      .to_string(),
    );

    #[cfg(feature = "audio")]
    {
      let sess = session.clone();
      let capture = session.capture_name.clone();
      let playback = session.playback_name.clone();
      let device_hz = session.device_hz.load(Ordering::Relaxed);
      match cpal_io::open(
        &capture,
        &playback,
        device_hz,
        {
          let sess = sess.clone();
          move |pcm: Vec<u8>| {
            if sess.stop.load(Ordering::Relaxed) {
              return;
            }
            let from = sess.device_hz.load(Ordering::Relaxed);
            let to = sess.input_hz.load(Ordering::Relaxed);
            let out = resample_pcm16(&pcm, from, to);
            let _ = sess.transport.send_binary(out);
          }
        },
      ) {
        Ok(handle) => {
          *session.io.lock().expect("audio io") = Some(handle);
          eprintln!(
            "autoai-runtime: audio loopback started capture={capture:?} playback={playback:?}"
          );
        }
        Err(err) => {
          eprintln!("autoai-runtime: audio open failed: {err}");
          let _ = transport.send_text(json!({"type":"error","message": err}).to_string());
          transport.close();
        }
      }
    }
    #[cfg(not(feature = "audio"))]
    {
      let _ = transport.send_text(
        json!({"type":"error","message":"audio not built into this runtime"}).to_string(),
      );
      transport.close();
    }
  }

  pub fn on_text(&self, text: &str) {
    let Ok(msg) = serde_json::from_str::<Value>(text) else {
      return;
    };
    let typ = msg.get("type").and_then(|v| v.as_str()).unwrap_or("");
    if typ != "voice.ready" {
      return;
    }
    let Some(session) = self
      .inner
      .sessions
      .lock()
      .ok()
      .and_then(|g| g.get(&self.id).cloned())
    else {
      return;
    };
    if let Some(n) = msg.pointer("/data/inputSampleRate").and_then(|v| v.as_u64()) {
      if n > 0 {
        session.input_hz.store(n as u32, Ordering::Relaxed);
      }
    }
    if let Some(n) = msg.pointer("/data/outputSampleRate").and_then(|v| v.as_u64()) {
      if n > 0 {
        session.output_hz.store(n as u32, Ordering::Relaxed);
      }
    }
    if let Some(c) = msg.pointer("/data/inputCodec").and_then(|v| v.as_str()) {
      if let Some(hz) = parse_codec_hz(c) {
        session.input_hz.store(hz, Ordering::Relaxed);
      }
    }
    if let Some(c) = msg.pointer("/data/outputCodec").and_then(|v| v.as_str()) {
      if let Some(hz) = parse_codec_hz(c) {
        session.output_hz.store(hz, Ordering::Relaxed);
      }
    }
  }

  pub fn on_binary(&self, data: &[u8]) {
    let Some(session) = self
      .inner
      .sessions
      .lock()
      .ok()
      .and_then(|g| g.get(&self.id).cloned())
    else {
      return;
    };
    if session.stop.load(Ordering::Relaxed) {
      return;
    }
    let from = session.output_hz.load(Ordering::Relaxed);
    let to = session.device_hz.load(Ordering::Relaxed);
    let pcm = resample_pcm16(data, from, to);
    #[cfg(feature = "audio")]
    {
      let guard = session.io.lock();
      if let Ok(g) = guard {
        if let Some(h) = g.as_ref() {
          h.write_playback(pcm);
        }
      }
    }
    #[cfg(not(feature = "audio"))]
    {
      let _ = pcm;
    }
  }

  pub fn closed(&self) {
    if let Ok(mut map) = self.inner.sessions.lock() {
      if let Some(s) = map.remove(&self.id) {
        s.stop.store(true, Ordering::Relaxed);
        #[cfg(feature = "audio")]
        {
          if let Ok(mut g) = s.io.lock() {
            if let Some(h) = g.take() {
              h.close();
            }
          }
        }
        s.transport.close();
      }
    }
  }
}

fn parse_codec_hz(codec: &str) -> Option<u32> {
  let lower = codec.to_ascii_lowercase();
  let idx = lower.find('@')?;
  let rest = &lower[idx + 1..];
  let digits: String = rest.chars().take_while(|c| c.is_ascii_digit()).collect();
  let n: u32 = digits.parse().ok()?;
  if rest.contains('k') {
    Some(n * 1000)
  } else {
    Some(n)
  }
}

fn resample_pcm16(pcm: &[u8], from_hz: u32, to_hz: u32) -> Vec<u8> {
  if pcm.is_empty() || from_hz == 0 || to_hz == 0 || from_hz == to_hz {
    return pcm.to_vec();
  }
  let n = pcm.len() / 2;
  if n == 0 {
    return Vec::new();
  }
  let mut src = Vec::with_capacity(n);
  for i in 0..n {
    let lo = pcm[i * 2] as i16;
    let hi = pcm[i * 2 + 1] as i16;
    src.push(lo | (hi << 8));
  }
  let out_n = ((n as u64 * to_hz as u64) / from_hz as u64).max(1) as usize;
  let mut dst = vec![0i16; out_n];
  let ratio = n as f64 / out_n as f64;
  for i in 0..out_n {
    let pos = i as f64 * ratio;
    let i0 = pos.floor() as usize;
    let i1 = (i0 + 1).min(n - 1);
    let t = pos - i0 as f64;
    let v = src[i0] as f64 * (1.0 - t) + src[i1] as f64 * t;
    dst[i] = v.round().clamp(-32768.0, 32767.0) as i16;
  }
  let mut out = Vec::with_capacity(out_n * 2);
  for s in dst {
    out.push((s & 0xff) as u8);
    out.push(((s >> 8) & 0xff) as u8);
  }
  out
}
