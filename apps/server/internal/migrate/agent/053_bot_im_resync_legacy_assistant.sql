SET search_path TO agent;

-- 重新灌 IM：首条 channel.reply 之前的助手正文需从 item.completed 迁入。
-- 下次打开助手会话时 EnsureBotImSynced 会按新投影补写（已有 id 幂等覆盖）。
DELETE FROM bot_im_sync;
