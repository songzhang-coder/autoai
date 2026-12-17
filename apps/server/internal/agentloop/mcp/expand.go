package mcp

import (
	"regexp"
	"strings"
)

// 与 channel MCP / TS parseMcpConfig 一致：${VAR}、${VAR:-default}。
var envExpr = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(:-([^}]*))?}`)

// ExpandConfig 在连接前按会话进程环境 env 展开 url 与请求头里的 ${VAR}；.mcp.json env 段的值先展开，可被 url / 请求头引用。
func ExpandConfig(cfg ServerConfig, env map[string]string) ServerConfig {
	out := cfg
	lookup := make(map[string]string, len(env)+len(cfg.Env))
	for k, v := range env {
		lookup[k] = v
	}
	for k, v := range cfg.Env {
		lookup[k] = expandEnvValue(v, lookup)
	}
	out.URL = expandEnvValue(cfg.URL, lookup)
	if len(cfg.Headers) > 0 || len(cfg.EnvHeaders) > 0 {
		out.Headers = map[string]string{}
		for k, v := range cfg.Headers {
			out.Headers[k] = expandEnvValue(v, lookup)
		}
		for header, envKey := range cfg.EnvHeaders {
			out.Headers[header] = lookup[strings.TrimSpace(envKey)]
		}
		out.EnvHeaders = nil
	}
	return out
}

func expandEnvValue(value string, env map[string]string) string {
	return envExpr.ReplaceAllStringFunc(value, func(match string) string {
		parts := envExpr.FindStringSubmatch(match)
		if len(parts) == 0 {
			return match
		}
		if v := env[parts[1]]; strings.TrimSpace(v) != "" {
			return v
		}
		if len(parts) > 3 {
			return parts[3]
		}
		return ""
	})
}
