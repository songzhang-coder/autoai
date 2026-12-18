class ChatBubble {
  ChatBubble({
    required this.id,
    required this.role,
    required this.text,
    this.pending = false,
    this.tool = false,
    this.at = '',
    this.isNotice = false,
    this.noticeTitle = '',
  });

  final String id;
  final String role; // user | assistant | system | tool
  String text;
  bool pending;
  bool tool;
  String at;
  bool isNotice;
  String noticeTitle;

  bool get isUser => role == 'user';
}

class PermissionAsk {
  PermissionAsk({
    required this.sessionId,
    required this.requestId,
    required this.message,
  });
  final String sessionId;
  final String requestId;
  final String message;
}
