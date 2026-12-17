import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

/// 打开 App 内 WebView 完成桌面授权（对本网关自签证书放行）。
Future<void> openGatewayVerify(String url) async {
  if (kIsWeb) {
    throw UnsupportedError('gateway auth webview is mobile-only');
  }
  const channel = MethodChannel('autoai/auth');
  await channel.invokeMethod<void>('openVerify', {'url': url});
}
