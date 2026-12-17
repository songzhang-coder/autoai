package platformplugin

import (
	"embed"
	"io/fs"
	"path"
	"strings"

	"autoai/agent/internal/agentloop/plugins"
)

// SkillName 平台内置的插件生命周期技能名（原 plugin 插件技能）。
const SkillName = "plugin"

// WorkspaceSkillDir 工作空间内技能目录（相对工作区根）。
const WorkspaceSkillDir = ".autoai/skills/plugin"

// WorkspaceSkillsRoot 助手技能的逻辑别名（相对工作区根写法）；落盘由 path 层映射到 .autoai/bots/{botId}/skills。
const WorkspaceSkillsRoot = ".autoai/skills"

//go:embed skill/**
var skillFS embed.FS

// SkillDescription 从 SKILL.md frontmatter 取 description；失败时用默认文案。
func SkillDescription() string {
	raw, err := skillFS.ReadFile("skill/SKILL.md")
	if err != nil {
		return "插件生命周期：搜索商店、安装、更新、卸载、创建上架、合并请求。"
	}
	if desc := plugins.ParseSkillDescription(string(raw)); desc != "" {
		return desc
	}
	return "插件生命周期：搜索商店、安装、更新、卸载、创建上架、合并请求。"
}

// WalkSkillFiles 遍历内置技能文件（路径相对 skill/，正斜杠）。
func WalkSkillFiles(fn func(rel string, data []byte) error) error {
	return fs.WalkDir(skillFS, "skill", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := skillFS.ReadFile(p)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, "skill/")
		return fn(path.Clean(rel), data)
	})
}

// ReservedSkillName 是否为平台写入、不应当作用户技能扫描进来的目录名。
func ReservedSkillName(name string) bool {
	return strings.TrimSpace(name) == SkillName
}

// TemplatesDir 模板在 embed 中的前缀。
const TemplatesDir = "skill/templates"
