SET search_path TO agent;

-- V2 is a destructive cutover for plugin-owned state only. Marketplace,
-- extension, release, user, session and message data remain intact.
DELETE FROM user_plugin_settings;
DELETE FROM user_plugin_bindings;
DELETE FROM runtime_permissions;
DELETE FROM plugin_session_storage;
