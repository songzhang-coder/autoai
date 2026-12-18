/// 插件页签类型：右侧栏可新增的插件/宿主页面。
///
/// 移动端当前仅保留最小契约，供会话页与控制器共享类型。
class HostTabType {
  const HostTabType({
    required this.title,
    this.plugin = '',
    this.entry = '',
    this.viewId = '',
    this.terminal = '',
    this.grants,
  });

  final String title;
  final String plugin;
  final String entry;
  final String viewId;
  final String terminal;
  final Object? grants;
}

/// 已打开的插件或元信息页签。
class OpenTabItem {
  OpenTabItem({
    required this.key,
    required this.title,
    this.plugin = '',
    this.entry = '',
    this.viewId = '',
    this.terminal = '',
    this.grants,
    this.subtitle = '',
  });

  final String key;
  final String title;
  final String plugin;
  final String entry;
  final String viewId;
  final String terminal;
  final Object? grants;
  final String subtitle;
}
