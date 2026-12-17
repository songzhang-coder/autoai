//! Windows DXGI Desktop Duplication 采屏；失败由调用方回退 GDI。

use super::RcError;
use std::mem::ManuallyDrop;
use windows::core::Interface;
use windows::Win32::Foundation::HMODULE;
use windows::Win32::Graphics::Direct3D::{D3D_DRIVER_TYPE_UNKNOWN, D3D_FEATURE_LEVEL_11_0};
use windows::Win32::Graphics::Direct3D11::{
  D3D11CreateDevice, ID3D11Device, ID3D11DeviceContext, ID3D11Texture2D, D3D11_CPU_ACCESS_READ,
  D3D11_MAPPED_SUBRESOURCE, D3D11_MAP_READ, D3D11_SDK_VERSION, D3D11_USAGE_STAGING,
  D3D11_CREATE_DEVICE_BGRA_SUPPORT, D3D11_TEXTURE2D_DESC,
};
use windows::Win32::Graphics::Dxgi::Common::{
  DXGI_FORMAT_B8G8R8A8_UNORM, DXGI_MODE_ROTATION, DXGI_SAMPLE_DESC,
};
use windows::Win32::Graphics::Dxgi::{
  CreateDXGIFactory1, IDXGIFactory1, IDXGIOutput1, IDXGIOutputDuplication, IDXGIResource,
  DXGI_ERROR_ACCESS_LOST, DXGI_ERROR_WAIT_TIMEOUT, DXGI_OUTDUPL_FRAME_INFO,
  DXGI_USAGE_RENDER_TARGET_OUTPUT,
};

pub struct DxgiCapture {
  _device: ID3D11Device,
  ctx: ID3D11DeviceContext,
  dup: IDXGIOutputDuplication,
  width: u32,
  height: u32,
  staging: Option<ID3D11Texture2D>,
}

impl DxgiCapture {
  pub fn open() -> Result<Self, RcError> {
    unsafe {
      let factory: IDXGIFactory1 = CreateDXGIFactory1().map_err(|e| RcError::capture(format!("DXGI factory: {e}")))?;
      let adapter = factory.EnumAdapters1(0).map_err(|e| RcError::capture(format!("DXGI adapter: {e}")))?;
      let mut device: Option<ID3D11Device> = None;
      let mut ctx: Option<ID3D11DeviceContext> = None;
      let mut level = D3D_FEATURE_LEVEL_11_0;
      D3D11CreateDevice(
        &adapter,
        D3D_DRIVER_TYPE_UNKNOWN,
        HMODULE::default(),
        D3D11_CREATE_DEVICE_BGRA_SUPPORT,
        Some(&[D3D_FEATURE_LEVEL_11_0]),
        D3D11_SDK_VERSION,
        Some(&mut device),
        Some(&mut level),
        Some(&mut ctx),
      )
      .map_err(|e| RcError::capture(format!("D3D11CreateDevice: {e}")))?;
      let device = device.ok_or_else(|| RcError::capture("无 D3D 设备"))?;
      let ctx = ctx.ok_or_else(|| RcError::capture("无 D3D 上下文"))?;
      let output = adapter.EnumOutputs(0).map_err(|e| RcError::capture(format!("DXGI output: {e}")))?;
      let output1: IDXGIOutput1 = output.cast().map_err(|e| RcError::capture(format!("IDXGIOutput1: {e}")))?;
      let desc = output.GetDesc().map_err(|e| RcError::capture(format!("GetDesc: {e}")))?;
      let width = (desc.DesktopCoordinates.right - desc.DesktopCoordinates.left) as u32;
      let height = (desc.DesktopCoordinates.bottom - desc.DesktopCoordinates.top) as u32;
      if width == 0 || height == 0 {
        return Err(RcError::capture("DXGI 输出尺寸为 0"));
      }
      let dup = output1
        .DuplicateOutput(&device)
        .map_err(|e| RcError::capture(format!("DuplicateOutput: {e}")))?;
      Ok(Self { _device: device, ctx, dup, width, height, staging: None })
    }
  }

  pub fn size(&self) -> (u32, u32) {
    (self.width, self.height)
  }

  /// 抓一帧 BGRA；超时或无新帧返回 Ok(None)。
  pub fn capture_bgra(&mut self) -> Result<Option<Vec<u8>>, RcError> {
    unsafe {
      let mut info = DXGI_OUTDUPL_FRAME_INFO::default();
      let mut resource: Option<IDXGIResource> = None;
      match self.dup.AcquireNextFrame(16, &mut info, &mut resource) {
        Ok(()) => {}
        Err(e) if e.code() == DXGI_ERROR_WAIT_TIMEOUT => return Ok(None),
        Err(e) if e.code() == DXGI_ERROR_ACCESS_LOST => {
          return Err(RcError::capture("DXGI access lost"));
        }
        Err(e) => return Err(RcError::capture(format!("AcquireNextFrame: {e}"))),
      }
      let resource = resource.ok_or_else(|| RcError::capture("无桌面资源"))?;
      let tex: ID3D11Texture2D = resource.cast().map_err(|e| RcError::capture(format!("texture: {e}")))?;
      let staging = self.ensure_staging()?;
      self.ctx.CopyResource(&staging, &tex);
      let mut mapped = D3D11_MAPPED_SUBRESOURCE::default();
      self
        .ctx
        .Map(&staging, 0, D3D11_MAP_READ, 0, Some(&mut mapped))
        .map_err(|e| RcError::capture(format!("Map: {e}")))?;
      let pitch = mapped.RowPitch as usize;
      let mut out = vec![0u8; (self.width * self.height * 4) as usize];
      let src = std::slice::from_raw_parts(mapped.pData as *const u8, pitch * self.height as usize);
      let row = (self.width * 4) as usize;
      for y in 0..self.height as usize {
        out[y * row..(y + 1) * row].copy_from_slice(&src[y * pitch..y * pitch + row]);
      }
      self.ctx.Unmap(&staging, 0);
      let _ = self.dup.ReleaseFrame();
      // 抑制未用旋转警告
      let _ = DXGI_MODE_ROTATION::default();
      let _ = DXGI_USAGE_RENDER_TARGET_OUTPUT;
      let _ = ManuallyDrop::new(resource);
      Ok(Some(out))
    }
  }

  unsafe fn ensure_staging(&mut self) -> Result<ID3D11Texture2D, RcError> {
    if let Some(t) = &self.staging {
      return Ok(t.clone());
    }
    let desc = D3D11_TEXTURE2D_DESC {
      Width: self.width,
      Height: self.height,
      MipLevels: 1,
      ArraySize: 1,
      Format: DXGI_FORMAT_B8G8R8A8_UNORM,
      SampleDesc: DXGI_SAMPLE_DESC { Count: 1, Quality: 0 },
      Usage: D3D11_USAGE_STAGING,
      BindFlags: 0,
      CPUAccessFlags: D3D11_CPU_ACCESS_READ.0 as u32,
      MiscFlags: 0,
    };
    let mut tex: Option<ID3D11Texture2D> = None;
    self
      ._device
      .CreateTexture2D(&desc, None, Some(&mut tex))
      .map_err(|e| RcError::capture(format!("CreateTexture2D: {e}")))?;
    let tex = tex.ok_or_else(|| RcError::capture("无 staging 纹理"))?;
    self.staging = Some(tex.clone());
    Ok(tex)
  }
}
