import 'api_client.dart';

class DeviceTicket {
  DeviceTicket({required this.token, this.label = '', this.osHint = 'android'});
  final String token;
  final String label;
  final String osHint;

  factory DeviceTicket.fromJson(Map<String, dynamic> j) {
    return DeviceTicket(
      token: (j['token'] ?? '').toString().trim(),
      label: (j['label'] ?? '').toString(),
      osHint: (j['os'] ?? j['osHint'] ?? 'android').toString(),
    );
  }
}

class DevicesApi {
  DevicesApi(this.client);
  final ApiClient client;

  /// 签发本机安装票（登录后自助），供内嵌 runtime 连 `/ws/device`。
  Future<DeviceTicket> issueTicket({String label = 'autobot App', String osHint = 'android'}) async {
    final data = await client.postJson('/api/runtime/devices', body: {
      'label': label,
      'osHint': osHint,
    });
    final ticket = DeviceTicket.fromJson(data);
    if (ticket.token.isEmpty) {
      throw ApiException(500, 'device token missing');
    }
    return ticket;
  }
}
