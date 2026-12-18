import '../api/api_client.dart';

typedef PluginActionRunner = Future<Map<String, dynamic>> Function({
  required String plugin,
  required String action,
  String caller,
  Map<String, dynamic>? input,
  String terminal,
});

/// 在原生端打开插件页签。
///
/// 公开移动端暂未内置原生插件 WebView/容器实现，这里保留最小接口以便
/// `ChatPage` 编译并通过 `finally` 关闭临时页签；不改变现有核心聊天流程。
Future<void> openPluginTabNative({
  required ApiClient client,
  required String title,
  required String plugin,
  required String viewId,
  required String entry,
  required String terminal,
  required String sessionId,
  required String tabKey,
  required Object? grants,
  required PluginActionRunner runAction,
}) async {}
