package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"autoai/agent/internal/agentloop/mcp"
	"autoai/agent/internal/plugincontract"
)

// WorkspaceDir 已装插件在工作空间里的目录（相对工作空间根）。
// 每个 bot 一套克隆：WorkspaceDir/<botID>/<name>/。
const WorkspaceDir = "autoai-plugins"

// PluginCloneDir 某个 bot 的插件克隆相对工作空间根的路径。
func PluginCloneDir(botID, name string) string {
	return path.Join(WorkspaceDir, botID, name)
}

// Files 插件包的声明文件：包内相对路径（斜杠分隔）→ 内容。
// 由清单、ui.json、env.schema、.mcp.json、各技能 SKILL.md 与图标组成；平台只凭它认识插件，其余文件留在工作空间。
type Files map[string][]byte

// 声明文件的大小上限。
const (
	declFileMaxBytes  = 256 << 10
	logoMaxBytes      = 1 << 20
	declTotalMaxBytes = 4 << 20
)

// Skill 插件里的一条技能：Dir 为包内目录（斜杠分隔），入口文档为 Dir/SKILL.md。
type Skill struct {
	Name        string
	Description string
	Dir         string
}

// SkillEntryFile 技能入口文档名。
const SkillEntryFile = "SKILL.md"

// Logo 插件图标。
type Logo struct {
	ContentType string
	Data        []byte
}

// UsageRelPath 面向用户的插件用法文档（可选，帮助页聚合）。
const UsageRelPath = "docs/usage.md"

// Package 是已通过契约校验的插件包：清单、宿主 UI、远程 MCP server、技能与图标。
type Package struct {
	Name     string
	Manifest Manifest
	UI       HostUI
	MCP      []mcp.ServerConfig
	Skills   []Skill
	Logo     *Logo
	// UsageMarkdown 来自 docs/usage.md；没有该文件时为空。
	UsageMarkdown string
}

// Load 由声明文件解析插件包并按契约校验。
func Load(files Files) (Package, error) {
	m, err := ParseManifest(files[ManifestRelPath])
	if err != nil {
		return Package{}, err
	}
	pkg := Package{Name: m.Name, Manifest: m}
	if pkg.UI, err = loadHostUI(files); err != nil {
		return Package{}, err
	}
	if pkg.MCP, err = loadMCP(m, files); err != nil {
		return Package{}, err
	}
	if pkg.Skills, err = loadSkills(m, files); err != nil {
		return Package{}, err
	}
	if pkg.Logo, err = loadLogo(m, files); err != nil {
		return Package{}, err
	}
	if raw := files[UsageRelPath]; len(raw) > 0 {
		pkg.UsageMarkdown = string(raw)
	}
	return pkg, nil
}

// Collect 从插件仓库某个提交收集声明文件并校验：tree 为包内全部文件路径，read 按路径读内容。
// 动作命令里引用的包内文件须在 tree 里。
func Collect(tree []string, read func(rel string) ([]byte, error)) (Files, Package, error) {
	have := make(map[string]bool, len(tree))
	for _, p := range tree {
		have[p] = true
	}
	files := Files{}
	total := 0
	take := func(rel string, limit int) error {
		if _, done := files[rel]; done {
			return nil
		}
		if !have[rel] {
			return fmt.Errorf("缺少 %s", rel)
		}
		raw, err := read(rel)
		if err != nil {
			return fmt.Errorf("读取 %s: %w", rel, err)
		}
		if len(raw) > limit {
			return fmt.Errorf("%s 超过 %d 字节", rel, limit)
		}
		if total += len(raw); total > declTotalMaxBytes {
			return fmt.Errorf("声明文件合计超过 %d 字节", declTotalMaxBytes)
		}
		files[rel] = raw
		return nil
	}
	if err := take(ManifestRelPath, declFileMaxBytes); err != nil {
		return nil, Package{}, err
	}
	m, err := ParseManifest(files[ManifestRelPath])
	if err != nil {
		return nil, Package{}, err
	}
	for id, action := range m.AutoAI.Runtime.Actions {
		if err := checkActionCommand(action.Command, have); err != nil {
			return nil, Package{}, fmt.Errorf("autoai.runtime.actions.%s.command.%w", id, err)
		}
	}
	if have[UIRelPath] {
		if err := take(UIRelPath, declFileMaxBytes); err != nil {
			return nil, Package{}, err
		}
		var doc plugincontract.UI
		if err := json.Unmarshal(files[UIRelPath], &doc); err != nil {
			return nil, Package{}, fmt.Errorf("解析 ui.json: %w", err)
		}
		if doc.Env.Schema != "" {
			rel, err := relPath(doc.Env.Schema)
			if err != nil {
				return nil, Package{}, fmt.Errorf("env.schema: %w", err)
			}
			if err := take(rel, declFileMaxBytes); err != nil {
				return nil, Package{}, err
			}
		}
	}
	if m.MCPServers != "" {
		rel, err := relPath(m.MCPServers)
		if err != nil {
			return nil, Package{}, fmt.Errorf("mcpServers: %w", err)
		}
		if err := take(rel, declFileMaxBytes); err != nil {
			return nil, Package{}, err
		}
	}
	if m.Skills != "" {
		root, err := relPath(m.Skills)
		if err != nil {
			return nil, Package{}, fmt.Errorf("skills: %w", err)
		}
		for _, p := range tree {
			dir, file := path.Split(p)
			if file != SkillEntryFile || path.Dir(strings.TrimSuffix(dir, "/")) != root {
				continue
			}
			if err := take(p, declFileMaxBytes); err != nil {
				return nil, Package{}, err
			}
		}
	}
	if logo := m.ResolvedLogo(); logo != "" {
		rel, err := relPath(logo)
		if err != nil {
			return nil, Package{}, fmt.Errorf("interface.logo: %w", err)
		}
		if err := take(rel, logoMaxBytes); err != nil {
			return nil, Package{}, err
		}
	}
	if have[UsageRelPath] {
		if err := take(UsageRelPath, declFileMaxBytes); err != nil {
			return nil, Package{}, err
		}
	}
	pkg, err := Load(files)
	if err != nil {
		return nil, Package{}, err
	}
	return files, pkg, nil
}

// ParseManifest 按契约校验清单，再校验契约表达不了的约束：name 是安全单段名，form 动作绑定了 view。
func ParseManifest(raw []byte) (Manifest, error) {
	if len(raw) == 0 {
		return Manifest{}, fmt.Errorf("缺少 %s", ManifestRelPath)
	}
	if err := plugincontract.ValidateManifestJSON(raw); err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("parse manifest: %w", err)
	}
	if !SafeName(m.Name) {
		return Manifest{}, fmt.Errorf("invalid plugin name: %q", m.Name)
	}
	return m, nil
}

// checkActionCommand 命令里的包内相对路径（含 / 的非选项参数）须是包内已有的文件。
func checkActionCommand(cmd plugincontract.ActionCommand, have map[string]bool) error {
	for osName, argv := range map[string]plugincontract.Argv{
		"linux": cmd.Linux, "windows": cmd.Windows, "macos": cmd.Macos, "android": cmd.Android, "default": cmd.Default,
	} {
		for _, arg := range argv {
			if !strings.Contains(arg, "/") || strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "/") || strings.Contains(arg, "://") {
				continue
			}
			rel, err := relPath(arg)
			if err != nil {
				return fmt.Errorf("%s: %s: %w", osName, arg, err)
			}
			if !have[rel] {
				return fmt.Errorf("%s: %s: 包内没有这个文件", osName, arg)
			}
		}
	}
	return nil
}

// loadSkills 清单 skills 目录下每个含 SKILL.md 的子目录是一条技能，按名字排序。
func loadSkills(m Manifest, files Files) ([]Skill, error) {
	if m.Skills == "" {
		return nil, nil
	}
	root, err := relPath(m.Skills)
	if err != nil {
		return nil, fmt.Errorf("skills: %w", err)
	}
	var out []Skill
	for p, raw := range files {
		dir, file := path.Split(p)
		dir = strings.TrimSuffix(dir, "/")
		if file != SkillEntryFile || path.Dir(dir) != root {
			continue
		}
		name := path.Base(dir)
		if !SafeName(name) {
			return nil, fmt.Errorf("技能目录名 %q 无效", name)
		}
		out = append(out, Skill{Name: name, Description: ParseSkillDescription(string(raw)), Dir: dir})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

var logoContentType = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".ico":  "image/x-icon",
}

func loadLogo(m Manifest, files Files) (*Logo, error) {
	logo := m.ResolvedLogo()
	if logo == "" {
		return nil, nil
	}
	rel, err := relPath(logo)
	if err != nil {
		return nil, fmt.Errorf("interface.logo: %w", err)
	}
	contentType, ok := logoContentType[strings.ToLower(path.Ext(rel))]
	if !ok {
		return nil, fmt.Errorf("interface.logo: 不支持的图标格式 %s", rel)
	}
	data, ok := files[rel]
	if !ok {
		return nil, fmt.Errorf("缺少图标 %s", rel)
	}
	return &Logo{ContentType: contentType, Data: data}, nil
}

// relPath 把清单里的包内路径（可带 ./）规整为斜杠分隔的相对路径；拒绝绝对路径与逃逸。
func relPath(rel string) (string, error) {
	rel = strings.ReplaceAll(strings.TrimSpace(rel), `\`, "/")
	if rel == "" {
		return "", errors.New("plugin path required")
	}
	if strings.HasPrefix(rel, "/") || strings.Contains(rel, ":") {
		return "", errors.New("plugin path must be relative")
	}
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("plugin path escapes package")
	}
	return clean, nil
}
