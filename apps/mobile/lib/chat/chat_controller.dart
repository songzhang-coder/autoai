import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api/bots_api.dart';
import '../api/plugins_api.dart';
import '../auth/auth_store.dart';
import 'channel_ws.dart';
import 'message_models.dart';

/// 单一主会话：选助手 → ensureMainSession → listen + prompt。
class ChatController extends ChangeNotifier {
  ChatController(this.auth);

  final AuthStore auth;

  BotsApi get _bots => BotsApi(auth.client);

  List<BotItem> bots = [];
  BotItem? bot;
  String sessionId = '';
  final List<ChatBubble> bubbles = [];
  PermissionAsk? permission;
  bool connecting = false;
  bool ready = false;
  bool turnRunning = false;
  String? error;
  String draft = '';
  final List<OpenTabItem> openTabs = [];

  List<ChatBubble> get visibleBubbles => List<ChatBubble>.unmodifiable(bubbles);

  ChannelWs? _ws;
  final Map<String, ChatBubble> _byKey = {};

  Future<void> start() async {
    if (!auth.isLoggedIn) return;
    connecting = true;
    error = null;
    notifyListeners();
    try {
      bots = await _bots.list();
      final prefs = await SharedPreferences.getInstance();
      final prefer = (prefs.getString('assistantId') ?? '').trim();
      BotItem? pick;
      if (prefer.isNotEmpty) {
        for (final b in bots) {
          if (b.id == prefer) {
            pick = b;
            break;
          }
        }
      }
      pick ??= bots.isEmpty ? null : bots.first;
      if (pick == null) {
        pick = await _bots.create(title: '助手');
        bots = await _bots.list();
      }
      await bindBot(pick.id);
    } catch (e) {
      error = e.toString();
      connecting = false;
      notifyListeners();
    }
  }

  Future<void> bindBot(String botId) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString('assistantId', botId);
    final detail = await _bots.get(botId);
    bot = detail;
    final sid = detail.sessionId.trim();
    if (sid.isEmpty) {
      throw StateError('助手主会话尚未就绪');
    }
    if (sessionId.isNotEmpty && sessionId != sid) {
      _ws?.sendUnlisten(sessionId);
    }
    sessionId = sid;
    bubbles.clear();
    _byKey.clear();
    permission = null;
    await _ensureWs();
    _ws!.sendListen(sid);
    connecting = false;
    notifyListeners();
  }

  Future<void> _ensureWs() async {
    final userId = auth.user?.id ?? '';
    final token = auth.token ?? '';
    if (userId.isEmpty || token.isEmpty) return;
    if (_ws != null) return;
    _ws = ChannelWs(
      origin: auth.origin,
      token: token,
      userId: userId,
      onReady: () {
        ready = true;
        notifyListeners();
      },
      onClosed: (err) {
        ready = false;
        if (err != null) error = err.toString();
        notifyListeners();
        // 轻量重连
        Future<void>.delayed(const Duration(seconds: 2), () async {
          if (!auth.isLoggedIn) return;
          await _ws?.dispose();
          _ws = null;
          await _ensureWs();
          if (sessionId.isNotEmpty) _ws?.sendListen(sessionId);
        });
      },
      onEnvelope: _onEnvelope,
    );
    await _ws!.connect();
  }

  void _onEnvelope(Map<String, dynamic> env) {
    final type = (env['type'] ?? '').toString();
    final sid = (env['sessionId'] ?? '').toString().trim();
    if (sid.isNotEmpty && sessionId.isNotEmpty && sid != sessionId) return;

    final data = env['data'];
    final payload = data is Map ? Map<String, dynamic>.from(data) : <String, dynamic>{};

    if (type == 'session.snapshot') {
      final raw = payload['items'] ?? payload['messages'];
      if (raw is List) {
        bubbles.clear();
        _byKey.clear();
        for (final m in raw) {
          if (m is! Map) continue;
          final row = Map<String, dynamic>.from(m);
          final message = row['message'];
          if (message is Map) {
            _ingestHistory(Map<String, dynamic>.from(message), index: row['index']);
          } else {
            _ingestHistory(row, index: row['index']);
          }
        }
      }
      notifyListeners();
      return;
    }

    if (type == 'item.started' || type == 'item.completed') {
      _ingestItem(payload, completed: type == 'item.completed');
      notifyListeners();
      return;
    }
    if (type == 'item.delta') {
      final index = payload['index'];
      final text = (payload['text'] ?? '').toString();
      final id = (payload['itemId'] ?? index ?? '').toString();
      if (id.isNotEmpty && _byKey.containsKey(id)) {
        _byKey[id]!.text = text;
      } else if (id.isNotEmpty && text.isNotEmpty) {
        final bubble = ChatBubble(id: id, role: 'assistant', text: text);
        bubbles.add(bubble);
        _byKey[id] = bubble;
      }
      notifyListeners();
      return;
    }
    if (type == 'item.removed') {
      final index = payload['index'];
      if (index is int && index >= 0 && index < bubbles.length) {
        final removed = bubbles.removeAt(index);
        _byKey.remove(removed.id);
      }
      notifyListeners();
      return;
    }

    if (type == 'permission.request') {
      permission = PermissionAsk(
        sessionId: sid.isNotEmpty ? sid : sessionId,
        requestId: (payload['requestId'] ?? env['requestId'] ?? '').toString(),
        message: (payload['message'] ?? payload['toolName'] ?? '需要授权').toString(),
      );
      notifyListeners();
      return;
    }

    if (type == 'turn.terminal') {
      turnRunning = false;
      notifyListeners();
      return;
    }

    if (type == 'session.error') {
      error = (payload['message'] ?? env['message'] ?? '会话错误').toString();
      turnRunning = false;
      notifyListeners();
    }
  }

  void _ingestHistory(Map<String, dynamic> m, {Object? index}) {
    final role = (m['type'] ?? m['role'] ?? 'assistant').toString();
    final text = _textOf(m);
    if (text.isEmpty && role != 'assistant') return;
    final id = (m['id'] ?? m['messageId'] ?? m['uuid'] ?? index ?? '${bubbles.length}').toString();
    final tool = role == 'tool' || role == 'tool_call' || role == 'tool_result' || role == 'tool_use';
    final bubble = ChatBubble(
      id: id,
      role: tool ? 'tool' : (role == 'user' || role == 'human' ? 'user' : 'assistant'),
      text: text,
      tool: tool,
    );
    bubbles.add(bubble);
    _byKey[id] = bubble;
  }

  void _ingestItem(Map<String, dynamic> payload, {required bool completed}) {
    final message = payload['message'];
    if (message is! Map) return;
    final m = Map<String, dynamic>.from(message);
    final itemKind = (payload['itemKind'] ?? m['type'] ?? m['role'] ?? 'assistant').toString();
    final tool = itemKind == 'tool' || itemKind == 'tool_use' || itemKind == 'tool_result';
    final id = (payload['itemId'] ?? m['uuid'] ?? m['id'] ?? payload['index'] ?? '${bubbles.length}').toString();
    final text = _textOf(m);
    final normalizedRole = tool ? 'tool' : (itemKind == 'user' || itemKind == 'human' ? 'user' : 'assistant');
    if (_byKey.containsKey(id)) {
      _byKey[id]!.text = text;
      return;
    }
    final bubble = ChatBubble(id: id, role: normalizedRole, text: text, tool: tool);
    bubbles.add(bubble);
    _byKey[id] = bubble;
  }

  String _textOf(Map<String, dynamic> m) {
    final direct = (m['text'] ?? m['content'] ?? '').toString();
    if (direct.trim().isNotEmpty) return direct;
    final parts = m['content'];
    if (parts is List) {
      final buf = StringBuffer();
      for (final p in parts) {
        if (p is Map && (p['type'] == 'text' || p['type'] == null)) {
          buf.write(p['text'] ?? '');
        } else if (p is String) {
          buf.write(p);
        }
      }
      return buf.toString();
    }
    return '';
  }

  Future<void> send(String text) async {
    final t = text.trim();
    if (t.isEmpty || sessionId.isEmpty) return;
    draft = '';
    turnRunning = true;
    bubbles.add(ChatBubble(id: 'local-${DateTime.now().microsecondsSinceEpoch}', role: 'user', text: t));
    notifyListeners();
    await _ensureWs();
    _ws?.sendPrompt(sessionId, t);
  }

  Future<void> reconnectNow() async {
    final old = _ws;
    _ws = null;
    ready = false;
    await old?.dispose();
    await _ensureWs();
    if (sessionId.isNotEmpty) _ws?.sendListen(sessionId);
    notifyListeners();
  }

  Future<List<HostTabType>> loadTabTypes() async {
    // 公开移动端暂未接入插件页签发现接口；返回空列表，右侧栏显示「暂无可新增的插件」。
    return const <HostTabType>[];
  }

  Future<void> createBot({String title = '助手'}) async {
    final created = await _bots.create(title: title);
    bots = await _bots.list();
    await bindBot(created.id);
  }

  Future<void> abort() async {
    turnRunning = false;
    notifyListeners();
  }

  void openMetaTab({required String typeId, required String title, String subtitle = ''}) {
    final key = 'meta:$typeId';
    final item = OpenTabItem(key: key, title: title, subtitle: subtitle);
    final idx = openTabs.indexWhere((t) => t.key == key);
    if (idx >= 0) {
      openTabs[idx] = item;
    } else {
      openTabs.add(item);
    }
    notifyListeners();
  }

  OpenTabItem openPluginTab(HostTabType type) {
    final key = 'plugin:${type.plugin}:${type.title}';
    for (final t in openTabs) {
      if (t.key == key) return t;
    }
    final item = OpenTabItem(
      key: key,
      title: type.title,
      plugin: type.plugin,
      entry: type.entry,
      viewId: type.viewId,
      terminal: type.terminal,
      grants: type.grants,
    );
    openTabs.add(item);
    notifyListeners();
    return item;
  }

  void closeTab(String tabKey) {
    final before = openTabs.length;
    openTabs.removeWhere((t) => t.key == tabKey);
    if (openTabs.length != before) notifyListeners();
  }

  Future<Map<String, dynamic>> runPluginAction({
    required String plugin,
    required String action,
    String caller = '',
    Map<String, dynamic>? input,
    String terminal = '',
  }) async {
    throw UnimplementedError('移动端暂未接入插件动作：$plugin/$action');
  }

  void respondPermission(bool allow) {
    final p = permission;
    if (p == null) return;
    _ws?.sendPermission(sessionId: p.sessionId, requestId: p.requestId, allow: allow);
    permission = null;
    notifyListeners();
  }

  @override
  void dispose() {
    _ws?.dispose();
    super.dispose();
  }
}
