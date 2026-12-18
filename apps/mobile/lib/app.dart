import 'package:flutter/material.dart';
import 'package:provider/provider.dart';

import 'auth/auth_store.dart';
import 'auth/login_page.dart';
import 'chat/chat_controller.dart';
import 'chat/chat_page.dart';
import 'settings/settings_store.dart';

class AutoAIApp extends StatelessWidget {
  const AutoAIApp({super.key});

  @override
  Widget build(BuildContext context) {
    return MultiProvider(
      providers: [
        ChangeNotifierProvider(create: (_) => AuthStore()..load()),
        ChangeNotifierProxyProvider<AuthStore, ChatController>(
          create: (ctx) => ChatController(ctx.read<AuthStore>()),
          update: (_, auth, prev) => prev ?? ChatController(auth),
        ),
        ChangeNotifierProxyProvider<AuthStore, SettingsStore>(
          create: (ctx) => SettingsStore(ctx.read<AuthStore>())..load(),
          update: (_, auth, prev) => prev ?? SettingsStore(auth),
        ),
      ],
      child: MaterialApp(
        title: 'autobot',
        theme: ThemeData(
          colorScheme: ColorScheme.fromSeed(seedColor: const Color(0xFF1F6FEB)),
          useMaterial3: true,
        ),
        home: const _Root(),
      ),
    );
  }
}

class _Root extends StatelessWidget {
  const _Root();

  @override
  Widget build(BuildContext context) {
    final auth = context.watch<AuthStore>();
    if (auth.loading) {
      return const Scaffold(body: Center(child: CircularProgressIndicator()));
    }
    if (!auth.isLoggedIn) return const LoginPage();
    return const ChatPage();
  }
}
