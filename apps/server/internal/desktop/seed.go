package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
)

const (
	platformDesktopSeedFile = "platform-desktop-seed.json"
	desktopSeedPending      = "pending"
	desktopSeedDone         = "done"
	desktopSeedTimeout      = 3 * time.Minute
)

type platformDesktopSeed struct {
	Status string `json:"status"`
}

// MarkDesktopSeedPending 新用户写入待初始化标记；列表 GET 与再次登录会继续创建。
func (m *Manager) MarkDesktopSeedPending(userID string) error {
	if m == nil {
		return errors.New("desktop manager unavailable")
	}
	userID = strings.TrimSpace(userID)
	if err := ValidateUser(userID); err != nil {
		return err
	}
	if m.desktopSeedStatus(userID) == desktopSeedDone {
		return nil
	}
	return m.writeDesktopSeed(userID, desktopSeedPending)
}

// SeedPlatformDesktop 新用户还没有云桌面时后台创建一台。
// 仅处理 pending 标记的账号；已有云桌面或已完成初始化立即返回。
// 返回 true 表示正在创建。
func (m *Manager) SeedPlatformDesktop(userID string, start func(context.Context, string) (string, error)) bool {
	if m == nil {
		return false
	}
	userID = strings.TrimSpace(userID)
	if err := ValidateUser(userID); err != nil {
		return false
	}
	if existing, ok, err := m.FindPlatformTerminal(userID, PlatformFlavorUbuntu); err == nil && ok && strings.TrimSpace(existing.ID) != "" {
		_ = m.writeDesktopSeed(userID, desktopSeedDone)
		return false
	}
	// 已有任意平台云桌面也算完成种子（兼容旧用户）。
	if existing, ok, err := m.FindPlatformTerminal(userID); err == nil && ok && strings.TrimSpace(existing.ID) != "" {
		_ = m.writeDesktopSeed(userID, desktopSeedDone)
		return false
	}
	if m.desktopSeedStatus(userID) != desktopSeedPending {
		return false
	}
	if start == nil {
		return false
	}
	m.mu.Lock()
	if m.seeding == nil {
		m.seeding = map[string]bool{}
	}
	if m.seeding[userID] {
		m.mu.Unlock()
		return true
	}
	m.seeding[userID] = true
	m.mu.Unlock()
	go m.runDesktopSeed(userID, start)
	return true
}

func (m *Manager) runDesktopSeed(userID string, start func(context.Context, string) (string, error)) {
	defer func() {
		m.mu.Lock()
		delete(m.seeding, userID)
		m.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), desktopSeedTimeout)
	defer cancel()
	view, err := m.CreatePlatformTerminal(ctx, userID, PlatformFlavorUbuntu, start)
	if err == nil || errors.Is(err, ErrPlatformDesktopExists) {
		if id := strings.TrimSpace(view.ID); id != "" {
			if d, readyErr := m.ReadyWorkspace(ctx, userID, id); readyErr == nil {
				m.Release(userID, d.DeviceID())
			}
		}
		_ = m.writeDesktopSeed(userID, desktopSeedDone)
	}
}

func (m *Manager) desktopSeedStatus(userID string) string {
	if m == nil {
		return ""
	}
	raw, err := ReadStateFile(m.agentsRoot, userID, platformDesktopSeedFile)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		return ""
	}
	var file platformDesktopSeed
	if err := json.Unmarshal(raw, &file); err != nil {
		return ""
	}
	switch strings.TrimSpace(file.Status) {
	case desktopSeedPending, desktopSeedDone:
		return strings.TrimSpace(file.Status)
	default:
		return ""
	}
}

func (m *Manager) writeDesktopSeed(userID, status string) error {
	raw, err := json.MarshalIndent(platformDesktopSeed{Status: status}, "", "  ")
	if err != nil {
		return err
	}
	return WriteStateFile(m.agentsRoot, userID, platformDesktopSeedFile, raw, 0o644)
}
