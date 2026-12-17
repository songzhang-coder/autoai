package plugins

import (
	"strings"

	"autoai/agent/internal/plugincontract"
)

// ManifestRelPath Codex 插件清单位置，插件包根目录下唯一可识别的清单。
const ManifestRelPath = ".codex-plugin/plugin.json"

// Manifest 解析自插件包 .codex-plugin/plugin.json（Codex 字段 + 平台扩展字段）。
type Manifest struct {
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Description string            `json:"description"`
	Interface   ManifestInterface `json:"interface,omitempty"`
	Skills      string            `json:"skills"`
	MCPServers  string            `json:"mcpServers,omitempty"`
	// AutoAI is the only platform extension namespace in Plugin API v3.
	AutoAI plugincontract.AutoAIExtension `json:"autoai"`
}

// ManifestInterface Codex 清单 interface 段：商店展示名与图标。
type ManifestInterface struct {
	DisplayName  string `json:"displayName,omitempty"`
	Logo         string `json:"logo,omitempty"`
	ComposerIcon string `json:"composerIcon,omitempty"`
	// ShortDescription / DefaultPrompt 首登推荐卡片的一句话说明与示例提问。
	ShortDescription string   `json:"shortDescription,omitempty"`
	DefaultPrompt    []string `json:"defaultPrompt,omitempty"`
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// DisplayName 商店展示名：interface.displayName，未声明时用首字母大写的插件名。
func (m Manifest) DisplayName() string {
	if name := strings.TrimSpace(m.Interface.DisplayName); name != "" {
		return name
	}
	return titleCase(m.Name)
}

// ResolvedLogo 商店 / Composer 图标：优先 interface.logo，其次 interface.composerIcon。
func (m Manifest) ResolvedLogo() string {
	return firstNonEmpty(m.Interface.Logo, m.Interface.ComposerIcon)
}

// Supports 清单 autoai.platforms 是否覆盖该终端系统；未声明即全平台。
func (m Manifest) Supports(osName string) bool {
	if len(m.AutoAI.Platforms) == 0 {
		return true
	}
	for _, p := range m.AutoAI.Platforms {
		if strings.EqualFold(strings.TrimSpace(p), osName) {
			return true
		}
	}
	return false
}

func titleCase(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return name
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

// SafeName 校验插件/skill 名。
func SafeName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || strings.HasPrefix(name, ".") {
		return false
	}
	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return false
	}
	return true
}
