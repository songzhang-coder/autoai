SET search_path TO agent;

-- 清掉模型照抄提示词占位符写进库的标题（例如「<标题>」这是标题」）。
-- 清空后：该会话下一轮会重新生成合格 AI 标题，在此之前左栏按 firstPrompt 清洗截断兜底。
UPDATE sessions
   SET title = '',
       title_source = ''
 WHERE title_source <> 'user'
   AND title <> ''
   AND (title ~ '[<>「」《》【】]'
        OR title LIKE '%<标题>%'
        OR title LIKE '%这是标题%');
