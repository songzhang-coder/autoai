class ChatBubble {
  ChatBubble({
    required this.id,
    required this.role,
    required this.text,
    this.pending = false,
    this.tool = false,
  });

  final String id;
  final String role; // user | assistant | system | tool
  String text;
  bool pending;
  bool tool;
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
