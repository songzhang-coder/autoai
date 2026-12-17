import 'runtime_controller_stub.dart'
    if (dart.library.io) 'runtime_controller_io.dart';

/// 本机 autoai-runtime 宿主：Android 前台服务；其它平台 stub。
abstract class RuntimeController {
  static RuntimeController get instance => createRuntimeController();

  Future<String> start({
    required String origin,
    required String userId,
    required String token,
  });

  Future<void> stop();

  Future<String> status();

  /// 若未开启无障碍远控键鼠，打开系统设置页引导开启。
  Future<void> ensureInputService();
}
