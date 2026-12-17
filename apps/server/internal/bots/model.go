package bots

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"autoai/agent/internal/kernel"
)

const userKeyLLMProviders = "LLM_PROVIDERS"

var errUnknownModelProvider = errors.New("unknown model provider")

// modelSessionKeys syncModel 写入本尊会话的键，清空时整组置空。
var modelSessionKeys = []string{
	kernel.KeyModelProviderID,
	kernel.KeyModelProtocol,
	kernel.KeyModelBaseURL,
	kernel.KeyModel,
	kernel.KeyModelAPIKey,
	kernel.KeyModelAuthToken,
	kernel.KeyContextWindow,
}

// resolveModelProviderPatch 按用户级 LLM_PROVIDERS 把服务商 id 解析成会话 LLM_*（对齐 llm syncModel）。
func resolveModelProviderPatch(providers any, providerID string) (map[string]string, error) {
	pid := strings.TrimSpace(providerID)
	if pid == "" {
		out := map[string]string{}
		for _, key := range modelSessionKeys {
			out[key] = ""
		}
		return out, nil
	}
	item, err := findLLMProvider(providers, pid)
	if err != nil {
		return nil, err
	}
	protocol := textOf(item["provider"])
	if protocol == "" {
		protocol = "openai"
	}
	model := textOf(item["defaultModel"])
	if model == "" {
		model = textOf(item["model"])
	}
	if model == "" {
		model = firstProviderModelID(item["models"])
	}
	return map[string]string{
		kernel.KeyModelProviderID: pid,
		kernel.KeyModelProtocol:   protocol,
		kernel.KeyModelBaseURL:    strings.TrimRight(textOf(item["baseUrl"]), "/"),
		kernel.KeyModel:           model,
		kernel.KeyModelAPIKey:     textOf(item["apiKey"]),
		kernel.KeyModelAuthToken:  textOf(item["authToken"]),
		kernel.KeyContextWindow:   providerContextWindow(item),
	}, nil
}

func providerContextWindow(item map[string]any) string {
	raw := textOf(item["contextWindow"])
	if raw == "" {
		return strconv.Itoa(kernel.DefaultModelContextWindow)
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return strconv.Itoa(kernel.DefaultModelContextWindow)
	}
	return strconv.Itoa(n)
}

func (m *Module) userLLMProviders(ctx context.Context, user, botID string) (any, error) {
	if m.ctx == nil || m.ctx.Store == nil {
		return nil, nil
	}
	env, err := m.ctx.Store.GetBotEnv(ctx, user, botID)
	if err != nil {
		return nil, err
	}
	return env[userKeyLLMProviders], nil
}

func (m *Module) writeModelProvider(ctx context.Context, user, botID, sessionID, providerID string) error {
	providers, err := m.userLLMProviders(ctx, user, botID)
	if err != nil {
		return err
	}
	patch, err := resolveModelProviderPatch(providers, providerID)
	if err != nil {
		return err
	}
	return m.writeSessionEnv(ctx, user, sessionID, patch)
}

func (m *Module) writeSubtaskModelProviders(ctx context.Context, user, botID, sessionID string, providerIDs []string) error {
	ids := kernel.ParseSubtaskModelProviderIDs(kernel.FormatSubtaskModelProviderIDs(providerIDs))
	if len(ids) > 0 {
		providers, err := m.userLLMProviders(ctx, user, botID)
		if err != nil {
			return err
		}
		ids = filterKnownProviderIDs(providers, ids)
	}
	return m.writeSessionEnv(ctx, user, sessionID, map[string]string{
		kernel.KeySubtaskModelProviderID: kernel.FormatSubtaskModelProviderIDs(ids),
		kernel.KeySubtaskModelProviderRR: "0",
	})
}

// filterKnownProviderIDs 去掉目录里已不存在的服务商 id，保持原有顺序与去重。
func filterKnownProviderIDs(providers any, ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, raw := range ids {
		pid := strings.TrimSpace(raw)
		if pid == "" || seen[pid] {
			continue
		}
		if _, err := findLLMProvider(providers, pid); err != nil {
			continue
		}
		seen[pid] = true
		out = append(out, pid)
	}
	return out
}

func findLLMProvider(providers any, providerID string) (map[string]any, error) {
	rows, err := asProviderRows(providers)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if textOf(row["id"]) == providerID {
			return row, nil
		}
	}
	return nil, fmt.Errorf("%w: %s", errUnknownModelProvider, providerID)
}

func asProviderRows(providers any) ([]map[string]any, error) {
	switch v := providers.(type) {
	case nil:
		return nil, nil
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, item := range v {
			row, ok := item.(map[string]any)
			if !ok {
				continue
			}
			out = append(out, row)
		}
		return out, nil
	case string:
		raw := strings.TrimSpace(v)
		if raw == "" {
			return nil, nil
		}
		var decoded any
		if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
			return nil, fmt.Errorf("LLM_PROVIDERS: %w", err)
		}
		return asProviderRows(decoded)
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("LLM_PROVIDERS: %w", err)
		}
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return nil, fmt.Errorf("LLM_PROVIDERS: %w", err)
		}
		return asProviderRows(decoded)
	}
}

func firstProviderModelID(raw any) string {
	rows, ok := raw.([]any)
	if !ok {
		return ""
	}
	for _, item := range rows {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if id := textOf(row["id"]); id != "" {
			return id
		}
	}
	return ""
}

func textOf(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return strings.TrimSpace(v.String())
	case float64:
		return strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%f", v), "0"), "."))
	case bool:
		if v {
			return "true"
		}
		return "false"
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}
