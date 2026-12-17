import 'package:flutter/material.dart';
import 'package:provider/provider.dart';

import '../auth/auth_store.dart';
import '../chat/chat_controller.dart';
import 'settings_store.dart';

class SettingsPage extends StatefulWidget {
  const SettingsPage({super.key});

  @override
  State<SettingsPage> createState() => _SettingsPageState();
}

class _SettingsPageState extends State<SettingsPage> {
  late final TextEditingController _origin;

  @override
  void initState() {
    super.initState();
    final auth = context.read<AuthStore>();
    _origin = TextEditingController(text: auth.origin);
    context.read<SettingsStore>().load();
  }

  @override
  void dispose() {
    _origin.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final auth = context.watch<AuthStore>();
    final settings = context.watch<SettingsStore>();
    final chat = context.watch<ChatController>();

    return Scaffold(
      appBar: AppBar(title: const Text('设置')),
      body: ListView(
        children: [
          ListTile(
            title: const Text('账号'),
            subtitle: Text(auth.user?.name ?? auth.user?.id ?? '—'),
            trailing: TextButton(
              onPressed: () async {
                await auth.logout();
                if (context.mounted) Navigator.of(context).popUntil((r) => r.isFirst);
              },
              child: const Text('退出'),
            ),
          ),
          const Divider(),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
            child: TextField(
              controller: _origin,
              decoration: const InputDecoration(
                labelText: '网关 Origin',
                border: OutlineInputBorder(),
              ),
              onSubmitted: (v) async {
                await auth.setOrigin(v);
              },
            ),
          ),
          ListTile(
            title: const Text('助手'),
            subtitle: Text(chat.bot?.title ?? settings.assistantId.ifEmpty('未选择')),
            onTap: () => _pickBot(context, settings, chat),
          ),
          const Divider(),
          SwitchListTile(
            title: const Text('远控'),
            subtitle: Text(
              settings.remoteEnabled
                  ? '本机作为被控端（rc2）${settings.remoteStatus != null ? ' · ${settings.remoteStatus}' : ''}'
                  : '关闭后设备离线',
            ),
            value: settings.remoteEnabled,
            onChanged: settings.busy
                ? null
                : (v) async {
                    await settings.setRemoteEnabled(v);
                  },
          ),
          ListTile(
            title: const Text('远控键鼠（无障碍）'),
            subtitle: const Text('无 root 时点按/滑动需要开启'),
            trailing: const Icon(Icons.open_in_new),
            onTap: () => settings.openInputServiceSettings(),
          ),
          if (settings.remoteError != null)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16),
              child: Text(settings.remoteError!, style: TextStyle(color: Theme.of(context).colorScheme.error)),
            ),
          const Padding(
            padding: EdgeInsets.all(16),
            child: Text(
              '开启远控会立即上线；同意屏幕录制后才有画面。'
              '点击滑动请点上面的「远控键鼠」去开无障碍。',
            ),
          ),
        ],
      ),
    );
  }

  Future<void> _pickBot(BuildContext context, SettingsStore settings, ChatController chat) async {
    final bots = await settings.listBots();
    if (!context.mounted) return;
    final picked = await showModalBottomSheet<String>(
      context: context,
      builder: (ctx) {
        return ListView(
          children: [
            for (final b in bots)
              ListTile(
                title: Text(b.title),
                subtitle: Text(b.id),
                selected: b.id == (chat.bot?.id ?? settings.assistantId),
                onTap: () => Navigator.pop(ctx, b.id),
              ),
          ],
        );
      },
    );
    if (picked == null) return;
    await settings.setAssistantId(picked);
    await chat.bindBot(picked);
  }
}

extension on String {
  String ifEmpty(String fallback) => trim().isEmpty ? fallback : this;
}
