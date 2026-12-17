SET search_path TO agent;

-- Phase 0：拆除 Dot/bot 业务表；agenda_items 保留给日程插件。

DROP TABLE IF EXISTS dot_feedback;
DROP TABLE IF EXISTS dot_proposals;
DROP TABLE IF EXISTS dot_asks;
DROP TABLE IF EXISTS dot_cards;
DROP TABLE IF EXISTS dot_runs;
DROP TABLE IF EXISTS dot_jobs;
DROP TABLE IF EXISTS dot_tasks;
DROP TABLE IF EXISTS dot_activity;
DROP TABLE IF EXISTS dot_work_sessions;
DROP TABLE IF EXISTS dot_outbox;
DROP TABLE IF EXISTS bot_skills;
DROP TABLE IF EXISTS bot_journal;
DROP TABLE IF EXISTS bot_memories;
DROP TABLE IF EXISTS bot_agenda;
DROP TABLE IF EXISTS bots;
