import 'runtime_controller.dart';

RuntimeController createRuntimeController() => _StubRuntime();

class _StubRuntime implements RuntimeController {
  @override
  Future<String> start({
    required String origin,
    required String userId,
    required String token,
  }) async =>
      'unsupported';

  @override
  Future<void> stop() async {}

  @override
  Future<String> status() async => 'unsupported';

  @override
  Future<void> ensureInputService() async {}
}
