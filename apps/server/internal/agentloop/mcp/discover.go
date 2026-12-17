package mcp

// ServerConfigFromMap 从 JSON 对象解析 MCP server 配置。
func ServerConfigFromMap(name string, row map[string]any) ServerConfig {
	cfg := ServerConfig{Name: name}
	cfg.Type, _ = row["type"].(string)
	cfg.URL, _ = row["url"].(string)
	if env, ok := row["env"].(map[string]any); ok {
		cfg.Env = map[string]string{}
		for k, v := range env {
			if s, ok := v.(string); ok {
				cfg.Env[k] = s
			}
		}
	}
	cfg.Headers = stringMap(row["http_headers"])
	cfg.EnvHeaders = stringMap(row["env_http_headers"])
	return cfg
}

// stringMap 取 JSON 对象里的字符串值（非字符串值忽略）；不是对象时返回 nil。
func stringMap(v any) map[string]string {
	obj, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]string{}
	for k, raw := range obj {
		if s, ok := raw.(string); ok {
			out[k] = s
		}
	}
	return out
}
