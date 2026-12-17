SET search_path TO agent;

-- 清理被误写成"模型思考草稿/超长原文片段"的历史标题（左栏出现
-- 「1. **分析请求：** …」这类标题的根因）。清空后：
--   1) 该会话下一轮 turn 会重新生成合格 AI 标题；
--   2) 在此之前左栏按 firstPrompt 的清洗截断兜底展示。
-- title_source = 'user' 的用户改名标题不动。
UPDATE sessions
   SET title = '',
       title_source = ''
 WHERE title_source <> 'user'
   AND title <> ''
   AND (
        char_length(title) > 24
        OR position(E'\n' in title) > 0
        OR title LIKE '%**%'
        OR title LIKE '%`%'
        OR title LIKE '%#%'
        OR title ~ '^[[:space:]]*[0-9]+[.、)）]'
        OR title ~ '^[[:space:]]*[-*•·]'
   );
