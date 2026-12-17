package plugingit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"path"
	"strings"
	"sync"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/agentloop/plugins/platformplugin"
	"autoai/agent/internal/desktop"
)

// 工作空间里的插件约定（路径相对工作区根）：
//
//	autoai-plugins/<botID>/<插件>/  已装插件的 git 克隆（plugins.WorkspaceDir）
//	.autoai/plugins-gitlab.json    插件脚本访问 GitLab 用：{gitlabUrl, group, username, token}
//	.autoai/plugins-git-credentials git credential store 文件，全局 git 配置按插件 GitLab 地址指向它
const (
	WorkspaceConfigFile = ".autoai/plugins-gitlab.json"
	workspaceCredFile   = ".autoai/plugins-git-credentials"
)

// WorkspaceConfig 写进工作空间的插件 GitLab 配置。
type WorkspaceConfig struct {
	GitLabURL string `json:"gitlabUrl"`
	Group     string `json:"group"`
	Username  string `json:"username"`
	Token     string `json:"token"`
}

// preparedSet 已写好凭据的终端（用户 + 终端 → 令牌），同一令牌只写一次；同一终端的准备串行执行。
type preparedSet struct {
	mu    sync.Mutex
	done  map[string]string
	locks sync.Map // key → *sync.Mutex
}

func (p *preparedSet) lock(key string) func() {
	l, _ := p.locks.LoadOrStore(key, &sync.Mutex{})
	mu := l.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func (p *preparedSet) has(key, token string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done[key] == token
}

func (p *preparedSet) put(key, token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.done == nil {
		p.done = map[string]string{}
	}
	p.done[key] = token
}

// Prepare 确保目标有 git，并把插件 GitLab 凭据写入工作区（安装/更新单插件前用）。
func (s *Service) Prepare(ctx context.Context, userID string, desk desktop.Desktop) error {
	if !s.Enabled() || desk == nil {
		return nil
	}
	if _, err := desk.EnsureGit(ctx); err != nil {
		return fmt.Errorf("准备 Git 失败: %w", err)
	}
	desktop.ReportProgress(ctx, "写入插件仓库凭据")
	if err := s.prepareCredentials(ctx, userID, desk); err != nil {
		return fmt.Errorf("写入插件凭据失败: %w", err)
	}
	if err := syncPlatformPluginSkill(ctx, desk); err != nil {
		slog.Warn("platform plugin skill sync", "err", err)
	}
	return nil
}

// syncPlatformPluginSkill 把平台内置 plugin 技能写到工作空间，供 Agent 与 Cursor skills 同步。
func syncPlatformPluginSkill(ctx context.Context, desk desktop.Desktop) error {
	if desk == nil {
		return nil
	}
	return platformplugin.WalkSkillFiles(func(rel string, data []byte) error {
		return desk.Write(ctx, path.Join(platformplugin.WorkspaceSkillDir, rel), data)
	})
}

// Provision 在已 Ensure 的工作区上供给插件：写凭据并与已装插件对齐。
func (s *Service) Provision(ctx context.Context, userID string, desk desktop.Desktop) error {
	if err := s.Prepare(ctx, userID, desk); err != nil {
		return err
	}
	return s.Sync(ctx, userID, desk)
}

func (s *Service) prepareCredentials(ctx context.Context, userID string, desk desktop.Desktop) error {
	acc, err := s.Account(ctx, userID)
	if err != nil {
		return err
	}
	key := userID + "|" + desk.Target().Key()
	if s.prepared.has(key, acc.Token) {
		return nil
	}
	defer s.prepared.lock(key)()
	if s.prepared.has(key, acc.Token) {
		return nil
	}
	if !s.tokenValid(ctx, acc.Token) {
		s.ResetAccount(ctx, userID)
		if acc, err = s.Account(ctx, userID); err != nil {
			return err
		}
	}
	if err := s.writeCredentials(ctx, desk, acc); err != nil {
		return err
	}
	if err := s.syncMember(ctx, userID, acc.UserID); err != nil {
		slog.Warn("plugin group role sync failed", "user", userID, "err", err)
	}
	s.prepared.put(key, acc.Token)
	return nil
}

func (s *Service) writeCredentials(ctx context.Context, desk desktop.Desktop, acc Account) error {
	base := s.admin.BaseURL()
	cfg, _ := json.MarshalIndent(WorkspaceConfig{GitLabURL: base, Group: s.group, Username: acc.Username, Token: acc.Token}, "", "  ")
	if err := desk.Write(ctx, WorkspaceConfigFile, append(cfg, '\n')); err != nil {
		return fmt.Errorf("写入 %s: %w", WorkspaceConfigFile, err)
	}
	u, err := url.Parse(base)
	if err != nil {
		return err
	}
	u.User = url.UserPassword(acc.Username, acc.Token)
	if err := desk.Write(ctx, workspaceCredFile, []byte(u.String()+"\n")); err != nil {
		return fmt.Errorf("写入 %s: %w", workspaceCredFile, err)
	}
	if !desk.Target().IsClient() {
		_ = execOK(ctx, desk, "chmod", "600", WorkspaceConfigFile, workspaceCredFile)
	}
	root := strings.TrimRight(strings.ReplaceAll(desk.WorkspaceRoot(), `\`, "/"), "/")
	helper := "store --file=" + path.Join(root, workspaceCredFile)
	return execOK(ctx, desk, "git", "config", "--global", "--replace-all", "credential."+base+".helper", helper)
}

// cacheExclude 插件克隆本地忽略的运行产物（写在 .git/info/exclude，不入库）。
const cacheExclude = "__pycache__/"

func excludeCaches(ctx context.Context, desk desktop.Desktop, botID string) {
	root := path.Join(plugins.WorkspaceDir, botID)
	ents, err := desk.ReadDir(ctx, root, false)
	if err != nil {
		return
	}
	for _, e := range ents {
		if !e.IsDir {
			continue
		}
		gitDir := path.Join(root, e.Name, ".git")
		if info, err := desk.Stat(ctx, gitDir); err != nil || !info.IsDir {
			continue
		}
		file := path.Join(gitDir, "info", "exclude")
		raw, _, _ := desk.Read(ctx, file)
		if hasLine(string(raw), cacheExclude) {
			continue
		}
		text := string(raw)
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		_ = desk.Write(ctx, file, []byte(text+cacheExclude+"\n"))
	}
}

func hasLine(text, line string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) == line {
			return true
		}
	}
	return false
}

func execOK(ctx context.Context, desk desktop.Desktop, argv ...string) error {
	res, err := desk.Exec(ctx, desktop.ExecReq{Argv: argv, Dir: ".", TimeoutMs: 120_000})
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		return fmt.Errorf("%s 退出码 %d: %s", argv[0], res.ExitCode, msg)
	}
	return nil
}
