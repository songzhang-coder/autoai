//! 采集像素 → 按最长边缩放（区域平均）→ JPEG。

/// 像素字节序。
#[derive(Clone, Copy, PartialEq, Eq)]
pub enum PixelOrder {
  Bgra,
  Rgba,
}

/// ComputerGetState 截图最长边，与 Browser* 同一平面；click x,y 落在这张图上。
pub const SHOT_MAX_EDGE: u32 = 1024;

/// 安卓列表滚动：正 dy 看下面的内容，手指上滑。返回 (终点 y, 时长 ms)。
pub fn touch_scroll(y: i32, h: i32, dy: i32) -> (i32, i32) {
  if dy == 0 {
    return (y, 0);
  }
  let h = h.max(80);
  let steps = dy.abs().clamp(1, 8);
  let dist = ((h / 5) * steps).max(80);
  let y2 = (y - dist * dy.signum()).clamp(0, h - 1);
  (y2, 280 + 40 * steps)
}

/// 按最长边不超过 max_edge 等比计算输出尺寸；max_edge 为 0 时保持原尺寸。
pub fn fit(width: u32, height: u32, max_edge: u32) -> (u32, u32) {
  let edge = width.max(height);
  if max_edge == 0 || edge <= max_edge || edge == 0 {
    return (width.max(1), height.max(1));
  }
  let scale = max_edge as f64 / edge as f64;
  (((width as f64 * scale).round() as u32).max(1), ((height as f64 * scale).round() as u32).max(1))
}

/// 32 位像素缓冲缩放为 RGB；stride 为每行字节数。
pub fn scale_to_rgb(src: &[u8], width: u32, height: u32, stride: usize, order: PixelOrder, out_w: u32, out_h: u32) -> Vec<u8> {
  let (w, h, ow, oh) = (width as usize, height as usize, out_w as usize, out_h as usize);
  let (ri, bi) = match order {
    PixelOrder::Bgra => (2, 0),
    PixelOrder::Rgba => (0, 2),
  };
  let mut out = vec![0u8; ow * oh * 3];
  if w == 0 || h == 0 {
    return out;
  }
  if ow == w && oh == h {
    for y in 0..h {
      let row = y * stride;
      for x in 0..w {
        let s = row + x * 4;
        if s + 3 > src.len() {
          break;
        }
        let d = (y * w + x) * 3;
        out[d] = src[s + ri];
        out[d + 1] = src[s + 1];
        out[d + 2] = src[s + bi];
      }
    }
    return out;
  }
  for oy in 0..oh {
    let y0 = oy * h / oh;
    let y1 = ((oy + 1) * h / oh).max(y0 + 1).min(h);
    for ox in 0..ow {
      let x0 = ox * w / ow;
      let x1 = ((ox + 1) * w / ow).max(x0 + 1).min(w);
      let (mut r, mut g, mut b, mut n) = (0u32, 0u32, 0u32, 0u32);
      for y in y0..y1 {
        let row = y * stride;
        for x in x0..x1 {
          let s = row + x * 4;
          if s + 3 > src.len() {
            continue;
          }
          r += src[s + ri] as u32;
          g += src[s + 1] as u32;
          b += src[s + bi] as u32;
          n += 1;
        }
      }
      if n > 0 {
        let d = (oy * ow + ox) * 3;
        out[d] = (r / n) as u8;
        out[d + 1] = (g / n) as u8;
        out[d + 2] = (b / n) as u8;
      }
    }
  }
  out
}

pub fn encode_jpeg(rgb: &[u8], width: u32, height: u32, quality: u8) -> Result<Vec<u8>, String> {
  let mut out = Vec::with_capacity((width * height / 4) as usize);
  let enc = jpeg_encoder::Encoder::new(&mut out, quality);
  enc
    .encode(
      rgb,
      u16::try_from(width).map_err(|_| "width")?,
      u16::try_from(height).map_err(|_| "height")?,
      jpeg_encoder::ColorType::Rgb,
    )
    .map_err(|e| format!("jpeg: {e}"))?;
  Ok(out)
}

/// 一步完成缩放与编码，返回 (jpeg, 宽, 高)。
pub fn to_jpeg(src: &[u8], width: u32, height: u32, stride: usize, order: PixelOrder, max_edge: u32, quality: u8) -> Result<(Vec<u8>, u32, u32), String> {
  let (ow, oh) = fit(width, height, max_edge);
  let rgb = scale_to_rgb(src, width, height, stride, order, ow, oh);
  Ok((encode_jpeg(&rgb, ow, oh, quality)?, ow, oh))
}

#[cfg(test)]
mod tests {
  use super::*;

  #[test]
  fn fit_keeps_ratio() {
    assert_eq!(fit(2880, 1800, 1600), (1600, 1000));
    assert_eq!(fit(1280, 800, 1600), (1280, 800));
    assert_eq!(fit(1080, 2400, 1280), (576, 1280));
    assert_eq!(fit(2560, 1440, SHOT_MAX_EDGE), (1024, 576));
  }

  #[test]
  fn shot_coords_map_onto_device() {
    let (sw, sh) = fit(2560, 1440, SHOT_MAX_EDGE);
    let nx = 100.0 / sw as f64;
    let ny = 50.0 / sh as f64;
    let dx = (nx * 2559.0).round() as i32;
    let dy = (ny * 1439.0).round() as i32;
    assert!((dx - 250).abs() <= 1, "dx={dx}");
    assert!((dy - 125).abs() <= 1, "dy={dy}");
  }

  #[test]
  fn touch_scroll_down_moves_finger_up() {
    let (y2, dur) = touch_scroll(720, 1440, 5);
    assert!(y2 < 720, "y2={y2}");
    assert!(dur >= 280);
  }

  #[test]
  fn scale_averages_bgra() {
    let src = [0u8, 0, 255, 255, 0, 0, 255, 255, 255, 0, 0, 255, 255, 0, 0, 255];
    let rgb = scale_to_rgb(&src, 2, 2, 8, PixelOrder::Bgra, 1, 1);
    assert_eq!(rgb, vec![127, 0, 127]);
    let jpeg = to_jpeg(&src, 2, 2, 8, PixelOrder::Bgra, 0, 80).unwrap();
    assert_eq!(&jpeg.0[..2], &[0xff, 0xd8]);
  }
}
