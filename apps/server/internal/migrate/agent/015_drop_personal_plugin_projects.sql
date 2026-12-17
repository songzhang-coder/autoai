SET search_path TO agent;

-- 插件发布改为公有市场仓库的作者分支 authors/<user>，个人 GitLab 项目与发布登记不再使用。
DROP TABLE IF EXISTS plugin_publication_owners;
DROP TABLE IF EXISTS plugin_publications;
DROP TABLE IF EXISTS user_plugin_projects;
DROP TABLE IF EXISTS gitlab_user_identities;
