package kernel

import (
	"context"
	"path"
	"strings"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/platformplugin"
	"autoai/agent/internal/desktop"
)

// DiscoverWorkspaceSkills 扫描助手技能根 skillsRoot/<name>/SKILL.md（相对工作区根）。
// skillsRoot 为空、desk 失败或空目录时返回 nil。工作区根 .autoai/skills 不再发现，避免多助手串扰。
func DiscoverWorkspaceSkills(ctx context.Context, desk desktop.Executor, workspaceAbs, skillsRoot string) []RuntimeSkill {
	if desk == nil {
		return nil
	}
	root := strings.Trim(strings.TrimSpace(skillsRoot), "/")
	if root == "" || strings.Contains(root, "..") {
		return nil
	}
	ents, err := desk.ReadDir(ctx, root, false)
	if err != nil || len(ents) == 0 {
		return nil
	}
	workspaceAbs = strings.TrimSpace(workspaceAbs)
	var out []RuntimeSkill
	for _, ent := range ents {
		if !ent.IsDir {
			continue
		}
		name := strings.TrimSpace(ent.Name)
		if name == "" || platformplugin.ReservedSkillName(name) || strings.HasPrefix(name, ".") {
			continue
		}
		rel := path.Join(root, name)
		raw, _, err := desk.Read(ctx, path.Join(rel, "SKILL.md"))
		if err != nil || len(raw) == 0 {
			continue
		}
		desc := plugins.ParseSkillDescription(string(raw))
		if desc == "" {
			desc = "工作区技能 " + name
		}
		abs := ""
		if workspaceAbs != "" {
			abs = path.Join(workspaceAbs, rel)
		}
		out = append(out, RuntimeSkill{Name: name, Description: desc, Dir: rel, Path: abs})
	}
	return out
}
