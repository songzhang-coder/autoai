//! cpal 采集/播放：Stream 留在专用线程（macOS Stream 非 Send）。

use cpal::traits::{DeviceTrait, HostTrait, StreamTrait};
use cpal::{SampleFormat, StreamConfig};
use std::sync::mpsc::{self, Sender};
use std::thread;

enum Cmd {
  Play(Vec<u8>),
  Stop,
}

pub struct Handle {
  tx: Sender<Cmd>,
}

impl Handle {
  pub fn write_playback(&self, pcm: Vec<u8>) {
    let _ = self.tx.send(Cmd::Play(pcm));
  }

  pub fn close(self) {
    let _ = self.tx.send(Cmd::Stop);
  }
}

fn alnum_key(s: &str) -> String {
  s.chars()
    .filter(|c| c.is_ascii_alphanumeric())
    .map(|c| c.to_ascii_lowercase())
    .collect()
}

/// Linux ALSA 名为 `hw:CARD=AutoAISpeaker,DEV=1`；通式产品名是 `AutoAI Speaker`。
/// 会议扬声器播 DEV=0 → runtime 须采 DEV=1；runtime 播麦克 DEV=0 → 会议采 DEV=1。
fn device_rank(label: &str, needle: &str, input: bool) -> i32 {
  let low = label.to_ascii_lowercase();
  let key = alnum_key(label);
  let want = alnum_key(needle);
  if want.is_empty() {
    return 0;
  }
  if !key.contains(&want) && !low.contains(&needle.to_ascii_lowercase()) {
    return -1;
  }
  let mut score = 10;
  // 优先 plughw（可重采样），再 hw，避开 dmix/dsnoop/sysdefault 等别名抢第一名。
  if low.starts_with("plughw:") {
    score += 40;
  } else if low.starts_with("hw:") {
    score += 30;
  } else if low == "pulse" || low == "default" {
    score += 5;
  }
  let want_speaker = want.contains("speaker");
  let want_mic = want.contains("mic");
  if input && want_speaker {
    if low.contains("dev=1") {
      score += 20;
    } else if low.contains("dev=0") {
      score -= 10;
    }
  }
  if !input && want_mic {
    if low.contains("dev=0") {
      score += 20;
    } else if low.contains("dev=1") {
      score -= 10;
    }
  }
  score
}

fn find_device(host: &cpal::Host, name: &str, input: bool) -> Result<cpal::Device, String> {
  let needle = name.trim();
  let iter: Box<dyn Iterator<Item = cpal::Device>> = if input {
    Box::new(
      host
        .input_devices()
        .map_err(|e| format!("list input devices: {e}"))?,
    )
  } else {
    Box::new(
      host
        .output_devices()
        .map_err(|e| format!("list output devices: {e}"))?,
    )
  };
  let mut names = Vec::new();
  let mut best: Option<(i32, cpal::Device)> = None;
  for d in iter {
    let label = d.description().map(|desc| desc.name().to_string()).unwrap_or_default();
    names.push(label.clone());
    if needle.is_empty() {
      return Ok(d);
    }
    let rank = device_rank(&label, needle, input);
    if rank < 0 {
      continue;
    }
    match &best {
      None => best = Some((rank, d)),
      Some((best_rank, _)) if rank > *best_rank => best = Some((rank, d)),
      _ => {}
    }
  }
  if let Some((_, d)) = best {
    return Ok(d);
  }
  if needle.is_empty() {
    return if input {
      host
        .default_input_device()
        .ok_or_else(|| "无默认采集设备".into())
    } else {
      host
        .default_output_device()
        .ok_or_else(|| "无默认播放设备".into())
    };
  }
  Err(format!(
    "找不到{}设备 {needle:?}；可用: {}",
    if input { "采集" } else { "播放" },
    names.into_iter().take(12).collect::<Vec<_>>().join(", ")
  ))
}

pub fn open(
  capture_name: &str,
  playback_name: &str,
  sample_rate: u32,
  on_capture: impl FnMut(Vec<u8>) + Send + 'static,
) -> Result<Handle, String> {
  let capture_name = capture_name.to_string();
  let playback_name = playback_name.to_string();
  let rate = if sample_rate == 0 { 48000 } else { sample_rate };
  let (tx, rx) = mpsc::channel::<Cmd>();
  let (ready_tx, ready_rx) = mpsc::channel::<Result<(), String>>();

  thread::Builder::new()
    .name("autoai-audio".into())
    .spawn(move || {
      let mut on_capture = on_capture;
      let result = (|| -> Result<(), String> {
        let host = cpal::default_host();
        let cap_dev = find_device(&host, &capture_name, true)?;
        let play_dev = find_device(&host, &playback_name, false)?;
        let cap_cfg = StreamConfig {
          channels: 1,
          sample_rate: rate,
          buffer_size: cpal::BufferSize::Default,
        };
        let play_cfg = cap_cfg.clone();

        let play_buf = std::sync::Arc::new(std::sync::Mutex::new(Vec::<u8>::new()));
        let play_buf2 = play_buf.clone();

        let cap_stream = match cap_dev.default_input_config().map(|c| c.sample_format()) {
          Ok(SampleFormat::I16) => cap_dev
            .build_input_stream(
              cap_cfg,
              move |data: &[i16], _| {
                let mut pcm = Vec::with_capacity(data.len() * 2);
                for &v in data {
                  pcm.push((v & 0xff) as u8);
                  pcm.push(((v >> 8) & 0xff) as u8);
                }
                on_capture(pcm);
              },
              |err| eprintln!("autoai-runtime: capture err {err}"),
              None,
            )
            .map_err(|e| format!("build capture: {e}"))?,
          _ => cap_dev
            .build_input_stream(
              cap_cfg,
              move |data: &[f32], _| {
                let mut pcm = Vec::with_capacity(data.len() * 2);
                for &s in data {
                  let v = (s.clamp(-1.0, 1.0) * 32767.0).round() as i16;
                  pcm.push((v & 0xff) as u8);
                  pcm.push(((v >> 8) & 0xff) as u8);
                }
                on_capture(pcm);
              },
              |err| eprintln!("autoai-runtime: capture err {err}"),
              None,
            )
            .map_err(|e| format!("build capture: {e}"))?,
        };

        let play_stream = play_dev
          .build_output_stream(
            play_cfg,
            move |data: &mut [f32], _| {
              let need = data.len() * 2;
              let mut buf = vec![0u8; need];
              if let Ok(mut g) = play_buf2.lock() {
                let n = need.min(g.len());
                buf[..n].copy_from_slice(&g[..n]);
                g.drain(..n);
              }
              for i in 0..data.len() {
                let lo = buf[i * 2] as i16;
                let hi = buf[i * 2 + 1] as i16;
                let s = lo | (hi << 8);
                data[i] = (s as f32) / 32768.0;
              }
            },
            |err| eprintln!("autoai-runtime: playback err {err}"),
            None,
          )
          .map_err(|e| format!("build playback: {e}"))?;

        cap_stream.play().map_err(|e| format!("start capture: {e}"))?;
        play_stream.play().map_err(|e| format!("start playback: {e}"))?;
        let _ = ready_tx.send(Ok(()));

        while let Ok(cmd) = rx.recv() {
          match cmd {
            Cmd::Play(pcm) => {
              if let Ok(mut g) = play_buf.lock() {
                if g.len() > 48000 * 2 {
                  g.clear();
                }
                g.extend_from_slice(&pcm);
              }
            }
            Cmd::Stop => break,
          }
        }
        drop(cap_stream);
        drop(play_stream);
        Ok(())
      })();
      if let Err(err) = &result {
        let _ = ready_tx.send(Err(err.clone()));
      }
    })
    .map_err(|e| format!("spawn audio thread: {e}"))?;

  match ready_rx.recv().map_err(|e| format!("audio thread: {e}"))? {
    Ok(()) => Ok(Handle { tx }),
    Err(err) => Err(err),
  }
}
