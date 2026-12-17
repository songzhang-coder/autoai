//! 远控 WebRTC：设备作 answerer，推 H.264 轨；信令经 rc 文本帧。
#![cfg(feature = "headless")]

use bytes::Bytes;
use serde_json::{json, Value};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;
use webrtc::api::interceptor_registry::register_default_interceptors;
use webrtc::api::media_engine::{MediaEngine, MIME_TYPE_H264};
use webrtc::api::setting_engine::SettingEngine;
use webrtc::api::APIBuilder;
use webrtc::data_channel::RTCDataChannel;
use webrtc::ice::udp_network::{EphemeralUDP, UDPNetwork};
use webrtc::ice_transport::ice_candidate::RTCIceCandidateInit;
use webrtc::ice_transport::ice_candidate_type::RTCIceCandidateType;
use webrtc::ice_transport::ice_server::RTCIceServer;
use webrtc::interceptor::registry::Registry;
use webrtc::media::Sample;
use webrtc::peer_connection::configuration::RTCConfiguration;
use webrtc::peer_connection::peer_connection_state::RTCPeerConnectionState;
use webrtc::peer_connection::policy::ice_transport_policy::RTCIceTransportPolicy;
use webrtc::peer_connection::sdp::session_description::RTCSessionDescription;
use webrtc::peer_connection::RTCPeerConnection;
use webrtc::rtp_transceiver::rtp_codec::RTCRtpCodecCapability;
use webrtc::track::track_local::track_local_static_sample::TrackLocalStaticSample;
use webrtc::track::track_local::TrackLocal;

use super::RcTransport;

struct Live {
  track: Arc<TrackLocalStaticSample>,
  pc: Arc<RTCPeerConnection>,
  closed: Arc<AtomicBool>,
  /// ICE/媒体已 Connected；此前 WS 只作垫帧。
  media_ok: Arc<AtomicBool>,
  ice_tx: tokio::sync::mpsc::UnboundedSender<RTCIceCandidateInit>,
  /// 采集线程 → WebRTC runtime 写轨；有界，满则丢帧。
  sample_tx: tokio::sync::mpsc::Sender<(Bytes, Duration)>,
  /// 必须持有，否则 on_data_channel 回调结束后通道被丢弃，浏览器侧仍 open、键鼠发进空通道。
  input_dc: Mutex<Option<Arc<RTCDataChannel>>>,
}

/// 全局单路 WebRTC（多人远控仍走 WS 帧）。
pub struct WebrtcHub {
  live: Mutex<Option<Live>>,
  /// offer 处理线程尚未装好 Live 时，浏览器已 trickle 的候选先攒着。
  pending_ice: Mutex<Vec<RTCIceCandidateInit>>,
}

impl Default for WebrtcHub {
  fn default() -> Self {
    Self::new()
  }
}

impl WebrtcHub {
  pub fn new() -> Self {
    Self {
      live: Mutex::new(None),
      pending_ice: Mutex::new(Vec::new()),
    }
  }

  pub fn active(&self) -> bool {
    self
      .live
      .lock()
      .map(|g| g.as_ref().map(|l| !l.closed.load(Ordering::Relaxed)).unwrap_or(false))
      .unwrap_or(false)
  }

  /// 仅在 PeerConnection Connected 后为 true；推流侧据此停 JPEG 垫帧。
  pub fn media_ready(&self) -> bool {
    self
      .live
      .lock()
      .map(|g| {
        g.as_ref()
          .map(|l| !l.closed.load(Ordering::Relaxed) && l.media_ok.load(Ordering::Relaxed))
          .unwrap_or(false)
      })
      .unwrap_or(false)
  }

  pub fn push_h264(&self, annex_b: &[u8], duration: Duration) {
    let Ok(guard) = self.live.lock() else { return };
    let Some(live) = guard.as_ref() else { return };
    if live.closed.load(Ordering::Relaxed) || !live.media_ok.load(Ordering::Relaxed) {
      return;
    }
    let tx = live.sample_tx.clone();
    let data = Bytes::copy_from_slice(annex_b);
    let _ = tx.try_send((data, duration));
  }

  pub fn close(&self) {
    if let Ok(mut pending) = self.pending_ice.lock() {
      pending.clear();
    }
    let live = self.live.lock().ok().and_then(|mut g| g.take());
    if let Some(live) = live {
      live.closed.store(true, Ordering::Relaxed);
      let pc = Arc::clone(&live.pc);
      let _ = std::thread::Builder::new().name("rc-webrtc-close".into()).spawn(move || {
        let rt = tokio::runtime::Builder::new_current_thread().enable_all().build();
        if let Ok(rt) = rt {
          let _ = rt.block_on(pc.close());
        }
      });
    }
  }

  pub fn add_ice(&self, cand: &Value) {
    let candidate = cand.get("candidate").and_then(|v| v.as_str()).unwrap_or("").to_string();
    if candidate.is_empty() {
      return;
    }
    eprintln!("autoai-runtime: webrtc remote-ice {}", candidate);
    let init = RTCIceCandidateInit {
      candidate,
      sdp_mid: cand.get("sdpMid").and_then(|v| v.as_str()).map(str::to_string),
      sdp_mline_index: cand.get("sdpMLineIndex").and_then(|v| v.as_u64()).map(|n| n as u16),
      ..Default::default()
    };
    if let Ok(g) = self.live.lock() {
      if let Some(live) = g.as_ref() {
        let _ = live.ice_tx.send(init);
        return;
      }
    }
    if let Ok(mut pending) = self.pending_ice.lock() {
      pending.push(init);
    }
  }

  /// 处理浏览器 offer；后台任务产出 answer / ice。
  /// `on_input`：DataChannel 键鼠 JSON，与 WS 控制面同一套 pointer/key/text。
  pub fn handle_offer(
    self: &Arc<Self>,
    transport: Arc<dyn RcTransport>,
    offer_sdp: String,
    ice_servers: Vec<Value>,
    on_input: Arc<dyn Fn(String) + Send + Sync>,
  ) {
    self.close();
    let hub = Arc::clone(self);
    let _ = std::thread::Builder::new().name("rc-webrtc".into()).spawn(move || {
      let rt = match tokio::runtime::Builder::new_multi_thread().enable_all().worker_threads(2).build() {
        Ok(r) => r,
        Err(_) => return,
      };
      rt.block_on(async move {
        if let Err(e) = run_answer(hub, transport, offer_sdp, ice_servers, on_input).await {
          eprintln!("autoai-runtime: webrtc answer failed: {e}");
        }
      });
    });
  }
}

async fn run_answer(
  hub: Arc<WebrtcHub>,
  transport: Arc<dyn RcTransport>,
  offer_sdp: String,
  ice_servers: Vec<Value>,
  on_input: Arc<dyn Fn(String) + Send + Sync>,
) -> Result<(), String> {
  let mut m = MediaEngine::default();
  m.register_default_codecs().map_err(|e| format!("codecs: {e}"))?;
  let mut registry = Registry::new();
  registry = register_default_interceptors(registry, &mut m).map_err(|e| format!("interceptor: {e}"))?;
  let mut setting = SettingEngine::default();
  setting.set_network_types(vec![
    webrtc::ice::network_type::NetworkType::Udp4,
    webrtc::ice::network_type::NetworkType::Udp6,
  ]);
  // 云桌：宿主机映射了同号 UDP 段，NAT1To1 把候选 IP 换成可达地址，浏览器直连。
  let nat_ip = std::env::var("AUTOAI_WEBRTC_NAT_1TO1_IP")
    .ok()
    .map(|s| s.trim().to_string())
    .filter(|s| !s.is_empty());
  let port_min = std::env::var("AUTOAI_WEBRTC_UDP_PORT_MIN")
    .ok()
    .and_then(|s| s.trim().parse::<u16>().ok());
  let port_max = std::env::var("AUTOAI_WEBRTC_UDP_PORT_MAX")
    .ok()
    .and_then(|s| s.trim().parse::<u16>().ok());
  if let (Some(min), Some(max)) = (port_min, port_max) {
    match EphemeralUDP::new(min, max) {
      Ok(ephemeral) => {
        setting.set_udp_network(UDPNetwork::Ephemeral(ephemeral));
        eprintln!("autoai-runtime: webrtc udp ports {min}-{max}");
      }
      Err(e) => eprintln!("autoai-runtime: webrtc udp port range invalid: {e}"),
    }
  }
  if let Some(ref ip) = nat_ip {
    setting.set_nat_1to1_ips(vec![ip.clone()], RTCIceCandidateType::Host);
    eprintln!("autoai-runtime: webrtc nat1to1 host={ip}");
  }
  let api = APIBuilder::new()
    .with_media_engine(m)
    .with_interceptor_registry(registry)
    .with_setting_engine(setting)
    .build();

  let mut servers = Vec::new();
  let mut has_turn = false;
  for s in ice_servers {
    let urls = match s.get("urls") {
      Some(Value::String(u)) => vec![u.clone()],
      Some(Value::Array(a)) => a.iter().filter_map(|v| v.as_str().map(str::to_string)).collect(),
      _ => continue,
    };
    if urls.iter().any(|u| u.starts_with("turn:") || u.starts_with("turns:")) {
      has_turn = true;
    }
    servers.push(RTCIceServer {
      urls,
      username: s.get("username").and_then(|v| v.as_str()).unwrap_or("").to_string(),
      credential: s.get("credential").and_then(|v| v.as_str()).unwrap_or("").to_string(),
      ..Default::default()
    });
  }
  if servers.is_empty() {
    servers.push(RTCIceServer {
      urls: vec!["stun:stun.l.google.com:19302".into()],
      ..Default::default()
    });
  }
  // 正路径：浏览器 relay → TURN → 设备 host（同网段）。
  // 设备侧 All，保留 host；TURN 只作候选。两端都 Relay 会在同一台 TURN 上 hairpin。
  // NAT1To1（云桌映射 host）清空 stun，只宣告映射地址。
  let (ice_servers, policy) = if nat_ip.is_some() {
    (Vec::new(), RTCIceTransportPolicy::All)
  } else {
    let _ = has_turn;
    (servers, RTCIceTransportPolicy::All)
  };
  let config = RTCConfiguration {
    ice_servers,
    ice_transport_policy: policy,
    ..Default::default()
  };
  eprintln!(
    "autoai-runtime: webrtc ice servers={} turn={} nat1to1={} policy={:?}",
    config.ice_servers.len(),
    has_turn,
    nat_ip.is_some(),
    config.ice_transport_policy
  );
  let pc = Arc::new(api.new_peer_connection(config).await.map_err(|e| format!("pc: {e}"))?);

  let track = Arc::new(TrackLocalStaticSample::new(
    RTCRtpCodecCapability {
      mime_type: MIME_TYPE_H264.to_owned(),
      ..Default::default()
    },
    "video".to_owned(),
    "autoai".to_owned(),
  ));
  let _sender = pc
    .add_track(Arc::clone(&track) as Arc<dyn TrackLocal + Send + Sync>)
    .await
    .map_err(|e| format!("add_track: {e}"))?;

  let (ice_tx, mut ice_rx) = tokio::sync::mpsc::unbounded_channel::<RTCIceCandidateInit>();
  let (sample_tx, mut sample_rx) = tokio::sync::mpsc::channel::<(Bytes, Duration)>(2);
  let closed = Arc::new(AtomicBool::new(false));
  let media_ok = Arc::new(AtomicBool::new(false));
  let buffered = {
    let mut pending = hub.pending_ice.lock().map_err(|_| "lock")?;
    std::mem::take(&mut *pending)
  };
  {
    let mut g = hub.live.lock().map_err(|_| "lock")?;
    *g = Some(Live {
      track: Arc::clone(&track),
      pc: Arc::clone(&pc),
      closed: Arc::clone(&closed),
      media_ok: Arc::clone(&media_ok),
      ice_tx: ice_tx.clone(),
      sample_tx,
      input_dc: Mutex::new(None),
    });
  }
  {
    let track = Arc::clone(&track);
    let closed = Arc::clone(&closed);
    tokio::spawn(async move {
      while let Some((data, duration)) = sample_rx.recv().await {
        if closed.load(Ordering::Relaxed) {
          break;
        }
        let _ = track
          .write_sample(&Sample {
            data,
            duration,
            ..Default::default()
          })
          .await;
      }
    });
  }
  for init in buffered {
    let _ = ice_tx.send(init);
  }

  {
    let media_ok = Arc::clone(&media_ok);
    let closed = Arc::clone(&closed);
    let t_ready = Arc::clone(&transport);
    pc.on_peer_connection_state_change(Box::new(move |st| {
      eprintln!("autoai-runtime: webrtc state={st}");
      let ok = st == RTCPeerConnectionState::Connected;
      let was = media_ok.swap(ok, Ordering::Relaxed);
      if ok && !was {
        // 真正 ICE/媒体 Connected 后再宣告，避免状态条写 WebRTC 实际仍走 WS。
        let _ = t_ready.send_text(json!({"type":"webrtc-ready","transport":"webrtc"}).to_string());
      }
      if st == RTCPeerConnectionState::Failed || st == RTCPeerConnectionState::Closed {
        closed.store(true, Ordering::Relaxed);
      }
      Box::pin(async {})
    }));
    pc.on_ice_connection_state_change(Box::new(move |st| {
      eprintln!("autoai-runtime: webrtc ice={st}");
      Box::pin(async {})
    }));
  }

  {
    let on_input = Arc::clone(&on_input);
    let hub_dc = Arc::clone(&hub);
    pc.on_data_channel(Box::new(move |dc| {
      let on_input = Arc::clone(&on_input);
      let hub_dc = Arc::clone(&hub_dc);
      Box::pin(async move {
        let label = dc.label().to_string();
        eprintln!("autoai-runtime: webrtc datachannel label={label}");
        if let Ok(g) = hub_dc.live.lock() {
          if let Some(live) = g.as_ref() {
            if let Ok(mut slot) = live.input_dc.lock() {
              *slot = Some(Arc::clone(&dc));
            }
          }
        }
        let dc_ping = Arc::clone(&dc);
        dc.on_message(Box::new(move |msg| {
          let on_input = Arc::clone(&on_input);
          let dc_ping = Arc::clone(&dc_ping);
          Box::pin(async move {
            let Ok(text) = std::str::from_utf8(&msg.data) else {
              return;
            };
            // ping 就地 pong，RTT 走 DataChannel（不绕网关 WS）。
            if let Ok(v) = serde_json::from_str::<Value>(text) {
              if v.get("type").and_then(|x| x.as_str()) == Some("ping") {
                let t = v.get("t").cloned().unwrap_or(Value::Null);
                let _ = dc_ping.send_text(json!({ "type": "pong", "t": t }).to_string()).await;
                return;
              }
            }
            on_input(text.to_string());
          })
        }));
      })
    }));
  }

  let t_ice = Arc::clone(&transport);
  pc.on_ice_candidate(Box::new(move |c| {
    let t = Arc::clone(&t_ice);
    Box::pin(async move {
      if let Some(c) = c {
        if let Ok(init) = c.to_json() {
          eprintln!("autoai-runtime: webrtc local-ice {}", init.candidate);
          let _ = t.send_text(
            json!({
              "type": "webrtc-ice",
              "candidate": {
                "candidate": init.candidate,
                "sdpMid": init.sdp_mid,
                "sdpMLineIndex": init.sdp_mline_index,
              }
            })
            .to_string(),
          );
        }
      } else {
        eprintln!("autoai-runtime: webrtc ice gathering complete");
      }
    })
  }));

  eprintln!("autoai-runtime: webrtc set_remote offer len={}", offer_sdp.len());
  let offer = RTCSessionDescription::offer(offer_sdp).map_err(|e| format!("offer: {e}"))?;
  pc.set_remote_description(offer).await.map_err(|e| format!("set_remote: {e}"))?;
  let answer = pc.create_answer(None).await.map_err(|e| format!("answer: {e}"))?;
  // Trickle ICE：立刻回 answer，候选走 webrtc-ice；等齐 gather 会在 TURN 慢/挂时卡死协商。
  pc.set_local_description(answer).await.map_err(|e| format!("set_local: {e}"))?;
  let local = pc.local_description().await.ok_or_else(|| "no local sdp".to_string())?;
  eprintln!("autoai-runtime: webrtc answer len={}", local.sdp.len());
  let _ = transport.send_text(json!({"type":"webrtc-answer","sdp": local.sdp}).to_string());

  let pc_ice = Arc::clone(&pc);
  tokio::spawn(async move {
    while let Some(init) = ice_rx.recv().await {
      let _ = pc_ice.add_ice_candidate(init).await;
    }
  });

  while !closed.load(Ordering::Relaxed) {
    tokio::time::sleep(Duration::from_secs(1)).await;
    let st = pc.connection_state();
    if st == RTCPeerConnectionState::Closed || st == RTCPeerConnectionState::Failed {
      break;
    }
  }
  closed.store(true, Ordering::Relaxed);
  let _ = pc.close().await;
  if let Ok(mut g) = hub.live.lock() {
    *g = None;
  }
  Ok(())
}
