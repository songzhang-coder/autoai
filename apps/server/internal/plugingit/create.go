package plugingit

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"autoai/agent/internal/agentloop/plugins"
	"autoai/agent/internal/gitlab"
)

// Created 平台在商店群组里建好并上架的插件仓库。
type Created struct {
	Name     string `json:"name"`
	Repo     string `json:"repo"`
	CloneURL string `json:"cloneUrl"`
}

// Create 用管理员令牌建商店仓库、写出可上架的清单、把创建者设为仓库 Owner，并给创建者安装。
func (s *Service) Create(ctx context.Context, user, botID, name string) (Created, error) {
	if !s.Enabled() {
		return Created{}, errors.New("插件 GitLab 未配置（GITLAB_URL / GITLAB_ADMIN_TOKEN）")
	}
	if err := EnsureNotPlatformPlugin(name); err != nil {
		return Created{}, err
	}
	if !plugins.SafeName(name) {
		return Created{}, fmt.Errorf("插件名 %q 无效", name)
	}
	repo := RepoPath(name)
	project := s.group + "/" + repo
	if err := s.ensureStoreRepo(ctx, repo, project); err != nil {
		return Created{}, err
	}
	listed, err := s.hasStorePlugin(ctx, project, name)
	if err != nil {
		return Created{}, err
	}
	if listed {
		return Created{}, fmt.Errorf("商店里已有插件 %s", name)
	}
	if err := s.writeStoreManifest(ctx, project, name); err != nil {
		return Created{}, err
	}
	if err := s.grantOwner(ctx, user, project); err != nil {
		return Created{}, err
	}
	s.invalidateStore(name)
	if _, err := s.Install(ctx, user, botID, name); err != nil {
		return Created{}, err
	}
	return Created{Name: name, Repo: repo, CloneURL: s.CloneURL(name)}, nil
}

func (s *Service) ensureStoreRepo(ctx context.Context, repo, project string) error {
	_, err := s.admin.GetProject(ctx, project)
	if gitlab.IsStatus(err, http.StatusNotFound) {
		group, gerr := s.admin.GetGroup(ctx, s.group)
		if gerr != nil {
			return fmt.Errorf("读取插件群组 %s 失败: %w", s.group, gerr)
		}
		if _, err = s.admin.CreateProject(ctx, group.ID, repo, repo); err != nil {
			if _, err2 := s.admin.GetProject(ctx, project); err2 != nil {
				return fmt.Errorf("创建插件仓库 %s 失败: %w", repo, err)
			}
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取插件仓库 %s 失败: %w", repo, err)
	}
	return nil
}

func (s *Service) hasStorePlugin(ctx context.Context, project, name string) (bool, error) {
	raw, err := s.admin.RawFile(ctx, project, mainBranch, plugins.ManifestRelPath, 1<<20)
	if err != nil {
		if gitlab.IsStatus(err, http.StatusNotFound) {
			return false, nil
		}
		if _, berr := s.admin.BranchCommit(ctx, project, mainBranch); berr != nil {
			return false, nil
		}
		return false, fmt.Errorf("读取插件 %s 的清单: %w", name, err)
	}
	man, err := plugins.ParseManifest(raw)
	return err == nil && man.Name == name, nil
}

func (s *Service) writeStoreManifest(ctx context.Context, project, name string) error {
	body := fmt.Sprintf(`{"name":%q,"version":"0.1.0","autoai":{"apiVersion":"3"}}`, name)
	if err := s.admin.WriteFile(ctx, project, mainBranch, plugins.ManifestRelPath, body, "上架 "+name); err != nil {
		return fmt.Errorf("写出插件 %s 的清单: %w", name, err)
	}
	return nil
}

func (s *Service) grantOwner(ctx context.Context, user, project string) error {
	acc, err := s.Account(ctx, user)
	if err != nil {
		return err
	}
	if err := s.admin.EnsureProjectMember(ctx, project, acc.UserID, owner); err != nil {
		return fmt.Errorf("把 %s 设为 %s 的 Owner 失败: %w", acc.Username, project, err)
	}
	return nil
}
