package runner

import (
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultPromptTimeout     = 60 * time.Minute
	defaultInitializeTimeout = 5 * time.Minute
	minPromptTimeout         = time.Minute
	maxPromptTimeout         = 24 * time.Hour
	minInitializeTimeout     = 30 * time.Second
	maxInitializeTimeout     = 30 * time.Minute
)

// PromptTimeout 返回单轮 session/prompt 的超时时长。
// 可通过环境变量 AGENT_PROMPT_TIMEOUT 配置，支持 Go duration（如 60m、1h）或纯秒数（如 3600）。
func PromptTimeout() time.Duration {
	raw := strings.TrimSpace(os.Getenv("AGENT_PROMPT_TIMEOUT"))
	if raw == "" {
		return defaultPromptTimeout
	}
	if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 {
		return clampPromptTimeout(time.Duration(seconds) * time.Second)
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return defaultPromptTimeout
	}
	return clampPromptTimeout(d)
}

func clampPromptTimeout(d time.Duration) time.Duration {
	if d < minPromptTimeout {
		return minPromptTimeout
	}
	if d > maxPromptTimeout {
		return maxPromptTimeout
	}
	return d
}

// InitializeTimeout 返回 session runner 首次 initialize（含 git-tool 预热）的超时时长。
// 可通过 AGENT_INIT_TIMEOUT 配置，语义同 AGENT_PROMPT_TIMEOUT。
func InitializeTimeout() time.Duration {
	raw := strings.TrimSpace(os.Getenv("AGENT_INIT_TIMEOUT"))
	if raw == "" {
		return defaultInitializeTimeout
	}
	if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 {
		return clampInitializeTimeout(time.Duration(seconds) * time.Second)
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return defaultInitializeTimeout
	}
	return clampInitializeTimeout(d)
}

func clampInitializeTimeout(d time.Duration) time.Duration {
	if d < minInitializeTimeout {
		return minInitializeTimeout
	}
	if d > maxInitializeTimeout {
		return maxInitializeTimeout
	}
	return d
}
