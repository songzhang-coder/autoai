SET search_path TO agent;

-- v4 回放：item.completed 按槽位定位。
CREATE INDEX IF NOT EXISTS idx_session_events_item_completed_slot
ON session_events (
  session_id,
  (COALESCE(NULLIF(payload_json #>> '{runId}', ''), 'main')),
  (CASE WHEN (payload_json #>> '{data,index}') ~ '^[0-9]+$'
        THEN (payload_json #>> '{data,index}')::int END)
)
WHERE event_type = 'item.completed'
  AND (payload_json #>> '{data,index}') ~ '^[0-9]+$';

-- v4 回放：main run 按墙钟分页（谓词须与查询 WHERE 对齐才能 Index Scan + LIMIT）。
DROP INDEX IF EXISTS idx_session_events_item_completed_time;
CREATE INDEX idx_session_events_item_completed_time
ON session_events (session_id, created_at DESC, id DESC)
WHERE event_type = 'item.completed'
  AND COALESCE(NULLIF(payload_json #>> '{runId}', ''), 'main') = 'main';
