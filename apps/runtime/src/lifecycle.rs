//! 本机安装闭环：macOS 装成 `.app`（Bundle ID）以便授权；解绑时卸载并 `tccutil` 清权限。

use std::env;
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::thread;
use std::time::Duration;

/// TCC / LaunchAgent / Info.plist 使用的稳定标识。
pub const RUNTIME_BUNDLE_ID: &str = "com.autoai.runtime";

/// macOS 应用包名（显示名与 TCC 列表一致）。
pub const RUNTIME_APP_NAME: &str = "AutoAI Runtime.app";

/// 配置与安装根目录：`~/.autoai`（Windows：`%LOCALAPPDATA%\\autoai`）。
pub fn install_dir() -> PathBuf {
  if let Ok(home) = env::var("HOME") {
    if !home.trim().is_empty() {
      return PathBuf::from(home).join(".autoai");
    }
  }
  if let Ok(local) = env::var("LOCALAPPDATA") {
    if !local.trim().is_empty() {
      return PathBuf::from(local).join("autoai");
    }
  }
  PathBuf::from(".autoai")
}

/// macOS：优先 `/Applications/AutoAI Runtime.app`，否则 `~/.autoai/…`。
pub fn app_bundle_path() -> PathBuf {
  let apps = PathBuf::from("/Applications").join(RUNTIME_APP_NAME);
  if apps.is_dir() {
    return apps;
  }
  install_dir().join(RUNTIME_APP_NAME)
}

/// 弹出 macOS 辅助功能 + 屏幕录制授权（顺序执行）；其它平台直接成功。
pub fn grant_rc_permissions() -> Result<(), String> {
  #[cfg(target_os = "macos")]
  {
    macos::prompt_accessibility()?;
    macos::prompt_screen()
  }
  #[cfg(not(target_os = "macos"))]
  {
    Ok(())
  }
}

/// 仅申请辅助功能（安装脚本分步引导用）。
pub fn grant_rc_accessibility() -> Result<(), String> {
  #[cfg(target_os = "macos")]
  {
    macos::prompt_accessibility()
  }
  #[cfg(not(target_os = "macos"))]
  {
    Ok(())
  }
}

/// 仅申请屏幕录制（安装脚本分步引导用）。
pub fn grant_rc_screen() -> Result<(), String> {
  #[cfg(target_os = "macos")]
  {
    macos::prompt_screen()
  }
  #[cfg(not(target_os = "macos"))]
  {
    Ok(())
  }
}

/// 检测辅助功能是否已授予本进程，并写入 `~/.autoai/rc-status-ax`。
pub fn check_rc_accessibility() -> bool {
  #[cfg(target_os = "macos")]
  {
    macos::check_and_write_accessibility()
  }
  #[cfg(not(target_os = "macos"))]
  {
    true
  }
}

/// 检测屏幕录制是否已授予本进程，并写入 `~/.autoai/rc-status-screen`。
pub fn check_rc_screen() -> bool {
  #[cfg(target_os = "macos")]
  {
    macos::check_and_write_screen()
  }
  #[cfg(not(target_os = "macos"))]
  {
    true
  }
}

fn uninstall_log(line: &str) {
  use std::io::Write;
  let path = PathBuf::from("/tmp/autoai-runtime-uninstall.log");
  if let Ok(mut f) = fs::OpenOptions::new().create(true).append(true).open(path) {
    let _ = writeln!(f, "{line}");
  }
}

/// 停止常驻服务、删除安装目录，并用 tccutil 清掉本 Bundle 的远控授权。
pub fn self_uninstall() -> Result<(), String> {
  // 日志写到 /tmp：安装目录马上会删。
  let _ = fs::write("/tmp/autoai-runtime-uninstall.log", b"");
  uninstall_log("uninstall start");
  disable_keepalive()?;
  #[cfg(target_os = "macos")]
  {
    macos::kill_runtime_procs();
    // .app 仍在磁盘时 reset，TCC 按 Bundle ID 清辅助功能/录屏。
    match macos::reset_tcc() {
      Ok(()) => uninstall_log("tccutil ok"),
      Err(err) => uninstall_log(&format!("tccutil err: {err}")),
    }
    let _ = macos::unregister_app();
    // /Applications 与 ~/.autoai 两处都可能有 .app
    let _ = fs::remove_dir_all(PathBuf::from("/Applications").join(RUNTIME_APP_NAME));
    let _ = fs::remove_dir_all(install_dir().join(RUNTIME_APP_NAME));
  }
  remove_tree_best_effort(&install_dir());
  #[cfg(windows)]
  {
    let startup = windows_startup_cmd();
    let _ = fs::remove_file(&startup);
  }
  uninstall_log("uninstall done");
  Ok(())
}

/// 收到解绑 / 令牌失效：先拆掉 KeepAlive，再拷到临时目录跑 `--uninstall`。
/// 若先 exit，LaunchAgent 会立刻拉起进程，打断 tccutil 与删目录。
pub fn schedule_self_uninstall_and_exit() {
  let _ = disable_keepalive();
  let exe = env::current_exe().unwrap_or_else(|_| PathBuf::from("autoai-runtime"));
  let tmp = env::temp_dir().join(format!(
    "autoai-runtime-uninstall-{}",
    std::process::id()
  ));
  let runner = if fs::copy(&exe, &tmp).is_ok() {
    #[cfg(unix)]
    {
      use std::os::unix::fs::PermissionsExt;
      let _ = fs::set_permissions(&tmp, fs::Permissions::from_mode(0o755));
    }
    tmp.clone()
  } else {
    exe
  };
  let _ = Command::new(&runner).arg("--uninstall").spawn();
  thread::sleep(Duration::from_millis(600));
  if tmp.exists() {
    thread::spawn(move || {
      thread::sleep(Duration::from_secs(8));
      let _ = fs::remove_file(&tmp);
    });
  }
  std::process::exit(0);
}

/// 令牌已废：只拆掉常驻并退出，不做 tccutil（清权限只走 self_uninstall）。
pub fn stop_resident_and_exit() -> ! {
  let _ = disable_keepalive();
  std::process::exit(0);
}

/// 只拆常驻拉起（不杀本进程），避免 exit 后被 KeepAlive 立刻复活。
fn disable_keepalive() -> Result<(), String> {
  #[cfg(target_os = "macos")]
  {
    return macos::disable_launch_agent();
  }
  #[cfg(target_os = "linux")]
  {
    let _ = Command::new("systemctl")
      .args(["--user", "disable", "--now", "autoai-runtime.service"])
      .status();
    if let Ok(home) = env::var("HOME") {
      let unit = PathBuf::from(home)
        .join(".config/systemd/user/autoai-runtime.service");
      let _ = fs::remove_file(unit);
    }
    return Ok(());
  }
  #[cfg(target_os = "android")]
  {
    if let Ok(home) = env::var("HOME") {
      let home = PathBuf::from(home);
      let pid_path = home.join(".autoai").join("runtime.pid");
      if let Ok(s) = fs::read_to_string(&pid_path) {
        if let Ok(pid) = s.trim().parse::<i32>() {
          let _ = Command::new("kill").arg(pid.to_string()).status();
        }
      }
      let _ = fs::remove_file(pid_path);
      let _ = fs::remove_file(home.join(".termux").join("boot").join("autoai-runtime"));
    }
    return Ok(());
  }
  #[cfg(windows)]
  {
    return Ok(());
  }
  #[allow(unreachable_code)]
  Ok(())
}

fn remove_tree_best_effort(dir: &Path) {
  if !dir.exists() {
    return;
  }
  if fs::remove_dir_all(dir).is_ok() {
    return;
  }
  if let Ok(entries) = fs::read_dir(dir) {
    for ent in entries.flatten() {
      let p = ent.path();
      if p.is_dir() {
        let _ = fs::remove_dir_all(&p);
      } else {
        let _ = fs::remove_file(&p);
      }
    }
  }
  let _ = fs::remove_dir(dir);
}

#[cfg(windows)]
fn windows_startup_cmd() -> PathBuf {
  let appdata = env::var("APPDATA").unwrap_or_default();
  PathBuf::from(appdata)
    .join("Microsoft")
    .join("Windows")
    .join("Start Menu")
    .join("Programs")
    .join("Startup")
    .join("autoai-runtime.cmd")
}

#[cfg(target_os = "macos")]
mod macos {
  use super::*;
  use std::ffi::c_void;
  use std::os::raw::c_char;
  use std::ptr;

  #[link(name = "CoreGraphics", kind = "framework")]
  extern "C" {
    fn CGRequestScreenCaptureAccess() -> bool;
    fn CGPreflightScreenCaptureAccess() -> bool;
  }

  #[link(name = "ApplicationServices", kind = "framework")]
  extern "C" {
    fn AXIsProcessTrusted() -> u8;
    fn AXIsProcessTrustedWithOptions(options: *const c_void) -> u8;
  }

  #[link(name = "CoreFoundation", kind = "framework")]
  extern "C" {
    fn CFStringCreateWithCString(
      alloc: *const c_void,
      c_str: *const c_char,
      encoding: u32,
    ) -> *mut c_void;
    fn CFDictionaryCreateMutable(
      allocator: *const c_void,
      capacity: isize,
      key_callbacks: *const c_void,
      value_callbacks: *const c_void,
    ) -> *mut c_void;
    fn CFDictionarySetValue(dict: *mut c_void, key: *const c_void, value: *const c_void);
    fn CFRelease(cf: *const c_void);
    static kCFBooleanTrue: *const c_void;
    // 仅取符号地址，不按字段解读。
    static kCFTypeDictionaryKeyCallBacks: u8;
    static kCFTypeDictionaryValueCallBacks: u8;
  }

  const UTF8: u32 = 0x0800_0100;

  fn write_status(kind: &str, ok: bool) {
    let dir = install_dir();
    let _ = fs::create_dir_all(&dir);
    let _ = fs::write(dir.join(format!("rc-status-{kind}")), if ok { "ok" } else { "no" });
  }

  /// 须由 `open AutoAI Runtime.app` 拉起，TCC 才记到本 Bundle。
  /// 只弹系统授权框（含「打开系统设置」）；不再顺带 open 设置页或 Finder，避免三窗叠出。
  pub fn prompt_accessibility() -> Result<(), String> {
    unsafe {
      let key = CFStringCreateWithCString(
        ptr::null(),
        b"AXTrustedCheckOptionPrompt\0".as_ptr() as *const c_char,
        UTF8,
      );
      let dict = CFDictionaryCreateMutable(
        ptr::null(),
        1,
        &kCFTypeDictionaryKeyCallBacks as *const u8 as *const c_void,
        &kCFTypeDictionaryValueCallBacks as *const u8 as *const c_void,
      );
      if !key.is_null() && !dict.is_null() {
        CFDictionarySetValue(dict, key as *const c_void, kCFBooleanTrue);
        let _ = AXIsProcessTrustedWithOptions(dict as *const c_void);
        CFRelease(dict as *const c_void);
      }
      if !key.is_null() {
        CFRelease(key as *const c_void);
      }
    }
    // 给系统弹窗一点时间再退出，安装脚本随后轮询检测。
    thread::sleep(Duration::from_millis(800));
    Ok(())
  }

  pub fn prompt_screen() -> Result<(), String> {
    unsafe {
      let _ = CGRequestScreenCaptureAccess();
    }
    thread::sleep(Duration::from_millis(800));
    Ok(())
  }

  pub fn check_and_write_accessibility() -> bool {
    // 在新进程里检测：授权后旧进程常仍返回未信任。
    let ok = unsafe { AXIsProcessTrusted() } != 0;
    write_status("ax", ok);
    // 稍留片刻，避免 open 对即退 CLI .app 取不到进程。
    thread::sleep(Duration::from_millis(300));
    ok
  }

  pub fn check_and_write_screen() -> bool {
    let ok = unsafe { CGPreflightScreenCaptureAccess() };
    write_status("screen", ok);
    thread::sleep(Duration::from_millis(300));
    ok
  }

  pub fn disable_launch_agent() -> Result<(), String> {
    let uid = unsafe { libc::getuid() };
    let label = format!("gui/{uid}/{RUNTIME_BUNDLE_ID}");
    let _ = Command::new("launchctl").args(["bootout", &label]).status();
    if let Ok(home) = env::var("HOME") {
      let plist = PathBuf::from(home)
        .join("Library/LaunchAgents")
        .join(format!("{RUNTIME_BUNDLE_ID}.plist"));
      let _ = fs::remove_file(plist);
    }
    thread::sleep(Duration::from_millis(200));
    Ok(())
  }

  pub fn kill_runtime_procs() {
    let _ = Command::new("pkill")
      .args(["-f", "AutoAI Runtime.app/Contents/MacOS/autoai-runtime"])
      .status();
    let _ = Command::new("pkill")
      .args(["-f", "/.autoai/bin/autoai-runtime"])
      .status();
    thread::sleep(Duration::from_millis(300));
  }

  pub fn reset_tcc() -> Result<(), String> {
    let mut errs = Vec::new();
    for service in ["Accessibility", "ScreenCapture"] {
      match Command::new("tccutil")
        .args(["reset", service, RUNTIME_BUNDLE_ID])
        .output()
      {
        Ok(out) => {
          let err = String::from_utf8_lossy(&out.stderr);
          let out_s = String::from_utf8_lossy(&out.stdout);
          let detail = if err.trim().is_empty() {
            out_s.trim().to_string()
          } else {
            err.trim().to_string()
          };
          if out.status.success() {
            eprintln!("autoai-runtime: cleared TCC {service}");
          } else {
            eprintln!("autoai-runtime: tccutil {service}: {detail}");
            errs.push(format!("{service}: {detail}"));
          }
        }
        Err(err) => {
          eprintln!("autoai-runtime: tccutil: {err}");
          errs.push(format!("{service}: {err}"));
        }
      }
    }
    if errs.is_empty() {
      Ok(())
    } else {
      Err(errs.join("; "))
    }
  }

  pub fn unregister_app() -> Result<(), String> {
    let lsregister = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister";
    for app in [
      PathBuf::from("/Applications").join(RUNTIME_APP_NAME),
      install_dir().join(RUNTIME_APP_NAME),
    ] {
      if app.is_dir() {
        let _ = Command::new(lsregister)
          .args(["-u", &app.to_string_lossy()])
          .status();
      }
    }
    Ok(())
  }
}
