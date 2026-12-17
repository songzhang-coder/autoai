SET search_path TO taskindex;

-- 项目概念下线后，taskindex 不再按 sub_id 维度同步。
-- task_sync_state / project_sync_activity 整表均为 per-project 维度，移除。
