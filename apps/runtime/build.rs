fn main() {
  // screencapturekit / Swift 运行时依赖 @rpath/libswift_Concurrency.dylib。
  // 无头 macOS 包必须带上 /usr/lib/swift，否则 LaunchAgent 启动即 dyld 失败。
  if std::env::var("CARGO_CFG_TARGET_OS").ok().as_deref() == Some("macos") {
    println!("cargo:rustc-link-arg=-Wl,-rpath,/usr/lib/swift");
  }
}
