SET search_path TO agent;

-- 胖客户端发布中心已移除；安装面改为无头 autoai-runtime。
DROP TABLE IF EXISTS client_releases;
