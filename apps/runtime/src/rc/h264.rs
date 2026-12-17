//! 人机远控 H.264 软编（openh264）；硬编不可用时的跨平台兜底。
//! 输出 Annex-B（带 start code 的 NAL 拼接），供浏览器 WebCodecs 解码。

use openh264::encoder::{
  BitRate, Complexity, Encoder, EncoderConfig, FrameRate, FrameType, IntraFramePeriod,
  RateControlMode, SpsPpsStrategy, UsageType,
};
use openh264::formats::{RgbSliceU8, YUVBuffer};
use openh264::OpenH264API;
use std::sync::Mutex;

/// 保证偶数边长（openh264 要求）。
pub fn even_dim(n: u32) -> u32 {
  (n & !1).max(2)
}

pub struct H264Enc {
  inner: Mutex<Option<State>>,
}

struct State {
  encoder: Encoder,
  width: u32,
  height: u32,
  bitrate_kbps: u32,
  force_idr: bool,
}

impl Default for H264Enc {
  fn default() -> Self {
    Self::new()
  }
}

impl H264Enc {
  pub fn new() -> Self {
    Self { inner: Mutex::new(None) }
  }

  pub fn reset(&self) {
    if let Ok(mut g) = self.inner.lock() {
      *g = None;
    }
  }

  pub fn request_idr(&self) {
    if let Ok(mut g) = self.inner.lock() {
      if let Some(s) = g.as_mut() {
        s.force_idr = true;
      }
    }
  }

  /// 将 RGB888 编成 Annex-B；返回 (payload, is_keyframe)。
  pub fn encode(&self, rgb: &[u8], width: u32, height: u32, bitrate_kbps: u32) -> Result<(Vec<u8>, bool), String> {
    let w = even_dim(width);
    let h = even_dim(height);
    if rgb.len() < (width * height * 3) as usize {
      return Err("rgb 长度不足".into());
    }
    // 非偶数时裁到 even 区域。
    let slice = if w == width && h == height {
      rgb.to_vec()
    } else {
      let mut out = vec![0u8; (w * h * 3) as usize];
      for y in 0..h {
        let src = (y * width * 3) as usize;
        let dst = (y * w * 3) as usize;
        let n = (w * 3) as usize;
        out[dst..dst + n].copy_from_slice(&rgb[src..src + n]);
      }
      out
    };

    let kbps = bitrate_kbps.clamp(350, 6_000);
    let mut guard = self.inner.lock().map_err(|_| "h264 lock".to_string())?;
    let need_new = match guard.as_ref() {
      None => true,
      // 码率随清晰度档变化：差一截就重建，否则一直用首次码率会糊。
      Some(s) => {
        s.width != w
          || s.height != h
          || s.bitrate_kbps.abs_diff(kbps) > (s.bitrate_kbps / 5).max(400)
      }
    };
    if need_new {
      let api = OpenH264API::from_source();
      // 屏内容、低复杂度；允许跳帧才能真正按码率控（openh264 约束）。
      let config = EncoderConfig::new()
        .bitrate(BitRate::from_bps(kbps * 1000))
        .rate_control_mode(RateControlMode::Bitrate)
        .usage_type(UsageType::ScreenContentRealTime)
        .complexity(Complexity::Low)
        .skip_frames(true)
        .max_frame_rate(FrameRate::from_hz(30.0))
        .sps_pps_strategy(SpsPpsStrategy::IncreasingId)
        .intra_frame_period(IntraFramePeriod::from_num_frames(45));
      let encoder = Encoder::with_api_config(api, config).map_err(|e| format!("h264 init: {e}"))?;
      *guard = Some(State {
        encoder,
        width: w,
        height: h,
        bitrate_kbps: kbps,
        force_idr: true,
      });
    }
    let state = guard.as_mut().expect("h264 state");
    if state.force_idr {
      let _ = state.encoder.force_intra_frame();
      state.force_idr = false;
    }
    let rgb_src = RgbSliceU8::new(&slice, (w as usize, h as usize));
    let yuv = YUVBuffer::from_rgb_source(rgb_src);
    let bitstream = state.encoder.encode(&yuv).map_err(|e| format!("h264 encode: {e}"))?;
    let key = matches!(bitstream.frame_type(), FrameType::IDR | FrameType::I);
    let mut out = Vec::with_capacity(bitstream.to_vec().len());
    // EncodedBitStream::write_vec 写出完整 Annex-B。
    bitstream.write_vec(&mut out);
    Ok((out, key))
  }
}

/// JPEG quality(30–95) → 屏内容码率 kbps；档位之间要拉开，避免全顶到上限看不出差别。
pub fn bitrate_for(quality: u8, width: u32, height: u32, fps: u32) -> u32 {
  let mp = (width as u64).saturating_mul(height as u64) / 10_000; // 1280×800 → 102
  let q = quality.clamp(30, 95) as u64;
  let fps = fps.max(1) as u64;
  // 1280×800：q45@10fps ≈ 1.1Mbps；q92@24fps ≈ 5.6Mbps。
  (mp.saturating_mul(q).saturating_mul(fps) / 40).clamp(350, 6_000) as u32
}
