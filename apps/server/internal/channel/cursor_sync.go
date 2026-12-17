package channel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"autoai/agent/internal/agentloop/mcp"
	"autoai/agent/internal/common/app"
	"autoai/agent/internal/desktop"
	"autoai/agent/internal/kernel"
	"autoai/agent/internal/linuxhost"
)

// CursorSkillsSync 把运行时输入的技能写进 Cursor 会话目录（经工作空间运行时写入）。
type CursorSkillsSync struct {
	// Desk 会话工作空间：所有读写经其运行时完成。
	Desk desktop.Executor
	// Cwd Cursor 会话目录（工作空间内绝对路径）。
	Cwd    string
	Skills []kernel.RuntimeSkill
}

// cursorLaunch Cursor 适配器对运行时输入的投影：进程环境、写进会话目录的技能、经 ACP 交付的 MCP、模型与凭据。
type cursorLaunch struct {
	Env       map[string]string
	Skills    CursorSkillsSync
	MCP       []mcp.ServerConfig
	Model     string
	APIKey    string
	AuthToken string
}

// cursorLaunchOf 进程环境取 Spec.Env 在终端上的投影；MCP 按该环境展开 ${VAR}；模型凭据只交给 auth.json 兑换。
func cursorLaunchOf(spec kernel.RuntimeSpec, desk desktop.Desktop, cwd string) (cursorLaunch, error) {
	return cursorLaunchOfHost(nil, nil, "", spec, desk, cwd)
}

func cursorLaunchOfHost(host *linuxhost.Host, deskMgr *desktop.Manager, userID string, spec kernel.RuntimeSpec, desk desktop.Desktop, cwd string) (cursorLaunch, error) {
	env, err := linuxhost.PrepareGuestEnv(host, deskMgr, userID, desk, spec.Env)
	if err != nil {
		return cursorLaunch{}, err
	}
	return cursorLaunch{
		Env:       env,
		Skills:    CursorSkillsSync{Desk: desk, Cwd: cwd, Skills: spec.Skills},
		MCP:       cursorMCPServers(spec.MCP, env),
		Model:     spec.Model.Name,
		APIKey:    spec.Model.APIKey,
		AuthToken: spec.Model.AuthToken,
	}, nil
}

// cursorMCPServers 平台 autoai-host 加插件 MCP，${VAR} 按 cursor-agent 进程环境展开。
func cursorMCPServers(plugin []mcp.ServerConfig, env map[string]string) []mcp.ServerConfig {
	out := []mcp.ServerConfig{app.HostMCPServer(env)}
	for _, cfg := range plugin {
		row := mcp.ExpandConfig(cfg, env)
		row.Name = "autoai-" + cfg.Name
		out = append(out, row)
	}
	return out
}

// SyncCursorSkills 把技能目录逐文件写到 .cursor/skills/<name>/；上一轮登记过、本轮不再有的技能目录删除。
// 技能源文件读自工作空间里的插件克隆，读写都经工作空间运行时。
func SyncCursorSkills(ctx context.Context, req CursorSkillsSync) error {
	if strings.TrimSpace(req.Cwd) == "" || req.Desk == nil {
		return errors.New("cursor skills sync requires desk and cwd")
	}
	skillsRoot := path.Join(req.Cwd, ".cursor", "skills")
	managedPath := path.Join(skillsRoot, ".autoai-managed.json")
	prev, err := readManagedNameList(ctx, req.Desk, managedPath)
	if err != nil {
		return err
	}
	wanted := map[string]struct{}{}
	managed := make([]string, 0, len(req.Skills))
	for _, sk := range req.Skills {
		wanted[sk.Name] = struct{}{}
		dst := path.Join(skillsRoot, sk.Name)
		if _, err := req.Desk.Stat(ctx, sk.Dir); err != nil {
			return fmt.Errorf("技能 %s 源目录不可用（%s）: %w", sk.Name, sk.Dir, err)
		}
		if err := req.Desk.Remove(ctx, dst); err != nil {
			return err
		}
		if err := copyWorkspaceDir(ctx, req.Desk, sk.Dir, dst); err != nil {
			return fmt.Errorf("技能 %s: %w", sk.Name, err)
		}
		managed = append(managed, sk.Name)
	}
	for _, old := range prev {
		if _, ok := wanted[old]; ok {
			continue
		}
		if err := req.Desk.Remove(ctx, path.Join(skillsRoot, old)); err != nil {
			return err
		}
	}
	return writeManagedNameList(ctx, req.Desk, managedPath, managed)
}

// copyWorkspaceDir 在工作空间内把 src 目录逐文件复制到 dst。
func copyWorkspaceDir(ctx context.Context, desk desktop.Executor, src, dst string) error {
	ents, err := desk.ReadDir(ctx, src, true)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if e.IsDir {
			continue
		}
		rel := path.Clean(strings.ReplaceAll(e.Name, `\`, "/"))
		data, _, err := desk.Read(ctx, path.Join(src, rel))
		if err != nil {
			return err
		}
		if err := desk.Write(ctx, path.Join(dst, rel), data); err != nil {
			return err
		}
	}
	return nil
}

// readWorkspaceFile 读工作空间文件；文件不存在时返回 nil 且无错误。
func readWorkspaceFile(ctx context.Context, desk desktop.Executor, p string) ([]byte, error) {
	raw, _, err := desk.Read(ctx, p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return raw, err
}

// readManagedNameList 读平台登记的受管名单（{"names": [...]}）；文件缺失或内容无效时为空名单。
func readManagedNameList(ctx context.Context, desk desktop.Executor, p string) ([]string, error) {
	raw, err := readWorkspaceFile(ctx, desk, p)
	if err != nil || raw == nil {
		return nil, err
	}
	var payload struct {
		Names []string `json:"names"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return nil, nil
	}
	return payload.Names, nil
}

// writeManagedNameList 去重后写受管名单。
func writeManagedNameList(ctx context.Context, desk desktop.Executor, p string, names []string) error {
	cleaned := make([]string, 0, len(names))
	seen := map[string]struct{}{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if _, ok := seen[n]; ok {
			continue
		}
		seen[n] = struct{}{}
		cleaned = append(cleaned, n)
	}
	raw, err := json.MarshalIndent(map[string]any{"names": cleaned}, "", "  ")
	if err != nil {
		return err
	}
	return desk.Write(ctx, p, raw)
}
