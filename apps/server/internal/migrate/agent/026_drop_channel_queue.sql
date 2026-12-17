SET search_path TO agent;

-- prompt 入站改为立刻启动（Steer / 直接 RunTurn），不再持久化 channel_queue。
DROP TABLE IF EXISTS channel_queue;
DROP TABLE IF EXISTS pending_prompts;
