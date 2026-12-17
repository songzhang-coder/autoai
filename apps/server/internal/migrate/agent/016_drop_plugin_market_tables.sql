SET search_path TO agent;

-- 插件改为 GitLab 群组里的仓库，已装插件即用户目录下的克隆；市场、版本与安装登记不再入库。
DROP TABLE IF EXISTS user_plugin_bindings;
DROP TABLE IF EXISTS plugin_releases;
DROP TABLE IF EXISTS plugin_extensions;
DROP TABLE IF EXISTS plugin_marketplaces;
DROP TABLE IF EXISTS plugins;
