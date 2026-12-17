import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api/api_client.dart';
import '../config.dart';

class AuthUser {
  AuthUser({required this.id, this.name = ''});
  final String id;
  final String name;
}

/// 桌面授权码登录：start → 打开 verifyUrl → poll 取 token。
class AuthStore extends ChangeNotifier {
  AuthStore();

  String origin = kDefaultHttpOrigin;
  String? token;
  AuthUser? user;
  bool loading = true;
  String? error;

  ApiClient get client => ApiClient(origin: origin, token: token);

  bool get isLoggedIn => (token?.isNotEmpty ?? false) && user != null;

  Future<void> load() async {
    loading = true;
    error = null;
    notifyListeners();
    final prefs = await SharedPreferences.getInstance();
    origin = prefs.getString('httpOrigin') ?? kDefaultHttpOrigin;
    token = prefs.getString('wsAuth');
    if (token != null && token!.isNotEmpty) {
      try {
        await refreshMe();
      } catch (e) {
        token = null;
        user = null;
        await prefs.remove('wsAuth');
        error = e.toString();
      }
    }
    loading = false;
    notifyListeners();
  }

  Future<void> setOrigin(String next) async {
    origin = next.trim().isEmpty ? kDefaultHttpOrigin : next.trim();
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString('httpOrigin', origin);
    notifyListeners();
  }

  Future<void> refreshMe() async {
    final data = await client.getJson('/api/auth/me');
    final u = data['user'];
    if (u is Map) {
      final id = (u['id'] ?? u['user'] ?? '').toString().trim();
      if (id.isEmpty) throw ApiException(401, '未登录');
      user = AuthUser(id: id, name: (u['name'] ?? id).toString());
    } else {
      throw ApiException(401, '未登录');
    }
    notifyListeners();
  }

  /// 返回 verifyUrl，调用方用浏览器打开；本方法阻塞 poll 直到 ready。
  Future<String> beginDesktopLogin() async {
    error = null;
    notifyListeners();
    final data = await client.postJson('/api/auth/desktop/start');
    final deviceId = (data['deviceId'] ?? '').toString().trim();
    final verifyUrl = (data['verifyUrl'] ?? '').toString().trim();
    if (deviceId.isEmpty || verifyUrl.isEmpty) {
      throw ApiException(500, 'desktop login start failed');
    }
    // 异步 poll
    _pollDesktop(deviceId);
    return verifyUrl;
  }

  Future<void> _pollDesktop(String deviceId) async {
    final deadline = DateTime.now().add(const Duration(minutes: 5));
    while (DateTime.now().isBefore(deadline)) {
      await Future<void>.delayed(const Duration(seconds: 2));
      try {
        final data = await client.getJson('/api/auth/desktop/poll', query: {'deviceId': deviceId});
        final status = (data['status'] ?? '').toString();
        if (status == 'pending') continue;
        if (status == 'done') return;
        if (status == 'ready') {
          final t = (data['token'] ?? '').toString().trim();
          if (t.isEmpty) throw ApiException(500, 'empty token');
          await _acceptToken(t);
          final u = data['user'];
          if (u != null) {
            final id = u.toString().trim();
            if (id.isNotEmpty) {
              user = AuthUser(id: id, name: id);
            }
          }
          try {
            await refreshMe();
          } catch (_) {}
          return;
        }
      } catch (e) {
        error = e.toString();
        notifyListeners();
        return;
      }
    }
    error = '授权超时，请重试';
    notifyListeners();
  }

  Future<void> _acceptToken(String t) async {
    token = t;
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString('wsAuth', t);
    notifyListeners();
  }

  Future<void> logout() async {
    try {
      await client.postJson('/api/auth/logout');
    } catch (_) {}
    token = null;
    user = null;
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove('wsAuth');
    notifyListeners();
  }
}
