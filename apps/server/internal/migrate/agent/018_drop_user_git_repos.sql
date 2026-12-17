SET search_path TO agent;

-- 仓库列表改存 git 插件设置，账号级仓库目录表不再使用。
DROP TABLE IF EXISTS user_git_repos;
