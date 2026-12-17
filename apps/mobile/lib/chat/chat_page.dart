import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:provider/provider.dart';

import '../api/api_client.dart';
import '../api/bots_api.dart';
import '../api/plugins_api.dart';
import '../auth/auth_store.dart';
import '../plugin/plugin_tab_native.dart';
import '../settings/settings_page.dart';
import '../settings/settings_store.dart';
import 'chat_controller.dart';
import 'message_models.dart';

/// DeepSeek 气质：白底、悬浮输入卡、极简顶栏、侧栏会话列表。
class ChatPage extends StatefulWidget {
  const ChatPage({super.key});

  @override
  State<ChatPage> createState() => _ChatPageState();
}

class _ChatPageState extends State<ChatPage> with WidgetsBindingObserver {
  final _input = TextEditingController();
  final _scroll = ScrollController();
  final _focus = FocusNode();
  int _lastBubbleCount = 0;
  bool _leftOpen = false;
  bool _rightOpen = false;
  List<HostTabType> _tabTypes = const [];
  bool _tabTypesLoading = false;
  String? _tabTypesError;

  static const _overlay = SystemUiOverlayStyle(
    statusBarColor: Colors.transparent,
    statusBarIconBrightness: Brightness.dark,
    statusBarBrightness: Brightness.light,
  );

  @override
  void initState() {
    super.initState();
    SystemChrome.setSystemUIOverlayStyle(_overlay);
    WidgetsBinding.instance.addObserver(this);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      context.read<ChatController>().start();
      context.read<SettingsStore>().ensureIfEnabled();
    });
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _input.dispose();
    _scroll.dispose();
    _focus.dispose();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      context.read<SettingsStore>().ensureIfEnabled();
      final chat = context.read<ChatController>();
      if (!chat.ready) {
        unawaited(chat.reconnectNow());
      }
    }
  }

  void _scrollToLatest() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!_scroll.hasClients) return;
      _scroll.animateTo(
        _scroll.position.maxScrollExtent,
        duration: const Duration(milliseconds: 220),
        curve: Curves.easeOut,
      );
    });
  }

  void _send(ChatController chat) {
    final text = _input.text;
    if (text.trim().isEmpty) return;
    _input.clear();
    chat.send(text);
    _scrollToLatest();
  }

  void _toggleLeft() {
    setState(() {
      _leftOpen = !_leftOpen;
      if (_leftOpen) _rightOpen = false;
    });
  }

  void _toggleRight() {
    final opening = !_rightOpen;
    setState(() {
      _rightOpen = opening;
      if (opening) _leftOpen = false;
    });
    if (opening) unawaited(_loadTabTypes());
  }

  Future<void> _loadTabTypes() async {
    final chat = context.read<ChatController>();
    setState(() {
      _tabTypesLoading = true;
      _tabTypesError = null;
    });
    try {
      final types = await chat.loadTabTypes();
      if (!mounted) return;
      setState(() {
        _tabTypes = types;
        _tabTypesLoading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _tabTypesLoading = false;
        _tabTypesError = e is ApiException ? e.message : '$e';
      });
    }
  }

  Future<void> _newAssistant(ChatController chat) async {
    try {
      await chat.createBot(title: '新助手');
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiException ? e.message : '$e';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
    }
  }

  Future<void> _openTabFullscreen(String tabKey) async {
    setState(() => _rightOpen = false);
    final chat = context.read<ChatController>();
    final auth = context.read<AuthStore>();
    OpenTabItem? tab;
    for (final t in chat.openTabs) {
      if (t.key == tabKey) {
        tab = t;
        break;
      }
    }
    try {
      if (tab != null && tab.plugin.isNotEmpty && tab.entry.isNotEmpty) {
        await openPluginTabNative(
          client: auth.client,
          title: tab.title,
          plugin: tab.plugin,
          viewId: tab.viewId,
          entry: tab.entry,
          terminal: tab.terminal,
          sessionId: chat.sessionId,
          tabKey: tab.key,
          grants: tab.grants,
          runAction: ({
            required String plugin,
            required String action,
            String caller = '',
            Map<String, dynamic>? input,
            String terminal = '',
          }) {
            return chat.runPluginAction(
              plugin: plugin,
              action: action,
              caller: caller,
              input: input,
              terminal: terminal,
            );
          },
        );
      } else {
        await Navigator.of(context, rootNavigator: true).push(
          MaterialPageRoute<void>(
            builder: (_) => _TabFullScreenPage(tabKey: tabKey),
          ),
        );
      }
    } catch (e) {
      if (!mounted) return;
      final msg = e is ApiException ? e.message : '$e';
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(msg)));
    } finally {
      if (mounted) chat.closeTab(tabKey);
    }
  }

  Future<void> _pickPluginType(HostTabType type) async {
    if (type.entry.trim().isEmpty) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('该插件未提供可打开的页面')),
      );
      return;
    }
    final chat = context.read<ChatController>();
    final tab = chat.openPluginTab(type);
    await _openTabFullscreen(tab.key);
  }

  /// 对齐 HostBotImPane：时间分隔 + 醒来短签 + 左右气泡。
  List<Widget> _buildImChildren(List<ChatBubble> messages) {
    final out = <Widget>[];
    for (var i = 0; i < messages.length; i++) {
      final msg = messages[i];
      final prevAt = i > 0 ? messages[i - 1].at : '';
      final timeLabel =
          msg.at.isNotEmpty && _shouldShowImTime(prevAt, msg.at) ? _formatImTime(msg.at) : '';
      if (timeLabel.isNotEmpty) {
        out.add(_ImTimeLabel(label: timeLabel));
      }
      out.add(_MessageRow(bubble: msg));
    }
    return out;
  }

  static bool _shouldShowImTime(String prevAt, String nextAt) {
    final b = DateTime.tryParse(nextAt.trim());
    if (b == null) return false;
    final a = DateTime.tryParse(prevAt.trim());
    if (a == null) return true;
    final aLocal = a.toLocal();
    final bLocal = b.toLocal();
    if (aLocal.year != bLocal.year || aLocal.month != bLocal.month || aLocal.day != bLocal.day) {
      return true;
    }
    return b.difference(a).abs() >= const Duration(minutes: 5);
  }

  static String _formatImTime(String raw, [DateTime? now]) {
    final d = DateTime.tryParse(raw.trim());
    if (d == null) return '';
    final local = d.toLocal();
    final n = (now ?? DateTime.now()).toLocal();
    final hm =
        '${local.hour.toString().padLeft(2, '0')}:${local.minute.toString().padLeft(2, '0')}';
    final startToday = DateTime(n.year, n.month, n.day);
    final startThat = DateTime(local.year, local.month, local.day);
    final dayDiff = startToday.difference(startThat).inDays;
    if (dayDiff == 0) return '今天 $hm';
    if (dayDiff == 1) return '昨天 $hm';
    if (local.year == n.year) return '${local.month}月${local.day}日 $hm';
    return '${local.year}年${local.month}月${local.day}日 $hm';
  }

  @override
  Widget build(BuildContext context) {
    final chat = context.watch<ChatController>();
    final auth = context.watch<AuthStore>();
    final visible = chat.visibleBubbles;
    final empty = visible.isEmpty && !chat.connecting;
    final bottomPad = MediaQuery.paddingOf(context).bottom;

    if (visible.length != _lastBubbleCount) {
      _lastBubbleCount = visible.length;
      _scrollToLatest();
    }

    final screenW = MediaQuery.sizeOf(context).width;
    const anim = Duration(milliseconds: 220);
    const curve = Curves.easeOutCubic;
    final slideX = _leftOpen
        ? _HostSidebar.width / screenW
        : (_rightOpen ? -_PluginTabsRail.width / screenW : 0.0);

    return Scaffold(
      backgroundColor: _HostSidebar.sidebarBg,
      body: ClipRect(
        child: Stack(
          fit: StackFit.expand,
          children: [
            // 会话整块平移，宽度不变、不被挤压
            AnimatedSlide(
              duration: anim,
              curve: curve,
              offset: Offset(slideX, 0),
              child: ColoredBox(
                color: Colors.white,
                child: Stack(
                  fit: StackFit.expand,
                  children: [
                    Column(
                      children: [
                        if (chat.error != null)
                          Padding(
                            padding: EdgeInsets.fromLTRB(16, MediaQuery.paddingOf(context).top + 56, 16, 0),
                            child: GestureDetector(
                              onTap: () => unawaited(chat.reconnectNow()),
                              child: Text(
                                chat.error!,
                                style: const TextStyle(color: Color(0xFFD93025), fontSize: 13),
                              ),
                            ),
                          ),
                        if (chat.permission != null)
                          Padding(
                            padding: EdgeInsets.only(top: chat.error == null ? MediaQuery.paddingOf(context).top + 52 : 0),
                            child: _PermissionBanner(
                              message: chat.permission!.message,
                              onDeny: () => chat.respondPermission(false),
                              onAllow: () => chat.respondPermission(true),
                            ),
                          ),
                        Expanded(
                          child: empty
                              ? Padding(
                                  // 欢迎态也垫高，避免被顶栏挡住；内容仍可透出毛玻璃
                                  padding: EdgeInsets.only(top: MediaQuery.paddingOf(context).top + 52),
                                  child: const _WelcomeHero(),
                                )
                              : LayoutBuilder(
                                  builder: (context, constraints) {
                                    final topInset = MediaQuery.paddingOf(context).top + 52;
                                    return SingleChildScrollView(
                                      controller: _scroll,
                                      // 顶/底都留空：内容可滚到毛玻璃下；底避开悬浮输入卡
                                      padding: EdgeInsets.fromLTRB(20, topInset + 8, 20, 196 + bottomPad),
                                      child: ConstrainedBox(
                                        constraints: BoxConstraints(
                                          minHeight: (constraints.maxHeight - topInset - 196 - bottomPad).clamp(0, double.infinity),
                                        ),
                                        child: Column(
                                          mainAxisAlignment: MainAxisAlignment.end,
                                          crossAxisAlignment: CrossAxisAlignment.stretch,
                                          children: [
                                            ..._buildImChildren(visible),
                                          ],
                                        ),
                                      ),
                                    );
                                  },
                                ),
                        ),
                      ],
                    ),
                    Positioned(
                      top: 0,
                      left: 0,
                      right: 0,
                      child: _FrostedTopBar(
                        onMenu: _toggleLeft,
                        onAddTab: _toggleRight,
                      ),
                    ),
                    Positioned(
                      left: 0,
                      right: 0,
                      bottom: 0,
                      child: _FrostedComposerDock(
                        bottomPad: bottomPad,
                        child: _HostComposer(
                          controller: _input,
                          focusNode: _focus,
                          enabled: chat.sessionId.isNotEmpty,
                          turnRunning: chat.turnRunning,
                          onSend: () => _send(chat),
                          onAbort: () => chat.abort(),
                          onMeta: (item) async {
                            chat.openMetaTab(
                              typeId: item.typeId,
                              title: item.title,
                              subtitle: item.subtitle,
                            );
                            final key = 'meta:${item.typeId}';
                            await _openTabFullscreen(key);
                          },
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ),
            // 左栏悬浮叠在左侧空隙上
            AnimatedPositioned(
              duration: anim,
              curve: curve,
              left: _leftOpen ? 0 : -_HostSidebar.width,
              top: 0,
              bottom: 0,
              width: _HostSidebar.width,
              child: Material(
                elevation: 10,
                shadowColor: Colors.black.withValues(alpha: 0.18),
                color: _HostSidebar.sidebarBg,
                child: _HostSidebar(
                  onSelect: (id) async {
                    await chat.bindBot(id);
                  },
                  onAdd: (_) => _newAssistant(chat),
                  onSettings: () {
                    Navigator.of(context).push(
                      MaterialPageRoute(builder: (_) => const SettingsPage()),
                    );
                  },
                  onLogout: () async {
                    await auth.logout();
                  },
                ),
              ),
            ),
            // 右栏：新增插件 / 已打开页签（与左栏同一套平移悬浮）
            AnimatedPositioned(
              duration: anim,
              curve: curve,
              right: _rightOpen ? 0 : -_PluginTabsRail.width,
              top: 0,
              bottom: 0,
              width: _PluginTabsRail.width,
              child: Material(
                elevation: 10,
                shadowColor: Colors.black.withValues(alpha: 0.18),
                color: _HostSidebar.sidebarBg,
                child: _PluginTabsRail(
                  types: _tabTypes,
                  loading: _tabTypesLoading,
                  error: _tabTypesError,
                  onClose: () => setState(() => _rightOpen = false),
                  onPickType: _pickPluginType,
                  onRetry: _loadTabTypes,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// DeepSeek 顶栏：轻透玻璃（弱 blur + 白罩 56→0 长距均匀淡出），按钮悬浮无实心条。
class _FrostedTopBar extends StatelessWidget {
  const _FrostedTopBar({required this.onMenu, required this.onAddTab});

  final VoidCallback onMenu;
  final VoidCallback onAddTab;

  static const _barBody = 52.0;
  /// 拉长淡出，避免短条看起来像一块灰板。
  static const _fadeTail = 96.0;

  @override
  Widget build(BuildContext context) {
    final top = MediaQuery.paddingOf(context).top;
    return SizedBox(
      height: top + _barBody + _fadeTail,
      width: double.infinity,
      child: Stack(
        fit: StackFit.expand,
        children: [
          // 轻 blur + 白罩，整段线性收到 0（对齐 DeepSeek 顶栏轻透，不是实色灰条）
          Positioned.fill(
            child: IgnorePointer(
              child: ShaderMask(
                blendMode: BlendMode.dstIn,
                shaderCallback: (rect) => const LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  colors: [
                    Color(0xFFFFFFFF),
                    Color(0x00FFFFFF),
                  ],
                ).createShader(rect),
                child: ColoredBox(
                  color: Colors.white.withValues(alpha: 0.04),
                ),
              ),
            ),
          ),
          Positioned(
            top: 0,
            left: 0,
            right: 0,
            child: SafeArea(
              bottom: false,
              child: SizedBox(
                height: _barBody,
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 14),
                  child: Row(
                    children: [
                      _RoundIconButton(icon: Icons.menu_rounded, onTap: onMenu),
                      const Spacer(),
                      _RoundIconButton(icon: Icons.add_rounded, onTap: onAddTab),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

/// 右侧插件栏：只列可新建类型；点一项即新建并全屏，退出即关。
class _PluginTabsRail extends StatelessWidget {
  const _PluginTabsRail({
    required this.types,
    required this.loading,
    required this.error,
    required this.onClose,
    required this.onPickType,
    required this.onRetry,
  });

  static const width = 280.0;

  final List<HostTabType> types;
  final bool loading;
  final String? error;
  final VoidCallback onClose;
  final ValueChanged<HostTabType> onPickType;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    return ColoredBox(
      color: _HostSidebar.sidebarBg,
      child: SafeArea(
        left: false,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 8, 4, 4),
              child: Row(
                children: [
                  const Expanded(
                    child: Text(
                      '新增插件页签',
                      style: TextStyle(fontSize: 17, fontWeight: FontWeight.w600, color: Color(0xFF1C1C1E)),
                    ),
                  ),
                  IconButton(
                    visualDensity: VisualDensity.compact,
                    onPressed: onClose,
                    icon: const Icon(Icons.close, size: 20, color: Color(0xFF8E8E93)),
                  ),
                ],
              ),
            ),
            const Divider(height: 1, color: Color(0xFFE5E5EA)),
            Expanded(
              child: loading
                  ? const Center(child: SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2)))
                  : error != null
                      ? Padding(
                          padding: const EdgeInsets.fromLTRB(16, 16, 16, 8),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(error!, style: const TextStyle(fontSize: 13, color: Color(0xFFD93025))),
                              TextButton(onPressed: onRetry, child: const Text('重试')),
                            ],
                          ),
                        )
                      : types.isEmpty
                          ? const Center(
                              child: Text('暂无可新增的插件', style: TextStyle(fontSize: 14, color: Color(0xFF8E8E93))),
                            )
                          : ListView.separated(
                              padding: const EdgeInsets.fromLTRB(12, 12, 12, 24),
                              itemCount: types.length,
                              separatorBuilder: (_, __) => const SizedBox(height: 6),
                              itemBuilder: (context, index) {
                                final t = types[index];
                                return Material(
                                  color: Colors.white,
                                  borderRadius: BorderRadius.circular(10),
                                  child: ListTile(
                                    dense: true,
                                    shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
                                    title: Text(t.title, style: const TextStyle(fontSize: 15, color: Color(0xFF1C1C1E))),
                                    subtitle: t.plugin.isEmpty
                                        ? null
                                        : Text(t.plugin, style: const TextStyle(fontSize: 12, color: Color(0xFF8E8E93))),
                                    onTap: () => onPickType(t),
                                  ),
                                );
                              },
                            ),
            ),
          ],
        ),
      ),
    );
  }
}

class _RoundIconButton extends StatelessWidget {
  const _RoundIconButton({
    required this.icon,
    required this.onTap,
  });

  final IconData icon;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return _LiquidGlass(
      circle: true,
      child: Material(
        type: MaterialType.transparency,
        child: InkWell(
          customBorder: const CircleBorder(),
          onTap: onTap,
          child: SizedBox(
            width: 36,
            height: 36,
            child: Icon(icon, size: 20, color: const Color(0xFF1C1C1E)),
          ),
        ),
      ),
    );
  }
}

class _WelcomeHero extends StatelessWidget {
  const _WelcomeHero();

  @override
  Widget build(BuildContext context) {
    return Center(
      child: Padding(
        padding: const EdgeInsets.only(bottom: 80),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Container(
              width: 72,
              height: 72,
              decoration: const BoxDecoration(
                color: Color(0xFF4D6BFE),
                shape: BoxShape.circle,
              ),
              alignment: Alignment.center,
              child: const Text(
                'A',
                style: TextStyle(
                  color: Colors.white,
                  fontSize: 32,
                  fontWeight: FontWeight.w700,
                  height: 1,
                ),
              ),
            ),
            const SizedBox(height: 20),
            const Text(
              '欢迎回来，随时开始吧',
              style: TextStyle(
                fontSize: 20,
                fontWeight: FontWeight.w600,
                color: Color(0xFF1C1C1E),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _ImTimeLabel extends StatelessWidget {
  const _ImTimeLabel({required this.label});

  final String label;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(0, 10, 0, 4),
      child: Center(
        child: Text(
          label,
          style: const TextStyle(fontSize: 12, height: 1.3, color: Color(0xFF8E8E93)),
        ),
      ),
    );
  }
}

class _MessageRow extends StatelessWidget {
  const _MessageRow({required this.bubble});

  final ChatBubble bubble;

  @override
  Widget build(BuildContext context) {
    if (bubble.isNotice) {
      final title = bubble.noticeTitle.trim();
      final body = bubble.text.trim();
      final line = [title, body].where((s) => s.isNotEmpty).join(' · ');
      if (line.isEmpty) return const SizedBox.shrink();
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: 6, horizontal: 8),
        child: Center(
          child: Text(
            line,
            textAlign: TextAlign.center,
            style: const TextStyle(fontSize: 12, height: 1.45, color: Color(0xFF8E8E93)),
          ),
        ),
      );
    }

    final mine = bubble.isUser;
    final pending = bubble.pending && bubble.text.trim().isEmpty;
    final maxW = MediaQuery.sizeOf(context).width * 0.78;

    if (pending) {
      return const Padding(
        padding: EdgeInsets.symmetric(vertical: 8),
        child: Align(
          alignment: Alignment.centerLeft,
          child: _TypingDots(),
        ),
      );
    }

    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: Align(
        alignment: mine ? Alignment.centerRight : Alignment.centerLeft,
        child: ConstrainedBox(
          constraints: BoxConstraints(maxWidth: maxW),
          child: DecoratedBox(
            decoration: BoxDecoration(
              color: mine ? const Color(0xFF007AFF) : const Color(0xFFF2F2F7),
              borderRadius: BorderRadius.only(
                topLeft: const Radius.circular(16),
                topRight: const Radius.circular(16),
                bottomLeft: Radius.circular(mine ? 16 : 6),
                bottomRight: Radius.circular(mine ? 6 : 16),
              ),
            ),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
              child: SelectableText(
                bubble.text,
                style: TextStyle(
                  fontSize: 15,
                  height: 1.45,
                  color: mine ? Colors.white : const Color(0xFF111111),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _TypingDots extends StatefulWidget {
  const _TypingDots();

  @override
  State<_TypingDots> createState() => _TypingDotsState();
}

class _TypingDotsState extends State<_TypingDots> with SingleTickerProviderStateMixin {
  late final AnimationController _c;

  @override
  void initState() {
    super.initState();
    _c = AnimationController(vsync: this, duration: const Duration(milliseconds: 900))..repeat();
  }

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: _c,
      builder: (context, _) {
        return Row(
          mainAxisSize: MainAxisSize.min,
          children: List.generate(3, (i) {
            final t = (_c.value + i / 3) % 1.0;
            final opacity = 0.25 + 0.75 * (1 - (t - 0.5).abs() * 2).clamp(0.0, 1.0);
            return Padding(
              padding: const EdgeInsets.symmetric(horizontal: 2),
              child: Opacity(
                opacity: opacity,
                child: Container(
                  width: 7,
                  height: 7,
                  decoration: const BoxDecoration(
                    color: Color(0xFF8E8E93),
                    shape: BoxShape.circle,
                  ),
                ),
              ),
            );
          }),
        );
      },
    );
  }
}

class _ComposerMetaItem {
  const _ComposerMetaItem({
    required this.typeId,
    required this.title,
    required this.icon,
    this.subtitle = '',
  });

  final String typeId;
  final String title;
  final IconData icon;
  final String subtitle;
}

/// 一整块清透玻璃：背后内容清晰可见，轮廓靠水滴折射边（无毛玻璃磨砂）。
class _LiquidGlass extends StatelessWidget {
  const _LiquidGlass({
    required this.child,
    this.borderRadius = 24,
    this.circle = false,
  });

  final Widget child;
  final double borderRadius;
  final bool circle;

  @override
  Widget build(BuildContext context) {
    final radius = circle ? 999.0 : borderRadius;
    final r = BorderRadius.circular(radius);

    return DecoratedBox(
      decoration: BoxDecoration(
        borderRadius: circle ? null : r,
        shape: circle ? BoxShape.circle : BoxShape.rectangle,
        boxShadow: [
          BoxShadow(
            color: Colors.black.withValues(alpha: 0.10),
            blurRadius: 24,
            offset: const Offset(0, 10),
          ),
        ],
      ),
      child: ClipRRect(
        borderRadius: circle ? BorderRadius.circular(999) : r,
        child: Stack(
          fit: StackFit.passthrough,
          children: [
            // 玻璃芯：只加极淡色罩，背后文字保持清晰
            ColoredBox(
              color: Colors.white.withValues(alpha: 0.10),
              child: child,
            ),
            Positioned.fill(
              child: IgnorePointer(
                child: CustomPaint(
                  painter: _ClearGlassRimPainter(
                    radius: radius,
                    circle: circle,
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// 清透玻璃的水滴边：渐变高光环，不是实心白框。
class _ClearGlassRimPainter extends CustomPainter {
  _ClearGlassRimPainter({required this.radius, required this.circle});

  final double radius;
  final bool circle;

  @override
  void paint(Canvas canvas, Size size) {
    final rect = Offset.zero & size;
    final rr = circle
        ? RRect.fromRectAndRadius(rect.deflate(0.8), Radius.circular(rect.shortestSide / 2))
        : RRect.fromRectAndRadius(rect.deflate(0.8), Radius.circular(radius));

    // 外圈水滴折射边（整块玻璃的厚度感）
    final rim = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.6
      ..shader = LinearGradient(
        begin: Alignment.topLeft,
        end: Alignment.bottomRight,
        colors: [
          Colors.white.withValues(alpha: 0.92),
          Colors.white.withValues(alpha: 0.18),
          Colors.white.withValues(alpha: 0.55),
        ],
        stops: const [0.0, 0.48, 1.0],
      ).createShader(rect);
    canvas.drawRRect(rr, rim);

    // 内沿高光：模拟玻璃内侧折射
    final inner = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 0.9
      ..shader = LinearGradient(
        begin: const Alignment(-1, -1),
        end: const Alignment(1, 1),
        colors: [
          Colors.white.withValues(alpha: 0.65),
          Colors.white.withValues(alpha: 0.0),
          Colors.black.withValues(alpha: 0.08),
        ],
      ).createShader(rect);
    canvas.drawRRect(rr.deflate(1.8), inner);
  }

  @override
  bool shouldRepaint(covariant _ClearGlassRimPainter oldDelegate) =>
      oldDelegate.radius != radius || oldDelegate.circle != circle;
}

/// 底栏：轻淡出 + 液态玻璃输入卡。
class _FrostedComposerDock extends StatelessWidget {
  const _FrostedComposerDock({
    required this.bottomPad,
    required this.child,
  });

  final double bottomPad;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    // 底栏不加雾罩，消息直接透进整块清透玻璃
    return Padding(
      padding: EdgeInsets.fromLTRB(12, 0, 12, 8 + bottomPad),
      child: child,
    );
  }
}

/// 悬浮液态玻璃输入卡：透明玻璃 + 边缘水滴高光。
class _HostComposer extends StatefulWidget {
  const _HostComposer({
    required this.controller,
    required this.focusNode,
    required this.enabled,
    required this.turnRunning,
    required this.onSend,
    required this.onAbort,
    required this.onMeta,
  });

  final TextEditingController controller;
  final FocusNode focusNode;
  final bool enabled;
  final bool turnRunning;
  final VoidCallback onSend;
  final VoidCallback onAbort;
  final ValueChanged<_ComposerMetaItem> onMeta;

  @override
  State<_HostComposer> createState() => _HostComposerState();
}

class _HostComposerState extends State<_HostComposer> {
  bool _hasText = false;

  static const _metaItems = <_ComposerMetaItem>[
    _ComposerMetaItem(typeId: 'wake', title: '下次醒来', icon: Icons.schedule, subtitle: '唤醒'),
    _ComposerMetaItem(typeId: 'context', title: 'Context Usage', icon: Icons.donut_large_outlined, subtitle: '上下文'),
    _ComposerMetaItem(typeId: 'voice', title: '通话', icon: Icons.call_outlined, subtitle: '语音'),
    _ComposerMetaItem(typeId: 'operated-files', title: '改动文件', icon: Icons.folder_outlined, subtitle: '文件'),
    _ComposerMetaItem(typeId: 'env', title: 'env', icon: Icons.data_object_outlined, subtitle: '环境'),
    _ComposerMetaItem(typeId: 'long-tasks', title: '长任务', icon: Icons.checklist_outlined, subtitle: '任务'),
    _ComposerMetaItem(typeId: 'exec', title: '执行', icon: Icons.bolt_outlined, subtitle: '状态'),
  ];

  @override
  void initState() {
    super.initState();
    _hasText = widget.controller.text.trim().isNotEmpty;
    widget.controller.addListener(_onDraft);
  }

  @override
  void dispose() {
    widget.controller.removeListener(_onDraft);
    super.dispose();
  }

  void _onDraft() {
    final next = widget.controller.text.trim().isNotEmpty;
    if (next == _hasText) return;
    setState(() => _hasText = next);
  }

  @override
  Widget build(BuildContext context) {
    final canSend = widget.enabled && _hasText;
    final showAction = widget.enabled && (widget.turnRunning || _hasText);
    final stopMode = widget.turnRunning && !_hasText;

    return _LiquidGlass(
      borderRadius: 26,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(8, 6, 8, 6),
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                children: [
                  for (final item in _metaItems)
                    _MetaIconBtn(
                      icon: item.icon,
                      label: item.title,
                      onTap: widget.enabled ? () => widget.onMeta(item) : null,
                    ),
                ],
              ),
            ),
          ),
          Divider(
            height: 1,
            thickness: 1,
            indent: 12,
            endIndent: 12,
            color: Colors.white.withValues(alpha: 0.35),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 10, 12, 10),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                Expanded(
                  child: TextField(
                    controller: widget.controller,
                    focusNode: widget.focusNode,
                    enabled: widget.enabled,
                    minLines: 1,
                    maxLines: 5,
                    textInputAction: TextInputAction.send,
                    style: const TextStyle(fontSize: 16, height: 1.4, color: Color(0xFF1C1C1E)),
                    decoration: const InputDecoration(
                      hintText: '发消息或按住说话',
                      hintStyle: TextStyle(color: Color(0xFFAEAEB2), fontSize: 16),
                      border: InputBorder.none,
                      isDense: true,
                      contentPadding: EdgeInsets.symmetric(vertical: 8),
                    ),
                    onSubmitted: (_) {
                      if (canSend) widget.onSend();
                    },
                  ),
                ),
                if (showAction) ...[
                  const SizedBox(width: 8),
                  _CircleAction(
                    icon: stopMode ? Icons.stop_rounded : Icons.arrow_upward_rounded,
                    filled: true,
                    enabled: stopMode || canSend,
                    onTap: stopMode
                        ? widget.onAbort
                        : (canSend ? widget.onSend : null),
                  ),
                ],
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _MetaIconBtn extends StatelessWidget {
  const _MetaIconBtn({
    required this.icon,
    required this.label,
    this.onTap,
  });

  final IconData icon;
  final String label;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: label,
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(8),
        child: SizedBox(
          width: 28,
          height: 28,
          child: Icon(icon, size: 18, color: const Color(0xFF737373)),
        ),
      ),
    );
  }
}

class _CircleAction extends StatelessWidget {
  const _CircleAction({
    required this.icon,
    this.onTap,
    this.filled = false,
    this.enabled = true,
  });

  final IconData icon;
  final VoidCallback? onTap;
  final bool filled;
  final bool enabled;

  @override
  Widget build(BuildContext context) {
    final bg = filled
        ? (enabled ? const Color(0xFF4D6BFE) : const Color(0xFFD1D1D6))
        : const Color(0xFFF5F5F7);
    final fg = filled ? Colors.white : const Color(0xFF1C1C1E);
    return Material(
      color: bg,
      shape: const CircleBorder(),
      child: InkWell(
        customBorder: const CircleBorder(),
        onTap: enabled ? onTap : null,
        child: SizedBox(
          width: 36,
          height: 36,
          child: Icon(icon, size: 20, color: fg),
        ),
      ),
    );
  }
}

class _PermissionBanner extends StatelessWidget {
  const _PermissionBanner({
    required this.message,
    required this.onDeny,
    required this.onAllow,
  });

  final String message;
  final VoidCallback onDeny;
  final VoidCallback onAllow;

  @override
  Widget build(BuildContext context) {
    return Container(
      margin: const EdgeInsets.fromLTRB(16, 0, 16, 8),
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: const Color(0xFFFFF8E6),
        borderRadius: BorderRadius.circular(12),
      ),
      child: Row(
        children: [
          Expanded(child: Text(message, style: const TextStyle(fontSize: 13))),
          TextButton(onPressed: onDeny, child: const Text('拒绝')),
          TextButton(onPressed: onAllow, child: const Text('允许')),
        ],
      ),
    );
  }
}

/// 对齐网页左栏头像轨：宽 64，只露 logo / 头像 / 底栏图标。
class _HostSidebar extends StatelessWidget {
  const _HostSidebar({
    required this.onSelect,
    required this.onAdd,
    required this.onSettings,
    required this.onLogout,
  });

  final ValueChanged<String> onSelect;
  final Future<void> Function(BuildContext anchorContext) onAdd;
  final VoidCallback onSettings;
  final Future<void> Function() onLogout;

  static const width = 64.0;
  static const sidebarBg = Color(0xFFF5F5F5);
  static const _sidebarActive = Color(0xFFE8E8E8);
  static const _icon = Color(0xFF525252);
  static const _gapRail = 16.0;

  @override
  Widget build(BuildContext context) {
    final chat = context.watch<ChatController>();
    final bots = chat.bots;

    return ColoredBox(
      color: sidebarBg,
      child: SafeArea(
        right: false,
        child: Column(
          children: [
            SizedBox(
              height: 48,
              child: Center(
                child: Image.asset(
                  'assets/autoai-dock.png',
                  width: 36,
                  height: 36,
                  fit: BoxFit.contain,
                ),
              ),
            ),
            Expanded(
              child: ListView.separated(
                padding: const EdgeInsets.only(top: 10, bottom: 8),
                itemCount: bots.length + 1,
                separatorBuilder: (_, __) => const SizedBox(height: _gapRail),
                itemBuilder: (context, index) {
                  if (index == bots.length) {
                    return Center(child: _HostRailAdd(onAdd: onAdd));
                  }
                  final b = bots[index];
                  final selected = b.id == chat.bot?.id;
                  return Center(
                    child: _HostRailAvatar(
                      bot: b,
                      selected: selected,
                      onTap: () => onSelect(b.id),
                    ),
                  );
                },
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(0, 8, 0, 10),
              child: Column(
                children: [
                  _HostRailFootBtn(
                    icon: Icons.help_outline,
                    label: '帮助',
                    onTap: () {
                      ScaffoldMessenger.of(context).showSnackBar(
                        const SnackBar(content: Text('帮助文档即将接入')),
                      );
                    },
                  ),
                  _HostRailFootBtn(
                    icon: Icons.settings_outlined,
                    label: '设置',
                    onTap: onSettings,
                  ),
                  _HostRailFootBtn(
                    icon: Icons.logout,
                    label: '退出登录',
                    onTap: () {
                      onLogout();
                    },
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _HostRailFootBtn extends StatelessWidget {
  const _HostRailFootBtn({
    required this.icon,
    required this.label,
    required this.onTap,
  });

  final IconData icon;
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return IconButton(
      tooltip: label,
      onPressed: onTap,
      icon: Icon(icon, size: 18, color: _HostSidebar._icon),
      style: IconButton.styleFrom(
        minimumSize: const Size(28, 28),
        fixedSize: const Size(28, 28),
        padding: EdgeInsets.zero,
        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
      ),
    );
  }
}

class _HostRailAdd extends StatelessWidget {
  const _HostRailAdd({required this.onAdd});

  final Future<void> Function(BuildContext anchorContext) onAdd;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: '新建助手',
      child: InkWell(
        onTap: () => onAdd(context),
        borderRadius: BorderRadius.circular(8),
        child: SizedBox(
          width: 44,
          height: 44,
          child: Center(
            child: Container(
              width: 36,
              height: 36,
              alignment: Alignment.center,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                border: Border.all(color: const Color(0xFFD4D4D4), width: 1.5),
              ),
              child: const Icon(Icons.add, size: 18, color: Color(0xFF737373)),
            ),
          ),
        ),
      ),
    );
  }
}

/// meta 等非插件页签的占位全屏（仅一个关闭：系统返回）。
class _TabFullScreenPage extends StatelessWidget {
  const _TabFullScreenPage({required this.tabKey});

  final String tabKey;

  @override
  Widget build(BuildContext context) {
    final chat = context.watch<ChatController>();
    OpenTabItem? tab;
    for (final t in chat.openTabs) {
      if (t.key == tabKey) {
        tab = t;
        break;
      }
    }
    final title = tab?.title ?? '页签';

    return Scaffold(
      backgroundColor: Colors.white,
      appBar: AppBar(
        backgroundColor: Colors.white,
        foregroundColor: const Color(0xFF111111),
        elevation: 0,
        scrolledUnderElevation: 0,
        automaticallyImplyLeading: true,
        title: Text(title, style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w600)),
      ),
      body: const Center(
        child: Text(
          '暂无页面内容',
          style: TextStyle(fontSize: 15, color: Color(0xFF8E8E93)),
        ),
      ),
    );
  }
}

class _HostRailAvatar extends StatelessWidget {
  const _HostRailAvatar({
    required this.bot,
    required this.selected,
    required this.onTap,
  });

  final BotItem bot;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final duty = bot.dutyBrief;
    final statusLabel = bot.paused ? '已暂停' : '运行中';
    final tip = [
      bot.title,
      if (duty.isNotEmpty) duty else '助手',
      statusLabel,
    ].join(' · ');

    return Tooltip(
      message: tip,
      child: Opacity(
        opacity: bot.paused ? 0.72 : 1,
        child: Material(
          color: selected ? _HostSidebar._sidebarActive : Colors.transparent,
          borderRadius: BorderRadius.circular(8),
          child: InkWell(
            onTap: onTap,
            borderRadius: BorderRadius.circular(8),
            child: SizedBox(
              width: 44,
              height: 44,
              child: Center(
                child: _HostBotAvatar(title: bot.title, avatarUrl: bot.avatarUrl),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _HostBotAvatar extends StatelessWidget {
  const _HostBotAvatar({required this.title, this.avatarUrl = ''});

  final String title;
  final String avatarUrl;

  @override
  Widget build(BuildContext context) {
    final t = title.trim();
    final initial = t.isEmpty ? '助' : String.fromCharCodes(t.runes.take(1)).toUpperCase();
    final src = avatarUrl.trim();
    return Container(
      width: 36,
      height: 36,
      alignment: Alignment.center,
      decoration: const BoxDecoration(
        shape: BoxShape.circle,
        color: Color(0xFFE5E5E5),
      ),
      clipBehavior: Clip.antiAlias,
      child: src.isNotEmpty
          ? Image.network(
              src,
              width: 36,
              height: 36,
              fit: BoxFit.cover,
              errorBuilder: (_, __, ___) => Text(
                initial,
                style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w600, color: Color(0xFF111111)),
              ),
            )
          : Text(
              initial,
              style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w600, color: Color(0xFF111111)),
            ),
    );
  }
}
