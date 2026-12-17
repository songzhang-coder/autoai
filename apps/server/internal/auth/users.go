package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"autoai/agent/internal/common/store"
	"github.com/google/uuid"
)

// User 是本地登录用户。
type User struct {
	ID          string
	DisplayName string
	Email       string
	AvatarURL   string
	Provider    string
}

// GetUser 按工作区用户 ID 读取 users 行；不存在返回 false。
func GetUser(ctx context.Context, st *store.Store, userID string) (User, bool) {
	userID = strings.TrimSpace(userID)
	if st == nil || userID == "" {
		return User{}, false
	}
	rows, err := st.QueryRows(ctx, `SELECT id, display_name, email, avatar_url FROM users WHERE id = $1`, userID)
	if err != nil {
		return User{}, false
	}
	defer rows.Close()
	if !rows.Next() {
		return User{}, false
	}
	var u User
	if err := rows.Scan(&u.ID, &u.DisplayName, &u.Email, &u.AvatarURL); err != nil {
		return User{}, false
	}
	return u, true
}

// UpsertIdentity 按第三方身份创建或绑定本地用户。
// created 表示这次写入了新的 users 行（新用户）。
// Google 邮箱落在 SSO_MAIL_DOMAIN 且已有同名企业 SSO 用户时，把 google identity 绑到该用户。
func UpsertIdentity(ctx context.Context, st *store.Store, provider, providerUID, email, displayName, avatarURL string) (User, bool, error) {
	if st == nil {
		return User{}, false, errors.New("store is required")
	}
	provider = strings.TrimSpace(provider)
	providerUID = strings.TrimSpace(providerUID)
	email = NormalizeEmail(email)
	displayName = strings.TrimSpace(displayName)
	avatarURL = strings.TrimSpace(avatarURL)
	if provider == "" || providerUID == "" {
		return User{}, false, errors.New("identity provider and uid are required")
	}
	if existing, ok := findIdentityUser(ctx, st, provider, providerUID); ok {
		_ = touchUserProfile(ctx, st, existing.ID, displayName, email, avatarURL)
		existing.Provider = provider
		if displayName != "" {
			existing.DisplayName = displayName
		}
		if email != "" {
			existing.Email = email
		}
		if avatarURL != "" {
			existing.AvatarURL = avatarURL
		}
		return existing, false, nil
	}
	userID, err := workspaceIDForProvider(provider, providerUID, email)
	if err != nil {
		return User{}, false, err
	}
	if linked, ok := findLinkableUser(ctx, st, provider, userID, email); ok {
		userID = linked.ID
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	created, err := insertUserIfAbsent(ctx, st, userID, displayName, email, avatarURL, now)
	if err != nil {
		return User{}, false, err
	}
	if err := insertIdentity(ctx, st, userID, provider, providerUID, email, now); err != nil {
		return User{}, created, err
	}
	_ = touchUserProfile(ctx, st, userID, displayName, email, avatarURL)
	u, ok := GetUser(ctx, st, userID)
	if !ok {
		u = User{ID: userID, DisplayName: displayName, Email: email, AvatarURL: avatarURL}
	}
	u.Provider = provider
	return u, created, nil
}

func workspaceIDForProvider(provider, providerUID, email string) (string, error) {
	switch provider {
	case ProviderSSO:
		return WorkspaceUserIDForSSO(providerUID, email)
	case ProviderGoogle:
		return WorkspaceUserIDForGoogle(providerUID, email)
	default:
		return "", errors.New("unsupported identity provider")
	}
}

func findIdentityUser(ctx context.Context, st *store.Store, provider, providerUID string) (User, bool) {
	rows, err := st.QueryRows(ctx, `
		SELECT u.id, u.display_name, u.email, u.avatar_url
		FROM user_identities i
		JOIN users u ON u.id = i.user_id
		WHERE i.provider = $1 AND i.provider_uid = $2`, provider, providerUID)
	if err != nil {
		return User{}, false
	}
	defer rows.Close()
	if !rows.Next() {
		return User{}, false
	}
	var u User
	if err := rows.Scan(&u.ID, &u.DisplayName, &u.Email, &u.AvatarURL); err != nil {
		return User{}, false
	}
	u.Provider = provider
	return u, true
}

func findLinkableUser(ctx context.Context, st *store.Store, provider, suggestedID, email string) (User, bool) {
	if u, ok := GetUser(ctx, st, suggestedID); ok {
		return u, true
	}
	if acc := DomainAccountFromSSOEmail(email); acc != "" && acc != suggestedID {
		if u, ok := GetUser(ctx, st, acc); ok {
			return u, true
		}
	}
	if email == "" || provider == ProviderSSO {
		return User{}, false
	}
	rows, err := st.QueryRows(ctx, `SELECT id, display_name, email, avatar_url FROM users WHERE email = $1 LIMIT 1`, email)
	if err != nil {
		return User{}, false
	}
	defer rows.Close()
	if !rows.Next() {
		return User{}, false
	}
	var u User
	if err := rows.Scan(&u.ID, &u.DisplayName, &u.Email, &u.AvatarURL); err != nil {
		return User{}, false
	}
	return u, true
}

func insertUserIfAbsent(ctx context.Context, st *store.Store, id, displayName, email, avatarURL, now string) (bool, error) {
	name := displayName
	if name == "" {
		name = id
	}
	rows, err := st.QueryRows(ctx, `INSERT INTO users (id, display_name, email, avatar_url, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (id) DO NOTHING
		RETURNING id`, id, name, email, avatarURL, now, now)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	return rows.Next(), nil
}

func insertIdentity(ctx context.Context, st *store.Store, userID, provider, providerUID, email, now string) error {
	id := uuid.NewString()
	return st.Exec(ctx, `INSERT INTO user_identities (id, user_id, provider, provider_uid, email, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (provider, provider_uid) DO NOTHING`, id, userID, provider, providerUID, email, now)
}

func touchUserProfile(ctx context.Context, st *store.Store, userID, displayName, email, avatarURL string) error {
	u, ok := GetUser(ctx, st, userID)
	if !ok {
		return nil
	}
	name := u.DisplayName
	if displayName != "" {
		name = displayName
	}
	mail := u.Email
	if email != "" {
		mail = email
	}
	avatar := u.AvatarURL
	if avatarURL != "" {
		avatar = avatarURL
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return st.Exec(ctx, `UPDATE users SET display_name = $2, email = $3, avatar_url = $4, updated_at = $5 WHERE id = $1`,
		userID, name, mail, avatar, now)
}

// UserAPIMap 返回 /api/auth/me 使用的用户对象。
func UserAPIMap(userID, provider string, profile User) map[string]any {
	name := strings.TrimSpace(profile.DisplayName)
	if name == "" {
		name = userID
	}
	email := strings.TrimSpace(profile.Email)
	out := map[string]any{
		"id":   userID,
		"name": name,
		"user": userID,
	}
	if email != "" {
		out["email"] = email
	}
	if strings.TrimSpace(profile.AvatarURL) != "" {
		out["avatarUrl"] = profile.AvatarURL
	}
	if provider != "" {
		out["provider"] = provider
	} else if profile.Provider != "" {
		out["provider"] = profile.Provider
	}
	return out
}
