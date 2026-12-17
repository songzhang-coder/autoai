package kernel

import (
	"fmt"
	"strings"

	"autoai/agent/internal/agentloop/plugins"
)

// Capability 插件可声明的平台能力；清单 autoai.capabilities 的 <组>.<项> 展平形式。
type Capability string

const (
	CapWorkspaceRead   Capability = "workspace.read"
	CapWorkspaceWrite  Capability = "workspace.write"
	CapWorkspaceDelete Capability = "workspace.delete"
	CapWorkspaceSearch Capability = "workspace.search"
	CapProcessPTY      Capability = "process.pty"
	CapHostView        Capability = "host.view"
	CapHostPlugins     Capability = "host.plugins"
	CapSessionModel    Capability = "session.model"
	// CapSessionIngress 经 POST /api/channel/ingress 把正文投到用户助手。
	CapSessionIngress Capability = "session.ingress"
	// CapSessionVoice 写会话级 VOICE_*（语音 realtime 服务商）。
	CapSessionVoice Capability = "session.voice"
	// CapSessionVoiceBridge 历史清单枚举；本机声卡已改由 autoai-runtime cap audio 提供，新插件勿声明。
	CapSessionVoiceBridge Capability = "session.voice.bridge"
)

// CapInvoke 调用某插件的动作。调用自身的动作总是允许；调用其它插件须持有 host.plugins。不可在清单声明。
const CapInvoke Capability = "action.invoke"

// Capabilities 可声明能力的完整枚举，与契约 PluginCapabilities 一一对应。
var Capabilities = []Capability{
	CapWorkspaceRead, CapWorkspaceWrite, CapWorkspaceDelete, CapWorkspaceSearch,
	CapProcessPTY, CapHostView, CapHostPlugins, CapSessionModel, CapSessionIngress,
	CapSessionVoice, CapSessionVoiceBridge,
}

// grantsOf 清单声明展平为能力列表；契约校验已保证取值在枚举内。
func grantsOf(manifest plugins.Manifest) []Capability {
	caps := manifest.AutoAI.Capabilities
	out := []Capability{}
	for _, group := range []struct {
		prefix string
		values []string
	}{{"workspace.", caps.Workspace}, {"process.", caps.Process}, {"host.", caps.Host}, {"session.", caps.Session}} {
		for _, value := range group.values {
			out = append(out, Capability(group.prefix+strings.TrimSpace(value)))
		}
	}
	return out
}

// ErrNotGranted 授权判定拒绝。
type ErrNotGranted struct {
	Caller string
	Cap    Capability
	Target string
}

func (e ErrNotGranted) Error() string {
	if e.Cap == CapInvoke {
		return fmt.Sprintf("插件 %s 未声明 %s，不能调用插件 %s 的动作", e.Caller, CapHostPlugins, e.Target)
	}
	return fmt.Sprintf("插件 %s 未声明 %s", e.Caller, e.Cap)
}

// Has 插件是否持有该能力。
func (p Plugin) Has(cap Capability) bool {
	for _, g := range p.Grants {
		if g == cap {
			return true
		}
	}
	return false
}

// Allow 唯一授权判定。caller 为发起方插件，空串表示用户或平台直接发起（会话字段、Agent 工具、设置页）；
// target 为被操作的插件（CapInvoke 必填）。caller 与 target 都须在本 Bundle 内。
func (b Bundle) Allow(caller string, cap Capability, target string) error {
	caller = strings.TrimSpace(caller)
	target = strings.TrimSpace(target)
	if cap == CapInvoke {
		if _, err := b.Find(target); err != nil {
			return err
		}
	}
	if caller == "" {
		return nil
	}
	p, err := b.Find(caller)
	if err != nil {
		return err
	}
	switch {
	case cap == CapInvoke && target == caller:
		return nil
	case cap == CapInvoke && p.Has(CapHostPlugins):
		return nil
	case cap != CapInvoke && p.Has(cap):
		return nil
	}
	return ErrNotGranted{Caller: caller, Cap: cap, Target: target}
}

// EnvVisible 插件能否读取会话环境键：平台保留键人人可读，插件私有键只有归属插件可读。
func (b Bundle) EnvVisible(plugin, key string) bool {
	if _, reserved := ReservedKeys[key]; reserved {
		return true
	}
	owner := b.EnvOwner(key)
	return owner != "" && owner == plugin
}
