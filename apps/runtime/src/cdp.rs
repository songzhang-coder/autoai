//! 本机 CDP 中继：HTTP 探测/开页 + WebSocket 帧桥接给网关。
//! 每座桥一个 IO 线程独占 socket；下发只投递到该线程的写通道。

use crate::chrome;
use crate::Outbound;
use base64::{engine::general_purpose::STANDARD as B64, Engine};
use serde_json::{json, Value};
use std::collections::HashMap;
use std::net::TcpStream;
use std::sync::mpsc::{self, Sender};
use std::sync::{Arc, Mutex};
use std::thread;
use std::time::Duration;
use tungstenite::{client::IntoClientRequest, stream::MaybeTlsStream, Message, WebSocket};

type WsStream = WebSocket<MaybeTlsStream<TcpStream>>;

enum BridgeOut {
  Text(Vec<u8>),
  Close,
}

struct Bridge {
  tx: Sender<BridgeOut>,
}

static BRIDGES: Mutex<Option<HashMap<String, Arc<Bridge>>>> = Mutex::new(None);

fn bridges() -> std::sync::MutexGuard<'static, Option<HashMap<String, Arc<Bridge>>>> {
  let mut g = BRIDGES.lock().expect("cdp bridges");
  if g.is_none() {
    *g = Some(HashMap::new());
  }
  g
}

/// 处理 `runtime.cdp.*`。
pub fn handle(out: Arc<dyn Outbound>, obj: &Value) {
  let typ = obj.get("type").and_then(|v| v.as_str()).unwrap_or("");
  match typ {
    "runtime.cdp.http" => handle_http(out, obj),
    "runtime.cdp.ws.open" => handle_ws_open(out, obj),
    "runtime.cdp.ws.send" => handle_ws_send(obj),
    "runtime.cdp.ws.close" => handle_ws_close(obj),
    _ => {}
  }
}

fn handle_http(out: Arc<dyn Outbound>, obj: &Value) {
  let request_id = crate::str_field(obj, "requestId");
  let method = crate::str_field(obj, "method").to_uppercase();
  let path = crate::str_field(obj, "path");
  let port = obj
    .get("port")
    .and_then(|v| v.as_u64())
    .unwrap_or(chrome::CDP_PORT as u64) as u16;
  thread::spawn(move || {
    let result = cdp_http(&method, port, &path);
    out.send(json!({
      "type": "runtime.cdp.http.result",
      "requestId": request_id,
      "ok": result.get("ok").and_then(|v| v.as_bool()).unwrap_or(false),
      "status": result.get("status").cloned().unwrap_or(json!(0)),
      "body": result.get("body").cloned().unwrap_or(json!("")),
      "message": result.get("message").cloned().unwrap_or(json!("")),
    }));
  });
}

fn cdp_http(method: &str, port: u16, path: &str) -> Value {
  let path = if path.starts_with('/') {
    path.to_string()
  } else {
    format!("/{path}")
  };
  let url = format!("http://127.0.0.1:{port}{path}");
  match chrome::http_exchange(method, &url, None) {
    Ok((status, body)) => json!({
      "ok": status > 0 && status < 400,
      "status": status,
      "body": body,
    }),
    Err(message) => json!({ "ok": false, "message": message }),
  }
}

fn handle_ws_open(out: Arc<dyn Outbound>, obj: &Value) {
  let request_id = crate::str_field(obj, "requestId");
  let bridge_id = crate::str_field(obj, "bridgeId");
  let url = crate::str_field(obj, "url");
  thread::spawn(move || {
    match open_bridge(&bridge_id, &url, out.clone()) {
      Ok(()) => {
        out.send(json!({
          "type": "runtime.cdp.ws.result",
          "requestId": request_id,
          "ok": true,
          "bridgeId": bridge_id,
        }));
      }
      Err(err) => {
        out.send(json!({
          "type": "runtime.cdp.ws.result",
          "requestId": request_id,
          "ok": false,
          "message": err,
          "bridgeId": bridge_id,
        }));
      }
    }
  });
}

fn open_bridge(bridge_id: &str, url: &str, out: Arc<dyn Outbound>) -> Result<(), String> {
  let req = url
    .into_client_request()
    .map_err(|e| format!("cdp ws url: {e}"))?;
  let (mut ws, _resp) = tungstenite::connect(req).map_err(|e| format!("cdp ws connect: {e}"))?;
  set_ws_read_timeout(&ws, Duration::from_millis(200));

  let (tx, rx) = mpsc::channel::<BridgeOut>();
  let bridge = Arc::new(Bridge { tx });
  bridges()
    .as_mut()
    .unwrap()
    .insert(bridge_id.to_string(), bridge);

  let bridge_id = bridge_id.to_string();
  thread::spawn(move || {
    loop {
      while let Ok(msg) = rx.try_recv() {
        match msg {
          BridgeOut::Text(raw) => {
            let text = String::from_utf8_lossy(&raw).into_owned();
            if ws.write(Message::Text(text.into())).is_err() || ws.flush().is_err() {
              push_closed(&out, &bridge_id);
              return;
            }
          }
          BridgeOut::Close => {
            let _ = ws.close(None);
            push_closed(&out, &bridge_id);
            return;
          }
        }
      }
      match ws.read() {
        Ok(Message::Text(t)) => {
          out.send(json!({
            "type": "runtime.cdp.ws.message",
            "bridgeId": bridge_id,
            "data": B64.encode(t.as_bytes()),
          }));
        }
        Ok(Message::Binary(b)) => {
          out.send(json!({
            "type": "runtime.cdp.ws.message",
            "bridgeId": bridge_id,
            "data": B64.encode(&b),
          }));
        }
        Ok(Message::Ping(_)) | Ok(Message::Pong(_)) | Ok(Message::Frame(_)) => {}
        Ok(Message::Close(_)) => {
          push_closed(&out, &bridge_id);
          return;
        }
        Err(err) => {
          if is_read_timeout(&err) {
            continue;
          }
          push_closed(&out, &bridge_id);
          return;
        }
      }
    }
  });
  Ok(())
}

fn set_ws_read_timeout(ws: &WsStream, timeout: Duration) {
  if let MaybeTlsStream::Plain(stream) = ws.get_ref() {
    let _ = stream.set_read_timeout(Some(timeout));
  }
}

fn is_read_timeout(err: &tungstenite::Error) -> bool {
  match err {
    tungstenite::Error::Io(io) => {
      matches!(
        io.kind(),
        std::io::ErrorKind::WouldBlock | std::io::ErrorKind::TimedOut
      )
    }
    _ => false,
  }
}

fn push_closed(out: &Arc<dyn Outbound>, bridge_id: &str) {
  bridges().as_mut().unwrap().remove(bridge_id);
  out.send(json!({
    "type": "runtime.cdp.ws.closed",
    "bridgeId": bridge_id,
  }));
}

fn handle_ws_send(obj: &Value) {
  let bridge_id = crate::str_field(obj, "bridgeId");
  let data = crate::str_field(obj, "data");
  let Ok(raw) = B64.decode(data.as_bytes()) else {
    return;
  };
  let Some(bridge) = bridges().as_ref().and_then(|m| m.get(&bridge_id).cloned()) else {
    return;
  };
  let _ = bridge.tx.send(BridgeOut::Text(raw));
}

fn handle_ws_close(obj: &Value) {
  let bridge_id = crate::str_field(obj, "bridgeId");
  let Some(bridge) = bridges().as_mut().unwrap().remove(&bridge_id) else {
    return;
  };
  let _ = bridge.tx.send(BridgeOut::Close);
}
