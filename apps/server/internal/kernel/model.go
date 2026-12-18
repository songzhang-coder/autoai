package kernel

import (
	"fmt"
	"strings"

	"autoai/agent/internal/common/config"
)

// ErrModel 会话的模型绑定无效。
type ErrModel struct{ Msg string }

func (e ErrModel) Error() string { return e.Msg }

// modelBinding 解析出的模型，含凭据明文；凭据只经 RuntimeSpec.Model 交给运行时。
type modelBinding struct {
	Protocol  string
	BaseURL   string
	Model     string
	APIKey    string
	AuthToken string
}

// applyPublic 把协议、地址与模型名写进环境。
func (m modelBinding) applyPublic(env map[string]string) {
	for key, value := range map[string]string{
		KeyModelProtocol: m.Protocol,
		KeyModelBaseURL:  m.BaseURL,
		KeyModel:         m.Model,
	} {
		if value != "" {
			env[key] = value
		}
	}
}

// sessionModel 会话的模型：会话级存储写了 LLM_PROVIDER 时取会话级 LLM_*（持有 session.model 的插件写入），
// 否则取部署配置的默认模型。
func (k *Kernel) sessionModel(stored map[string]string) (modelBinding, error) {
	if strings.TrimSpace(stored[KeyModelProtocol]) == "" {
		return k.defaultBinding()
	}
	b := modelBinding{
		Protocol:  strings.TrimSpace(stored[KeyModelProtocol]),
		BaseURL:   strings.TrimRight(strings.TrimSpace(stored[KeyModelBaseURL]), "/"),
		Model:     strings.TrimSpace(stored[KeyModel]),
		APIKey:    strings.TrimSpace(stored[KeyModelAPIKey]),
		AuthToken: strings.TrimSpace(stored[KeyModelAuthToken]),
	}
	if err := b.check(); err != nil {
		return modelBinding{}, ErrModel{Msg: "会话模型（LLM_*）" + err.Msg}
	}
	return b, nil
}

func (k *Kernel) defaultBinding() (modelBinding, error) {
	m := k.defaultModel
	if m == (config.Model{}) {
		return modelBinding{}, ErrModel{Msg: "未配置模型：会话没有选择模型服务商，网关也没有配置默认模型。请在网关的环境变量中设置 LLM_PROVIDER、LLM_MODEL、LLM_BASE_URL（cursor 协议除外）和 LLM_API_KEY，然后重启网关"}
	}
	b := modelBinding{Protocol: m.Protocol, BaseURL: strings.TrimRight(m.BaseURL, "/"), Model: m.Model, APIKey: m.APIKey, AuthToken: m.AuthToken}
	if err := b.check(); err != nil {
		return modelBinding{}, ErrModel{Msg: "会话未选择模型，部署配置的默认模型（LLM_*）" + err.Msg}
	}
	// 默认模型缺少凭据时在上游请求前就给出明确错误，避免用户发消息后只看到上游 401。
	if b.Protocol != "cursor" && b.APIKey == "" && b.AuthToken == "" {
		return modelBinding{}, ErrModel{Msg: "未配置 API Key：部署配置的默认模型（LLM_*）缺少 LLM_API_KEY 或 LLM_AUTH_TOKEN，请在网关环境变量中设置后重启网关"}
	}
	return b, nil
}

// CheckDefaultModel 校验部署配置的平台默认模型；全部 LLM_* 为空表示平台不提供默认模型。
func (k *Kernel) CheckDefaultModel() error {
	if k.defaultModel == (config.Model{}) {
		return nil
	}
	_, err := k.defaultBinding()
	return err
}

// IsRealtimeModelProtocol 主 bot 协议是否走 Realtime（通话 / 快速模式），与 voice / botruntime 同族。
func IsRealtimeModelProtocol(protocol string) bool {
	p := strings.ToLower(strings.TrimSpace(protocol))
	return strings.Contains(p, "realtime") || p == "realtime-sts" || p == "openai-realtime" || p == "xai-realtime" || p == "stt-tts"
}

func (b modelBinding) check() *ErrModel {
	switch {
	case b.Protocol != "openai" && b.Protocol != "anthropic" && b.Protocol != "cursor" && !IsRealtimeModelProtocol(b.Protocol):
		return &ErrModel{Msg: fmt.Sprintf("协议 %q 不是 openai / anthropic / cursor / realtime", b.Protocol)}
	case b.Model == "":
		return &ErrModel{Msg: "未配置模型"}
	case b.Protocol != "cursor" && b.BaseURL == "":
		return &ErrModel{Msg: "未配置 Base URL"}
	}
	return nil
}
