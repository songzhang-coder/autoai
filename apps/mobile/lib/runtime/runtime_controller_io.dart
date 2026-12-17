import 'dart:io';

import 'package:flutter/services.dart';

import 'runtime_controller.dart';

RuntimeController createRuntimeController() {
  if (Platform.isAndroid) return _AndroidRuntime();
  return _UnsupportedRuntime();
}

class _AndroidRuntime implements RuntimeController {
  static const _ch = MethodChannel('autoai/runtime');

  @override
  Future<String> start({
    required String origin,
    required String userId,
    required String token,
  }) async {
    final r = await _ch.invokeMethod<String>('start', {
      'origin': origin,
      'userId': userId,
      'token': token,
    });
    return r ?? 'started';
  }

  @override
  Future<void> stop() async {
    await _ch.invokeMethod<void>('stop');
  }

  @override
  Future<String> status() async {
    final r = await _ch.invokeMethod<String>('status');
    return r ?? 'unknown';
  }

  @override
  Future<void> ensureInputService() async {
    await _ch.invokeMethod<void>('ensureInput');
  }
}

class _UnsupportedRuntime implements RuntimeController {
  @override
  Future<String> start({
    required String origin,
    required String userId,
    required String token,
  }) async =>
      'ios-stub';

  @override
  Future<void> stop() async {}

  @override
  Future<String> status() async => 'ios-stub';

  @override
  Future<void> ensureInputService() async {}
}
