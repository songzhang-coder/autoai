//! 无头运行时：本机/云桌面/SSH 主机常驻，出站连网关 /ws/device，承接 runtime.exec/fs/pty/rc。
//!
//! 配置（优先级：环境变量 > AUTOAI_CONFIG / ~/.autoai/config.json）：
//!   AUTOAI_RUNTIME_URL / url
//!   AUTOAI_RUNTIME_TOKEN / token
//!   HOME 或 workspaceRoot
//!
//! deviceId 由本机机器标识计算（`rt-` + sha256 前 16 hex），不读配置/环境变量。

use autoai_runtime::device_id::compute_device_id;
use autoai_runtime::audio::{AudioConn, AudioDialer, AudioHost, AudioTransport};
use autoai_runtime::rc::{Backend, RcConn, RcDialer, RcHost, RcTransport};
use autoai_runtime::{Outbound, Runtime};
use futures_util::{SinkExt, StreamExt};
use rustls::client::danger::{HandshakeSignatureValid, ServerCertVerified, ServerCertVerifier};
use rustls::pki_types::{CertificateDer, ServerName, UnixTime};
use rustls::{ClientConfig, DigitallySignedStruct, Error as TlsError, SignatureScheme};
use serde_json::{json, Value};
use std::path::PathBuf;
use std::sync::{Arc, Mutex, RwLock};
use std::time::Duration;
use tokio::sync::mpsc::{self, UnboundedSender};
use tokio_tungstenite::Connector;
use tokio_tungstenite::tungstenite::client::IntoClientRequest;
use tokio_tungstenite::tungstenite::Message;

const CLIENT_KIND: &str = "autoai-runtime";
const HEARTBEAT: Duration = Duration::from_secs(30);
/// 每 N 次心跳对照一次网关制品版本（约 5 分钟）。
const UPDATE_CHECK_EVERY: u32 = 10;

struct WsOutbound {
  tx: RwLock<Option<UnboundedSender<String>>>,
}

impl Outbound for WsOutbound {
  fn send(&self, msg: Value) {
    if let Some(tx) = self.tx.read().expect("outbound lock").as_ref() {
      let _ = tx.send(msg.to_string());
    }
  }
}

/// 远控写出：文本/关闭走无界通道；二进制有界（2）丢旧保新，避免网慢时堆延迟帧。
enum RcOut {
  Text(String),
  Close,
}

struct WsTransport {
  tx: UnboundedSender<RcOut>,
  /// 最新待发二进制帧，容量 2，溢出丢最旧。
  bin_q: Arc<Mutex<std::collections::VecDeque<Vec<u8>>>>,
  bin_notify: Arc<tokio::sync::Notify>,
}

impl RcTransport for WsTransport {
  fn send_text(&self, text: String) -> bool {
    self.tx.send(RcOut::Text(text)).is_ok()
  }
  fn send_binary(&self, data: Vec<u8>) -> bool {
    let Ok(mut q) = self.bin_q.lock() else {
      return false;
    };
    if q.len() >= 2 {
      let _ = q.pop_front();
    }
    q.push_back(data);
    self.bin_notify.notify_one();
    true
  }
  fn close(&self) {
    let _ = self.tx.send(RcOut::Close);
  }
}

struct NoopDialer;

impl RcDialer for NoopDialer {
  fn dial(&self, _path: String, _conn: RcConn) {}
}

struct SmokeOut {
  tx: Mutex<Option<Value>>,
}

impl Outbound for SmokeOut {
  fn send(&self, msg: Value) {
    if let Ok(mut g) = self.tx.lock() {
      *g = Some(msg);
    }
  }
}

struct WsDialer {
  url: String,
  token: String,
  rt: tokio::runtime::Handle,
}

impl RcDialer for WsDialer {
  fn dial(&self, path: String, conn: RcConn) {
    let Some(url) = rc_url(&self.url, &path) else {
      eprintln!("autoai-runtime: 远控地址无效 {path}");
      return;
    };
    let token = self.token.clone();
    self.rt.spawn(async move {
      if let Err(err) = serve_rc(&url, &token, conn.clone()).await {
        eprintln!("autoai-runtime: 远控通道: {err}");
      }
      conn.closed();
    });
  }
}

impl AudioDialer for WsDialer {
  fn dial(&self, path: String, conn: AudioConn) {
    let Some(url) = rc_url(&self.url, &path) else {
      eprintln!("autoai-runtime: 音频地址无效 {path}");
      return;
    };
    let token = self.token.clone();
    self.rt.spawn(async move {
      if let Err(err) = serve_audio(&url, &token, conn.clone()).await {
        eprintln!("autoai-runtime: 音频通道: {err}");
      }
      conn.closed();
    });
  }
}

fn rc_url(control: &str, path: &str) -> Option<String> {
  let idx = control.find("/ws/device")?;
  let origin = &control[..idx];
  let query = control.split_once('?').map(|(_, q)| q).unwrap_or("");
  let sep = if path.contains('?') { '&' } else { '?' };
  Some(if query.is_empty() {
    format!("{origin}{path}")
  } else {
    format!("{origin}{path}{sep}{query}")
  })
}

/// 接受网关自签证书（含 CN=IP、域名不匹配）。Windows SChannel 对 native-tls 的
/// danger_accept_* 不可靠，故用 rustls 自定义校验。
#[derive(Debug)]
struct SkipServerVerify;

impl ServerCertVerifier for SkipServerVerify {
  fn verify_server_cert(
    &self,
    _end_entity: &CertificateDer<'_>,
    _intermediates: &[CertificateDer<'_>],
    _server_name: &ServerName<'_>,
    _ocsp_response: &[u8],
    _now: UnixTime,
  ) -> Result<ServerCertVerified, TlsError> {
    Ok(ServerCertVerified::assertion())
  }

  fn verify_tls12_signature(
    &self,
    _message: &[u8],
    _cert: &CertificateDer<'_>,
    _dss: &DigitallySignedStruct,
  ) -> Result<HandshakeSignatureValid, TlsError> {
    Ok(HandshakeSignatureValid::assertion())
  }

  fn verify_tls13_signature(
    &self,
    _message: &[u8],
    _cert: &CertificateDer<'_>,
    _dss: &DigitallySignedStruct,
  ) -> Result<HandshakeSignatureValid, TlsError> {
    Ok(HandshakeSignatureValid::assertion())
  }

  fn supported_verify_schemes(&self) -> Vec<SignatureScheme> {
    rustls::crypto::aws_lc_rs::default_provider()
      .signature_verification_algorithms
      .supported_schemes()
  }
}

fn ws_connector(url: &str) -> Option<Connector> {
  if !(url.starts_with("wss://") || url.starts_with("https://")) {
    return None;
  }
  let _ = rustls::crypto::aws_lc_rs::default_provider().install_default();
  let config = ClientConfig::builder()
    .dangerous()
    .with_custom_certificate_verifier(Arc::new(SkipServerVerify))
    .with_no_client_auth();
  Some(Connector::Rustls(Arc::new(config)))
}

async fn connect_ws(url: &str, token: &str) -> Result<tokio_tungstenite::WebSocketStream<tokio_tungstenite::MaybeTlsStream<tokio::net::TcpStream>>, String> {
  let mut req = url.into_client_request().map_err(|e| format!("地址无效: {e}"))?;
  let auth = format!("Bearer {token}").parse().map_err(|e| format!("令牌无效: {e}"))?;
  req.headers_mut().insert("Authorization", auth);
  let connector = ws_connector(url);
  let (stream, _) = tokio_tungstenite::connect_async_tls_with_config(req, None, false, connector)
    .await
    .map_err(|e| format!("连接失败: {e}"))?;
  Ok(stream)
}

async fn serve_rc(url: &str, token: &str, conn: RcConn) -> Result<(), String> {
  let stream = connect_ws(url, token).await?;
  let (mut write, mut read) = stream.split();
  let (tx, mut rx) = mpsc::unbounded_channel::<RcOut>();
  let bin_q = Arc::new(Mutex::new(std::collections::VecDeque::with_capacity(2)));
  let bin_notify = Arc::new(tokio::sync::Notify::new());
  conn.attach(Arc::new(WsTransport {
    tx,
    bin_q: Arc::clone(&bin_q),
    bin_notify: Arc::clone(&bin_notify),
  }));
  loop {
    tokio::select! {
      Some(msg) = rx.recv() => {
        match msg {
          RcOut::Text(t) => {
            write.send(Message::Text(t.into())).await.map_err(|e| format!("发送失败: {e}"))?;
          }
          RcOut::Close => {
            write.send(Message::Close(None)).await.map_err(|e| format!("发送失败: {e}"))?;
            return Ok(());
          }
        }
      }
      _ = bin_notify.notified() => {}
      incoming = read.next() => {
        match incoming {
          Some(Ok(Message::Text(t))) => conn.on_text(t.as_str()),
          Some(Ok(Message::Close(_))) | None => return Ok(()),
          Some(Ok(_)) => {}
          Some(Err(e)) => return Err(format!("读取失败: {e}")),
        }
      }
    }
    let frames: Vec<Vec<u8>> = {
      let Ok(mut q) = bin_q.lock() else { continue };
      q.drain(..).collect()
    };
    for data in frames {
      write.send(Message::Binary(data.into())).await.map_err(|e| format!("发送失败: {e}"))?;
    }
  }
}

struct AudioWsTransport {
  tx: mpsc::UnboundedSender<Message>,
}

impl AudioTransport for AudioWsTransport {
  fn send_text(&self, text: String) -> bool {
    self.tx.send(Message::Text(text.into())).is_ok()
  }
  fn send_binary(&self, data: Vec<u8>) -> bool {
    self.tx.send(Message::Binary(data.into())).is_ok()
  }
  fn close(&self) {
    let _ = self.tx.send(Message::Close(None));
  }
}

async fn serve_audio(url: &str, token: &str, conn: AudioConn) -> Result<(), String> {
  let stream = connect_ws(url, token).await?;
  let (mut write, mut read) = stream.split();
  let (tx, mut rx) = mpsc::unbounded_channel::<Message>();
  conn.attach(Arc::new(AudioWsTransport { tx }));
  loop {
    tokio::select! {
      Some(msg) = rx.recv() => {
        let closing = matches!(msg, Message::Close(_));
        write.send(msg).await.map_err(|e| format!("发送失败: {e}"))?;
        if closing {
          return Ok(());
        }
      }
      incoming = read.next() => {
        match incoming {
          Some(Ok(Message::Text(t))) => conn.on_text(t.as_str()),
          Some(Ok(Message::Binary(b))) => conn.on_binary(&b),
          Some(Ok(Message::Close(_))) | None => return Ok(()),
          Some(Ok(_)) => {}
          Some(Err(e)) => return Err(format!("读取失败: {e}")),
        }
      }
    }
  }
}

struct Config {
  url: String,
  token: String,
  device_id: String,
  workspace_root: String,
  hostname: String,
}

fn env_or(key: &str) -> Option<String> {
  std::env::var(key).ok().map(|s| s.trim().to_string()).filter(|s| !s.is_empty())
}

fn config_path() -> PathBuf {
  if let Some(p) = env_or("AUTOAI_CONFIG") {
    return PathBuf::from(p);
  }
  if let Some(home) = env_or("HOME").or_else(|| env_or("USERPROFILE")) {
    return PathBuf::from(home).join(".autoai").join("config.json");
  }
  PathBuf::from(".autoai").join("config.json")
}

fn load_file_config() -> Value {
  let path = config_path();
  match std::fs::read_to_string(&path) {
    // PowerShell 5.1 Set-Content -Encoding UTF8 会写 BOM，去掉后再解析。
    Ok(raw) => {
      let raw = raw.strip_prefix('\u{feff}').unwrap_or(&raw);
      serde_json::from_str(raw).unwrap_or(json!({}))
    }
    Err(_) => json!({}),
  }
}

fn cfg_str(file: &Value, env_key: &str, json_keys: &[&str]) -> String {
  if let Some(v) = env_or(env_key) {
    return v;
  }
  for k in json_keys {
    if let Some(v) = file.get(*k).and_then(|x| x.as_str()).map(str::trim).filter(|s| !s.is_empty()) {
      return v.to_string();
    }
  }
  String::new()
}

fn load_config() -> Config {
  let file = load_file_config();
  let url = cfg_str(&file, "AUTOAI_RUNTIME_URL", &["url"]);
  let token = cfg_str(&file, "AUTOAI_RUNTIME_TOKEN", &["token"]);
  let workspace_root = cfg_str(&file, "HOME", &["workspaceRoot", "workspace_root"]);
  if url.is_empty() || token.is_empty() {
    eprintln!("autoai-runtime: 需要 url/token（环境变量或 {}）", config_path().display());
    std::process::exit(2);
  }
  let device_id = match compute_device_id() {
    Ok(id) => id,
    Err(err) => {
      eprintln!("autoai-runtime: 无法计算 deviceId: {err}");
      std::process::exit(2);
    }
  };
  let workspace_root = if workspace_root.is_empty() {
    env_or("HOME")
      .or_else(|| env_or("USERPROFILE"))
      .unwrap_or_else(|| ".".into())
  } else {
    workspace_root
  };
  let hostname = hostname();
  Config {
    url,
    token,
    device_id,
    workspace_root,
    hostname,
  }
}

fn hostname() -> String {
  #[cfg(target_os = "android")]
  {
    android_hostname()
  }
  #[cfg(not(target_os = "android"))]
  {
    std::fs::read_to_string("/etc/hostname")
      .map(|s| s.trim().to_string())
      .unwrap_or_else(|_| {
        env_or("HOSTNAME")
          .or_else(|| env_or("COMPUTERNAME"))
          .unwrap_or_default()
      })
  }
}

#[cfg(target_os = "android")]
fn android_hostname() -> String {
  for (bin, arg) in [("getprop", "net.hostname"), ("getprop", "persist.sys.device_name")] {
    if let Ok(out) = std::process::Command::new(bin).arg(arg).output() {
      let s = String::from_utf8_lossy(&out.stdout).trim().to_string();
      if !s.is_empty() && s != "unknown" {
        return s;
      }
    }
  }
  env_or("HOSTNAME").unwrap_or_else(|| "android".into())
}

fn platform_backend() -> Option<Arc<dyn Backend>> {
  #[cfg(all(feature = "x11", target_os = "linux"))]
  {
    if env_or("DISPLAY").is_none() {
      return None;
    }
    // 云桌面 entrypoint 先起 Xvfb 再起本进程；短等 DISPLAY，避免竞态漏报 rc2。
    for _ in 0..20 {
      if autoai_runtime::rc::x11::X11Backend::display_available() {
        return Some(Arc::new(autoai_runtime::rc::x11::X11Backend::new()));
      }
      std::thread::sleep(Duration::from_millis(100));
    }
    return None;
  }
  #[cfg(target_os = "macos")]
  {
    return Some(Arc::new(autoai_runtime::rc::macos::MacBackend::new()));
  }
  #[cfg(windows)]
  {
    return Some(Arc::new(autoai_runtime::rc::windows::WindowsBackend::new()));
  }
  #[cfg(target_os = "android")]
  {
    return Some(Arc::new(autoai_runtime::rc::android::AndroidBackend::new()));
  }
  #[allow(unreachable_code)]
  None
}

/// 当前应上报的能力：Linux 在 DISPLAY 未设时从心跳去掉 rc2（不在事件循环里连 X）。
fn live_capabilities(has_backend: bool) -> Vec<&'static str> {
  let has_rc = {
    #[cfg(all(feature = "x11", target_os = "linux"))]
    {
      has_backend && env_or("DISPLAY").is_some()
    }
    #[cfg(not(all(feature = "x11", target_os = "linux")))]
    {
      has_backend
    }
  };
  #[cfg(target_os = "android")]
  {
    if has_rc {
      return vec!["rc2"];
    }
    return vec![];
  }
  #[cfg(not(target_os = "android"))]
  {
    let mut caps = vec!["exec", "fs", "pty", "proc", "search", "cursor", "git"];
    // Linux x11 制品可按需起虚拟桌面（runtime.desktop.ensure）。
    #[cfg(all(feature = "x11", target_os = "linux"))]
    {
      caps.push("desktop");
    }
    if has_rc {
      caps.push("rc2");
    }
    if AudioHost::available() {
      caps.push("audio");
    }
    // macOS / Windows：本机专用 Chrome。Linux：DISPLAY 可用且本机有 Chrome/autoai-chrome（含云桌面与按需桌面 ~/.local/bin）。
    #[cfg(any(target_os = "macos", target_os = "windows"))]
    {
      caps.push("cdp");
    }
    #[cfg(all(feature = "x11", target_os = "linux"))]
    {
      if has_rc && autoai_runtime::chrome::chrome_present() {
        caps.push("cdp");
      }
    }
    caps
  }
}

fn print_usage() {
  eprintln!(
    "autoai-runtime — 无头执行目标\n  (默认) 连接网关\n  --grant-rc          申请远控权限（辅助功能→屏幕录制，顺序）\n  --grant-rc-ax       仅申请辅助功能\n  --grant-rc-screen   仅申请屏幕录制\n  --check-rc-ax       检测辅助功能并写入 ~/.autoai/rc-status-ax\n  --check-rc-screen   检测屏幕录制并写入 ~/.autoai/rc-status-screen\n  --smoke-computer    本机跑一遍 listApps（不连网关，验收 Computer*）\n  --smoke-chrome      本机跑一遍 chrome.ensure（不连网关，验收 CDP）\n  --uninstall         卸载本机安装并清理授权\n  --help              说明"
  );
}

fn dispatch_cli() -> bool {
  let args: Vec<String> = std::env::args().skip(1).collect();
  if args.is_empty() {
    return false;
  }
  match args[0].as_str() {
    "--help" | "-h" => {
      print_usage();
      std::process::exit(0);
    }
    "--grant-rc" => {
      if let Err(err) = autoai_runtime::lifecycle::grant_rc_permissions() {
        eprintln!("autoai-runtime: 授权失败: {err}");
        std::process::exit(1);
      }
      std::process::exit(0);
    }
    "--grant-rc-ax" => {
      if let Err(err) = autoai_runtime::lifecycle::grant_rc_accessibility() {
        eprintln!("autoai-runtime: 辅助功能授权失败: {err}");
        std::process::exit(1);
      }
      std::process::exit(0);
    }
    "--grant-rc-screen" => {
      if let Err(err) = autoai_runtime::lifecycle::grant_rc_screen() {
        eprintln!("autoai-runtime: 屏幕录制授权失败: {err}");
        std::process::exit(1);
      }
      std::process::exit(0);
    }
    "--check-rc-ax" => {
      let ok = autoai_runtime::lifecycle::check_rc_accessibility();
      std::process::exit(if ok { 0 } else { 1 });
    }
    "--check-rc-screen" => {
      let ok = autoai_runtime::lifecycle::check_rc_screen();
      std::process::exit(if ok { 0 } else { 1 });
    }
    "--smoke-computer" => {
      let Some(backend) = platform_backend() else {
        eprintln!("autoai-runtime: 无远控 Backend，无法 Computer");
        std::process::exit(1);
      };
      let dialer = Arc::new(NoopDialer);
      let rc = RcHost::new(backend, dialer);
      // 直接走与 runtime.computer.action 相同路径
      let out = Arc::new(SmokeOut {
        tx: std::sync::Mutex::new(None),
      });
      autoai_runtime::computer::handle(
        out.clone(),
        &rc,
        &json!({"requestId": "smoke", "action": "listApps", "args": {}}),
      );
      for _ in 0..100 {
        if let Some(msg) = out.tx.lock().ok().and_then(|g| g.clone()) {
          println!("{}", serde_json::to_string_pretty(&msg).unwrap_or_default());
          let ok = msg.get("ok").and_then(|v| v.as_bool()).unwrap_or(false);
          std::process::exit(if ok { 0 } else { 1 });
        }
        std::thread::sleep(Duration::from_millis(50));
      }
      eprintln!("autoai-runtime: smoke-computer timeout");
      std::process::exit(1);
    }
    "--smoke-chrome" => {
      match autoai_runtime::chrome::ensure_chrome() {
        Ok(port) => {
          println!("{{\"ok\":true,\"port\":{port}}}");
          std::process::exit(0);
        }
        Err(err) => {
          eprintln!("autoai-runtime: smoke-chrome failed: {err}");
          std::process::exit(1);
        }
      }
    }
    "--uninstall" => {
      if let Err(err) = autoai_runtime::lifecycle::self_uninstall() {
        eprintln!("autoai-runtime: 卸载失败: {err}");
        std::process::exit(1);
      }
      eprintln!("autoai-runtime: uninstalled");
      std::process::exit(0);
    }
    other => {
      eprintln!("autoai-runtime: unknown argument {other}");
      print_usage();
      std::process::exit(2);
    }
  }
}

fn ignore_sigpipe() {
  #[cfg(unix)]
  unsafe {
    libc::signal(libc::SIGPIPE, libc::SIG_IGN);
  }
}

/// 连接被网关按作废令牌拒绝（HTTP 401）。其它断开继续重连。
fn token_rejected(err: &str) -> bool {
  let lower = err.to_ascii_lowercase();
  lower.contains("http error: 401") || lower.contains("401 unauthorized")
}

#[tokio::main]
async fn main() {
  ignore_sigpipe();
  if dispatch_cli() {
    return;
  }
  let cfg = load_config();
  let out = Arc::new(WsOutbound { tx: RwLock::new(None) });
  let dialer_impl = Arc::new(WsDialer {
    url: cfg.url.clone(),
    token: cfg.token.clone(),
    rt: tokio::runtime::Handle::current(),
  });
  let dialer: Arc<dyn RcDialer> = dialer_impl.clone();
  let audio_dialer: Arc<dyn AudioDialer> = dialer_impl;
  let runtime = if let Some(backend) = platform_backend() {
    Arc::new(Runtime::with_rc(out.clone(), RcHost::new(backend, dialer.clone()), dialer.clone()))
  } else {
    let rt = Arc::new(Runtime::new(out.clone()));
    rt.set_dialer(dialer.clone());
    rt
  };
  if AudioHost::available() {
    runtime.set_audio(AudioHost::new(audio_dialer));
  }
  // 网关重启期间连接失败会叠退避；上限过大时，网关已恢复仍要空等数秒才重连。
  // 正常断线用 1s 起跳，封顶 2s，避免部署后首轮 turn.started 卡在「等设备」。
  let mut backoff = Duration::from_secs(1);
  loop {
    match serve(&cfg, &out, &runtime).await {
      Ok(()) => backoff = Duration::from_secs(1),
      Err(err) => {
        eprintln!("autoai-runtime: {err}");
        // 令牌已废：停常驻，避免 401 空转；不在这里清 TCC。
        if token_rejected(&err) {
          autoai_runtime::lifecycle::stop_resident_and_exit();
        }
      }
    }
    *out.tx.write().expect("outbound lock") = None;
    runtime.close_all();
    tokio::time::sleep(backoff).await;
    backoff = (backoff * 2).min(Duration::from_secs(2));
  }
}

async fn serve(cfg: &Config, out: &Arc<WsOutbound>, runtime: &Arc<Runtime>) -> Result<(), String> {
  let stream = connect_ws(&cfg.url, &cfg.token).await.map_err(|e| format!("连接网关失败: {e}"))?;
  let caps = live_capabilities(runtime.has_rc());
  eprintln!("autoai-runtime: connected deviceId={} caps={:?}", cfg.device_id, caps);
  let (mut write, mut read) = stream.split();
  let (tx, mut rx) = mpsc::unbounded_channel::<String>();
  *out.tx.write().expect("outbound lock") = Some(tx.clone());

  // 写独立出去：CDP / PTY / 截图回包走同一条控制面时，select 里 write.send 会占住任务，
  // 下行（心跳 ack、RPC）堆在套接字里把窗口打满，网关侧表现为心跳超时。
  let writer = tokio::spawn(async move {
    while let Some(text) = rx.recv().await {
      if write.send(Message::Text(text.into())).await.is_err() {
        break;
      }
    }
  });

  let mut heartbeat = tokio::time::interval(HEARTBEAT);
  heartbeat.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Delay);
  heartbeat.tick().await;
  let mut beats: u32 = 0;
  let result = loop {
    tokio::select! {
      _ = heartbeat.tick() => {
        let caps = live_capabilities(runtime.has_rc());
        let _ = tx.send(device_message(cfg, &caps, "device.heartbeat").to_string());
        beats = beats.wrapping_add(1);
        if beats % UPDATE_CHECK_EVERY == 0 {
          autoai_runtime::update::spawn_check(cfg.url.clone(), cfg.token.clone(), false);
        }
      }
      incoming = read.next() => {
        let text = match incoming {
          Some(Ok(Message::Text(t))) => t.to_string(),
          Some(Ok(Message::Binary(b))) => String::from_utf8_lossy(&b).into_owned(),
          Some(Ok(Message::Close(_))) | None => break Ok(()),
          Some(Ok(_)) => continue,
          Some(Err(e)) => break Err(format!("读取失败: {e}")),
        };
        let Ok(obj) = serde_json::from_str::<Value>(&text) else { continue };
        match obj.get("type").and_then(|v| v.as_str()).unwrap_or("") {
          "device.ready" => {
            let caps = live_capabilities(runtime.has_rc());
            let _ = tx.send(device_message(cfg, &caps, "device.register").to_string());
            autoai_runtime::update::spawn_check(cfg.url.clone(), cfg.token.clone(), false);
          }
          "runtime.self_update" => {
            let request_id = obj.get("requestId").and_then(|v| v.as_str()).unwrap_or("");
            let _ = tx.send(json!({
              "type": "runtime.self_update.result",
              "requestId": request_id,
              "ok": true,
              "message": "updating",
            }).to_string());
            autoai_runtime::update::spawn_check(cfg.url.clone(), cfg.token.clone(), true);
          }
          "device.error" => {
            let msg = obj.get("message").and_then(|v| v.as_str()).unwrap_or("");
            eprintln!("autoai-runtime: 网关拒绝: {msg}");
            // 令牌作废：停常驻；清权限只走 runtime.self_uninstall。
            if msg.to_ascii_lowercase().contains("revoked") {
              autoai_runtime::lifecycle::stop_resident_and_exit();
            }
          }
          _ => {
            runtime.handle_msg(&obj);
          }
        }
      }
    }
  };
  writer.abort();
  let _ = writer.await;
  result
}

fn device_message(cfg: &Config, caps: &[&str], typ: &str) -> Value {
  json!({
    "type": typ,
    "clientKind": CLIENT_KIND,
    "deviceId": cfg.device_id,
    "os": std::env::consts::OS,
    "arch": autoai_runtime::update::artifact_arch(),
    "version": autoai_runtime::update::package_version(),
    "hostname": cfg.hostname,
    "workspaceRoot": cfg.workspace_root,
    "capabilities": caps,
  })
}

#[cfg(test)]
mod tests {
  use super::{rc_url, token_rejected};

  #[test]
  fn rc_url_keeps_user_query() {
    assert_eq!(
      rc_url("ws://10.0.0.1:8765/ws/device?userId=u1", "/ws/device/rc?sid=abc").as_deref(),
      Some("ws://10.0.0.1:8765/ws/device/rc?sid=abc&userId=u1")
    );
  }

  #[test]
  fn token_rejected_matches_http_401_only() {
    assert!(token_rejected("连接失败: HTTP error: 401 Unauthorized"));
    assert!(token_rejected("HTTP error: 401 Unauthorized"));
    assert!(!token_rejected("连接失败: connection reset"));
    assert!(!token_rejected("读取失败: closed"));
    assert!(!token_rejected("proxy unauthorized html"));
  }
}
