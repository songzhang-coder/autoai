SET search_path TO agent;

-- 插件通道（后台适配器入站、回调与出站）已移除。
DROP TABLE IF EXISTS channel_outbox;
DROP TABLE IF EXISTS channel_sessions;
DROP TABLE IF EXISTS channel_events;
