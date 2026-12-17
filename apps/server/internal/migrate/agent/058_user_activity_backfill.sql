SET search_path TO agent;

-- 修正 057 的回填：Bot 派生的人工工作会话也算用户活动，所以按用户全部会话的最近更新时间回填，取较晚者。
-- 偏保守（可能把 Bot 定时回合算进去一次），只影响首次回填，不会误停正在使用的桌面。

INSERT INTO user_activity (user_id, last_user_active_at)
SELECT owner_user_id, MAX(updated_at)
FROM sessions
WHERE owner_user_id <> ''
GROUP BY owner_user_id
ON CONFLICT (user_id) DO UPDATE SET last_user_active_at = GREATEST(user_activity.last_user_active_at, excluded.last_user_active_at);
