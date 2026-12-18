import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api/bots_api.dart';
import '../api/devices_api.dart';
import '../auth/auth_store.dart';
import '../runtime/runtime_controller.dart';

class SettingsStore extends ChangeNotifier {
  SettingsStore(this.auth) {
    auth.addListener(_onAuthChanged);
  }

  final AuthStore auth;

  String assistantId = '';
  bool remoteEnabled = false;
  String? remoteStatus;
  String? remoteError;
  String? deviceToken;
  bool busy = false;
  Future<void>? _ensureInflight;

  @override
  void dispose() {
    auth.removeListener(_onAuthChanged);
    super.dispose();
  }

  void _onAuthChanged() {
    if (auth.isLoggedIn && remoteEnabled) {
      ensureIfEnabled();
    }
  }

  Future<void> load() async {
    final prefs = await SharedPreferences.getInstance();
    assistantId = prefs.getString('assistantId') ?? '';
    remoteEnabled = prefs.getBool('remoteEnabled') ?? false;
    deviceToken = prefs.getString('deviceToken');
    notifyListeners();
    await ensureIfEnabled();
  }

  Future<void> setAssistantId(String id) async {
    assistantId = id.trim();
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString('assistantId', assistantId);
    notifyListeners();
  }

  Future<List<BotItem>> listBots() => BotsApi(auth.client).list();

  Future<void> setRemoteEnabled(bool on) async {
    busy = true;
    remoteError = null;
    notifyListeners();
    try {
      final prefs = await SharedPreferences.getInstance();
      if (on) {
        await ensureRemoteRunning();
        remoteEnabled = true;
        await prefs.setBool('remoteEnabled', true);
      } else {
        await RuntimeController.instance.stop();
        remoteEnabled = false;
        remoteStatus = 'stopped';
        await prefs.setBool('remoteEnabled', false);
      }
    } catch (e) {
      remoteError = e.toString();
      remoteEnabled = false;
    } finally {
      busy = false;
      notifyListeners();
    }
  }

  /// 已开启远控且已登录时拉起/续上线（登录完成、回前台都会走这里）。
  Future<void> ensureIfEnabled() {
    if (!remoteEnabled || !auth.isLoggedIn) return Future<void>.value();
    final inflight = _ensureInflight;
    if (inflight != null) return inflight;
    final run = () async {
      try {
        await ensureRemoteRunning();
      } catch (e) {
        remoteError = e.toString();
        notifyListeners();
      } finally {
        _ensureInflight = null;
      }
    }();
    _ensureInflight = run;
    return run;
  }

  Future<void> ensureRemoteRunning() async {
    final userId = auth.user?.id ?? '';
    if (userId.isEmpty) throw StateError('未登录');

    var token = await _resolveToken(forceNew: false);
    remoteStatus = await _startWithToken(userId, token);
    // 子进程未起来：同令牌再拉一次（覆盖 sticky 恢复竞态）。
    if (remoteStatus == 'dead') {
      remoteStatus = await _startWithToken(userId, token);
    }
    // 令牌作废：清缓存换票再上线。
    if (remoteStatus == 'token_rejected') {
      final prefs = await SharedPreferences.getInstance();
      deviceToken = null;
      await prefs.remove('deviceToken');
      token = await _resolveToken(forceNew: true);
      remoteStatus = await _startWithToken(userId, token);
    }
    if (remoteStatus == 'token_rejected' || remoteStatus == 'dead') {
      throw StateError('远控未能上线（$remoteStatus）');
    }
    notifyListeners();
  }

  Future<String> _resolveToken({required bool forceNew}) async {
    final prefs = await SharedPreferences.getInstance();
    if (!forceNew) {
      final cached = deviceToken?.trim() ?? '';
      if (cached.isNotEmpty) return cached;
    }
    final ticket = await DevicesApi(auth.client).issueTicket(label: 'autobot App');
    final token = ticket.token.trim();
    if (token.isEmpty) throw StateError('device token missing');
    deviceToken = token;
    await prefs.setString('deviceToken', token);
    return token;
  }

  Future<String> _startWithToken(String userId, String token) async {
    final status = await RuntimeController.instance.start(
      origin: auth.origin,
      userId: userId,
      token: token,
    );
    // 等子进程拉起 / 401 退出，再读真实存活状态。
    for (var i = 0; i < 8; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 500));
      final live = await RuntimeController.instance.status();
      if (live == 'running' || live == 'token_rejected') return live;
    }
    final live = await RuntimeController.instance.status();
    return live == 'unknown' ? status : live;
  }

  /// 打开系统无障碍页，开启「autobot 远控键鼠」（不打断录屏/上线）。
  Future<void> openInputServiceSettings() =>
      RuntimeController.instance.ensureInputService();

  Future<void> refreshRemoteStatus() async {
    remoteStatus = await RuntimeController.instance.status();
    notifyListeners();
  }
}
