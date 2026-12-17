package auth

import (
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const desktopLoginTTL = 10 * time.Minute

type desktopLogin struct {
	Token     string
	User      string
	ExpiresAt time.Time
	Ready     bool
}

var (
	desktopMu     sync.Mutex
	desktopLogins = map[string]*desktopLogin{}
	desktopDone   = map[string]time.Time{}
)

func pruneDesktopLocked() {
	now := time.Now()
	for id, item := range desktopLogins {
		if now.After(item.ExpiresAt) {
			delete(desktopLogins, id)
		}
	}
	for id, at := range desktopDone {
		if now.Sub(at) > desktopLoginTTL {
			delete(desktopDone, id)
		}
	}
}

func markDesktopDoneLocked(deviceID string) {
	desktopDone[deviceID] = time.Now()
}

// StartDesktopLogin 创建桌面授权码，浏览器登录成功后绑定会话。
func StartDesktopLogin() string {
	id := uuid.NewString()
	desktopMu.Lock()
	pruneDesktopLocked()
	desktopLogins[id] = &desktopLogin{ExpiresAt: time.Now().Add(desktopLoginTTL)}
	desktopMu.Unlock()
	return id
}

// CompleteDesktopLogin 把网页登录会话绑定到桌面授权码。
func CompleteDesktopLogin(deviceID, token, user string) bool {
	deviceID = strings.TrimSpace(deviceID)
	token = strings.TrimSpace(token)
	user = strings.TrimSpace(user)
	if deviceID == "" || token == "" || user == "" {
		return false
	}
	desktopMu.Lock()
	defer desktopMu.Unlock()
	pruneDesktopLocked()
	item, ok := desktopLogins[deviceID]
	if !ok || time.Now().After(item.ExpiresAt) {
		delete(desktopLogins, deviceID)
		return false
	}
	item.Token = token
	item.User = user
	item.Ready = true
	markDesktopDoneLocked(deviceID)
	return true
}

// DesktopLoginApproved 授权码已完成（含桌面 poll 刚取走的短暂窗口）。
func DesktopLoginApproved(deviceID string) bool {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return false
	}
	desktopMu.Lock()
	defer desktopMu.Unlock()
	pruneDesktopLocked()
	if at, ok := desktopDone[deviceID]; ok && time.Since(at) <= desktopLoginTTL {
		return true
	}
	item, ok := desktopLogins[deviceID]
	return ok && item.Ready && time.Now().Before(item.ExpiresAt)
}

// PollDesktopLogin 查询桌面授权。
// ready：本次取出 token；done：token 已被取走；expired：未知或过期。
func PollDesktopLogin(deviceID string) (token, user string, ready, expired, done bool) {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return "", "", false, true, false
	}
	desktopMu.Lock()
	defer desktopMu.Unlock()
	pruneDesktopLocked()
	item, ok := desktopLogins[deviceID]
	if !ok {
		if at, consumed := desktopDone[deviceID]; consumed && time.Since(at) <= desktopLoginTTL {
			return "", "", false, false, true
		}
		return "", "", false, true, false
	}
	if time.Now().After(item.ExpiresAt) {
		delete(desktopLogins, deviceID)
		return "", "", false, true, false
	}
	if !item.Ready {
		return "", "", false, false, false
	}
	token, user = item.Token, item.User
	delete(desktopLogins, deviceID)
	markDesktopDoneLocked(deviceID)
	return token, user, true, false, false
}
