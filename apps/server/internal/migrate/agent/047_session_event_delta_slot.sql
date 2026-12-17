SET search_path TO agent;

-- 时间线回放按会话 + run + 消息下标分页：把 delta 的定位字段做成表达式索引，
-- 分页只读索引，不再为每条历史事件解析一次 payload_json。
CREATE INDEX IF NOT EXISTS idx_session_events_delta_slot
ON session_events (
  session_id,
  (COALESCE(NULLIF(payload_json #>> '{runId}', ''), 'main')),
  (CASE WHEN (payload_json #>> '{data,index}') ~ '^[0-9]+$'
        THEN (payload_json #>> '{data,index}')::int END),
  (COALESCE(payload_json #>> '{data,action}', ''))
)
WHERE event_type = 'conversation.delta';
