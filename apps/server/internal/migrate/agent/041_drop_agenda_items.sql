SET search_path TO agent;

-- 日程插件宿主已拆除；叫醒走 session.sleep。
DROP TABLE IF EXISTS agenda_items;
