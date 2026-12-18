import 'package:flutter/material.dart';
import 'package:provider/provider.dart';

import 'auth_store.dart';
import 'gateway_auth.dart';

class LoginPage extends StatefulWidget {
  const LoginPage({super.key});

  @override
  State<LoginPage> createState() => _LoginPageState();
}

class _LoginPageState extends State<LoginPage> {
  final _originCtrl = TextEditingController();
  bool _busy = false;
  String? _hint;

  @override
  void initState() {
    super.initState();
    _originCtrl.text = context.read<AuthStore>().origin;
  }

  @override
  void dispose() {
    _originCtrl.dispose();
    super.dispose();
  }

  Future<void> _login() async {
    final auth = context.read<AuthStore>();
    setState(() {
      _busy = true;
      _hint = null;
    });
    try {
      await auth.setOrigin(_originCtrl.text.trim());
      final url = await auth.beginDesktopLogin();
      await openGatewayVerify(url);
      if (mounted) {
        setState(() => _hint = '请在打开的页面完成登录，完成后自动进入会话');
      }
    } catch (e) {
      if (mounted) setState(() => _hint = e.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final auth = context.watch<AuthStore>();
    return Scaffold(
      body: SafeArea(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              const SizedBox(height: 48),
              Text('autobot', style: Theme.of(context).textTheme.headlineLarge),
              const SizedBox(height: 8),
              Text('登录后进入助手主会话', style: Theme.of(context).textTheme.bodyMedium),
              const SizedBox(height: 32),
              TextField(
                controller: _originCtrl,
                decoration: const InputDecoration(
                  labelText: '网关 Origin',
                  border: OutlineInputBorder(),
                ),
                keyboardType: TextInputType.url,
              ),
              const SizedBox(height: 16),
              FilledButton(
                onPressed: _busy ? null : _login,
                child: Text(_busy ? '等待授权…' : '登录'),
              ),
              if (_hint != null) ...[
                const SizedBox(height: 16),
                Text(_hint!, style: TextStyle(color: Theme.of(context).colorScheme.primary)),
              ],
              if (auth.error != null) ...[
                const SizedBox(height: 8),
                Text(auth.error!, style: TextStyle(color: Theme.of(context).colorScheme.error)),
              ],
            ],
          ),
        ),
      ),
    );
  }
}
