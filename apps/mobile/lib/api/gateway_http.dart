import 'dart:io';

import 'package:http/http.dart' as http;
import 'package:http/io_client.dart';

/// 公开客户端走系统信任库。
/// 各部署在设置里填写自己的网关 Origin；本机调试用明文 HTTP。仓库不钉死某张证书。
HttpClient createGatewayHttpClient() => HttpClient();

/// HTTP API 与 WebSocket 共用上面的客户端，证书校验规则保持一致。
http.Client createGatewayHttpPackageClient() => IOClient(createGatewayHttpClient());
