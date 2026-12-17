package kernel

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	"autoai/agent/internal/agentloop/mcp"
	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/platformplugin"
)

// RuntimeSpec 一轮会话交给 Agent 运行时的全部输入；各运行时适配器只做格式转换，内容逐项相同。
// 给模型的只有三样：Env（含 SessionContext 渲染的上下文段）、MCP、Skills；Model 是运行时自身的连接参数。
type RuntimeSpec struct {
	Bundle Bundle
	Skills []RuntimeSkill
	// MCP 插件 .mcp.json 的远程 server；${VAR} 由适配器按其进程环境展开。
	MCP []mcp.ServerConfig
	// Env Agent 进程环境：会话环境视图、模型公开键、插件目录与平台键；凭据只在 Model 里。
	Env   map[string]string
	Model RuntimeModel
}

// RuntimeSkill 一个可用技能：Dir 为技能目录相对工作空间根的路径（读写工作空间用），
// Path 为它在终端上的绝对路径（给模型看）。
type RuntimeSkill struct {
	Name        string
	Description string
	Dir         string
	Path        string
}

// RuntimeModel 会话绑定的模型与凭据。
type RuntimeModel struct {
	Protocol  string
	BaseURL   string
	Name      string
	APIKey    string
	AuthToken string
}

// BuildRuntimeSpec 由解析结果、会话存储值与平台键（AUTOAI_*、WS_USER_ID 等）生成运行时输入。
func (k *Kernel) BuildRuntimeSpec(ctx context.Context, b Bundle, stored, platform map[string]string) (RuntimeSpec, error) {
	if b.Terminal.Workspace == "" {
		return RuntimeSpec{}, fmt.Errorf("终端 %s 未上报工作空间根，请先让终端上线", b.Terminal.ID)
	}
	env, err := k.newStateReader(b).sessionEnv(ctx, stored)
	if err != nil {
		return RuntimeSpec{}, err
	}
	binding, err := k.sessionModel(stored)
	if err != nil {
		return RuntimeSpec{}, err
	}
	binding.applyPublic(env)
	skills := runtimeSkills(b)
	mcpServers := plugins.DiscoverMCP(b.Packages())
	for key, value := range pluginDirEnv(b, skills) {
		env[key] = value
	}
	for key, value := range platform {
		env[key] = value
	}
	dropModelRecordKeys(env)
	return RuntimeSpec{
		Bundle: b,
		Skills: skills,
		MCP:    mcpServers,
		Env:    env,
		Model: RuntimeModel{
			Protocol:  binding.Protocol,
			BaseURL:   binding.BaseURL,
			Name:      binding.Model,
			APIKey:    binding.APIKey,
			AuthToken: binding.AuthToken,
		},
	}, nil
}

// SessionContext 把 Env 里的会话选择（CWD 与插件持有的非密钥键）渲染成模型上下文段；两个运行时原样使用。
// 提示词分段键（PROMPT_*）进 SessionEnv 供页签编辑，不进本段的 KEY=value 行。
// 服务商行 id（LLM_PROVIDER_ID 等）是目录指针，不进这段。
func (s RuntimeSpec) SessionContext() string {
	keys := make([]string, 0, len(s.Env))
	for key, value := range s.Env {
		if strings.TrimSpace(value) == "" || IsPromptSectionKey(key) || ModelRecordKey(key) {
			continue
		}
		if key == KeyCWD || s.Bundle.EnvOwner(key) != "" && s.Bundle.sessionViewKey(key) {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return ""
	}
	sort.Strings(keys)
	var sb strings.Builder
	sb.WriteString("Session environment (composer selections; also in tool env). Treat these as the current selections:\n")
	for _, key := range keys {
		fmt.Fprintf(&sb, "%s=%s\n", key, strings.TrimSpace(s.Env[key]))
	}
	return strings.TrimSpace(sb.String())
}

// runtimeSkills 按插件顺序列出技能，同名技能取先出现的插件；并合成平台内置 plugin 技能。
// 可复用流程的 create-skill 在 skill 插件里，不进平台内置。
func runtimeSkills(b Bundle) []RuntimeSkill {
	seen := map[string]struct{}{}
	var out []RuntimeSkill
	// 平台内置优先：原「plugin」插件已退役。
	if b.Terminal.Workspace != "" {
		dir := platformplugin.WorkspaceSkillDir
		out = append(out, RuntimeSkill{
			Name:        platformplugin.SkillName,
			Description: platformplugin.SkillDescription(),
			Dir:         dir,
			Path:        b.Terminal.Path(dir),
		})
		seen[platformplugin.SkillName] = struct{}{}
	}
	for _, p := range b.Plugins {
		for _, sk := range p.Package.Skills {
			if _, dup := seen[sk.Name]; dup {
				continue
			}
			seen[sk.Name] = struct{}{}
			dir := path.Join(p.Dir(), sk.Dir)
			out = append(out, RuntimeSkill{Name: sk.Name, Description: sk.Description, Dir: dir, Path: b.Terminal.Path(dir)})
		}
	}
	return out
}

// AppendWorkspaceSkills 把助手技能根下用户写入的技能并入列表（跳过已有名与平台保留名）。
// skillsRoot 为缺省 Dir 前缀（如 .autoai/bots/{id}/skills）；空则要求 discovered 自带 Dir。
func AppendWorkspaceSkills(base []RuntimeSkill, workspaceRoot, skillsRoot string, discovered []RuntimeSkill) []RuntimeSkill {
	seen := map[string]struct{}{}
	out := make([]RuntimeSkill, 0, len(base)+len(discovered))
	for _, sk := range base {
		seen[sk.Name] = struct{}{}
		out = append(out, sk)
	}
	workspaceRoot = strings.TrimSpace(workspaceRoot)
	skillsRoot = strings.Trim(strings.TrimSpace(skillsRoot), "/")
	for _, sk := range discovered {
		name := strings.TrimSpace(sk.Name)
		if name == "" || platformplugin.ReservedSkillName(name) {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		dir := strings.TrimSpace(sk.Dir)
		if dir == "" {
			if skillsRoot == "" {
				continue
			}
			dir = path.Join(skillsRoot, name)
		}
		pathAbs := strings.TrimSpace(sk.Path)
		if pathAbs == "" && workspaceRoot != "" {
			pathAbs = path.Join(workspaceRoot, dir)
		}
		out = append(out, RuntimeSkill{
			Name:        name,
			Description: strings.TrimSpace(sk.Description),
			Dir:         dir,
			Path:        pathAbs,
		})
	}
	return out
}
