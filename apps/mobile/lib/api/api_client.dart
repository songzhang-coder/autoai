import 'dart:convert';

import 'package:http/http.dart' as http;

import '../config.dart';
import 'gateway_http.dart';

/// Cookie 会话 REST 客户端（与浏览器 `ws_auth` 同形）。
class ApiClient {
  ApiClient({required this.origin, this.token, http.Client? httpClient})
      : _http = httpClient ?? createGatewayHttpPackageClient();

  String origin;
  String? token;
  final http.Client _http;

  Uri _uri(String path, [Map<String, String>? query]) {
    final base = origin.endsWith('/') ? origin.substring(0, origin.length - 1) : origin;
    return Uri.parse('$base$path').replace(queryParameters: query);
  }

  Map<String, String> _headers({bool jsonBody = false}) {
    final h = <String, String>{
      'Accept': 'application/json',
    };
    if (jsonBody) h['Content-Type'] = 'application/json';
    final t = token?.trim() ?? '';
    if (t.isNotEmpty) {
      h['Cookie'] = '$kWsAuthCookie=$t';
    }
    return h;
  }

  Future<dynamic> getData(String path, {Map<String, String>? query}) async {
    final res = await _http.get(_uri(path, query), headers: _headers());
    return _decodeData(res);
  }

  Future<Map<String, dynamic>> getJson(String path, {Map<String, String>? query}) async {
    final data = await getData(path, query: query);
    if (data is Map<String, dynamic>) return data;
    if (data is Map) return Map<String, dynamic>.from(data);
    return {'value': data};
  }

  Future<Map<String, dynamic>> postJson(String path, {Object? body}) async {
    final res = await _http.post(
      _uri(path),
      headers: _headers(jsonBody: true),
      body: body == null ? null : jsonEncode(body),
    );
    final data = _decodeData(res);
    if (data is Map<String, dynamic>) return data;
    if (data is Map) return Map<String, dynamic>.from(data);
    return {'value': data};
  }

  Future<Map<String, dynamic>> patchJson(String path, {Object? body}) async {
    final res = await _http.patch(
      _uri(path),
      headers: _headers(jsonBody: true),
      body: body == null ? null : jsonEncode(body),
    );
    final data = _decodeData(res);
    if (data is Map<String, dynamic>) return data;
    if (data is Map) return Map<String, dynamic>.from(data);
    return {'value': data};
  }

  dynamic _decodeData(http.Response res) {
    Map<String, dynamic> doc = {};
    if (res.body.isNotEmpty) {
      final raw = jsonDecode(res.body);
      if (raw is Map<String, dynamic>) {
        doc = raw;
      } else if (raw is Map) {
        doc = Map<String, dynamic>.from(raw);
      }
    }
    if (res.statusCode >= 400) {
      final msg = (doc['message'] ?? doc['error'] ?? res.reasonPhrase ?? 'HTTP ${res.statusCode}').toString();
      throw ApiException(res.statusCode, msg);
    }
    if (doc['ok'] == false) {
      throw ApiException(res.statusCode, (doc['message'] ?? 'request failed').toString());
    }
    return doc.containsKey('data') ? doc['data'] : doc;
  }
}

class ApiException implements Exception {
  ApiException(this.status, this.message);
  final int status;
  final String message;
  @override
  String toString() => 'ApiException($status): $message';
}
