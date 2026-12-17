import 'dart:async';
import 'dart:convert';

import 'package:web_socket_channel/io.dart';
import 'package:web_socket_channel/web_socket_channel.dart';

import '../api/gateway_http.dart';
import '../config.dart';

typedef EnvelopeHandler = void Function(Map<String, dynamic> envelope);

/// `/ws?channel=mobile`：Cookie 鉴权，listen / prompt / permission.response。
class ChannelWs {
  ChannelWs({
    required this.origin,
    required this.token,
    required this.userId,
    required this.onEnvelope,
    this.onReady,
    this.onClosed,
  });

  final String origin;
  final String token;
  final String userId;
  final EnvelopeHandler onEnvelope;
  final void Function()? onReady;
  final void Function(Object? error)? onClosed;

  WebSocketChannel? _ch;
  StreamSubscription? _sub;
  bool channelReady = false;
  final Set<String> _listening = {};

  Uri get _wsUri {
    final http = origin.endsWith('/') ? origin.substring(0, origin.length - 1) : origin;
    final wsBase = http.replaceFirst(RegExp(r'^http'), 'ws');
    return Uri.parse('$wsBase/ws').replace(queryParameters: {
      'channel': kChannelMobile,
      'userId': userId,
    });
  }

  Future<void> connect() async {
    await dispose();
    channelReady = false;
    _ch = IOWebSocketChannel.connect(
      _wsUri,
      headers: {'Cookie': '$kWsAuthCookie=$token'},
      customClient: createGatewayHttpClient(),
    );
    _sub = _ch!.stream.listen(
      (raw) {
        if (raw is! String) return;
        Map<String, dynamic> obj;
        try {
          final decoded = jsonDecode(raw);
          if (decoded is! Map) return;
          obj = Map<String, dynamic>.from(decoded);
        } catch (_) {
          return;
        }
        final type = (obj['type'] ?? '').toString();
        if (type == 'channel.ready') {
          channelReady = true;
          onReady?.call();
          for (final sid in _listening.toList()) {
            sendListen(sid);
          }
        }
        onEnvelope(obj);
      },
      onError: (e) => onClosed?.call(e),
      onDone: () => onClosed?.call(null),
    );
  }

  void sendListen(String sessionId) {
    final sid = sessionId.trim();
    if (sid.isEmpty) return;
    _listening.add(sid);
    _send({'type': 'listen', 'sessionId': sid});
  }

  void sendUnlisten(String sessionId) {
    final sid = sessionId.trim();
    _listening.remove(sid);
    if (sid.isEmpty) return;
    _send({'type': 'unlisten', 'sessionId': sid});
  }

  void sendPrompt(String sessionId, String text) {
    _send({'type': 'prompt', 'sessionId': sessionId, 'text': text});
  }

  void sendPermission({
    required String sessionId,
    required String requestId,
    required bool allow,
  }) {
    _send({
      'type': 'permission.response',
      'sessionId': sessionId,
      'requestId': requestId,
      'allow': allow,
    });
  }

  void _send(Map<String, dynamic> frame) {
    final ch = _ch;
    if (ch == null) return;
    ch.sink.add(jsonEncode(frame));
  }

  Future<void> dispose() async {
    await _sub?.cancel();
    _sub = null;
    try {
      await _ch?.sink.close();
    } catch (_) {}
    _ch = null;
    channelReady = false;
  }
}
