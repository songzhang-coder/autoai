import 'api_client.dart';

class BotItem {
  BotItem({
    required this.id,
    required this.title,
    this.sessionId = '',
    this.status = 'running',
    this.duty = '',
    this.avatarUrl = '',
  });

  final String id;
  final String title;
  final String sessionId;
  final String status;
  final String duty;
  final String avatarUrl;

  bool get paused => status == 'paused' || status == 'stopped' || status == 'archived';
  String get dutyBrief => duty.trim();

  factory BotItem.fromJson(Map<String, dynamic> j) {
    return BotItem(
      id: (j['id'] ?? '').toString().trim(),
      title: ((j['title'] ?? '').toString().trim().isEmpty) ? '助手' : (j['title'] as Object).toString().trim(),
      sessionId: (j['sessionId'] ?? '').toString().trim(),
      status: (j['status'] ?? 'running').toString().trim(),
      duty: (j['duty'] ?? '').toString(),
      avatarUrl: (j['avatarUrl'] ?? '').toString().trim(),
    );
  }
}

class BotsApi {
  BotsApi(this.client);
  final ApiClient client;

  Future<List<BotItem>> list() async {
    final data = await client.getData('/api/bots');
    final items = data is List ? data : (data is Map ? data['items'] : null);
    if (items is! List) return [];
    return items
        .whereType<Map>()
        .map((e) => BotItem.fromJson(Map<String, dynamic>.from(e)))
        .where((b) => b.id.isNotEmpty)
        .toList();
  }

  /// GET 单条会 ensureMainSession，保证返回 sessionId。
  Future<BotItem> get(String id) async {
    final data = await client.getJson('/api/bots/${Uri.encodeComponent(id)}');
    return BotItem.fromJson(data);
  }

  Future<BotItem> create({String title = '助手', String duty = ''}) async {
    final data = await client.postJson('/api/bots', body: {
      if (title.trim().isNotEmpty) 'title': title.trim(),
      if (duty.trim().isNotEmpty) 'duty': duty.trim(),
    });
    return BotItem.fromJson(data);
  }
}
