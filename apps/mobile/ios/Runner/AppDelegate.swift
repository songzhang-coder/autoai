import Flutter
import UIKit

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate {
  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)
    let messenger = engineBridge.applicationRegistrar.messenger()
    FlutterMethodChannel(name: "autoai/runtime", binaryMessenger: messenger)
      .setMethodCallHandler { call, result in
        // iOS runtime 宿主后续接入；聊天与 Android 共用 Dart。
        switch call.method {
        case "start", "status":
          result("ios-stub")
        case "stop":
          result(nil)
        default:
          result(FlutterMethodNotImplemented)
        }
      }
  }
}
