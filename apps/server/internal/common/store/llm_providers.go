package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"autoai/agent/internal/secretbox"
)

// LLMProvider 是平台默认模型服务商的持久化记录；api_key/auth_token 仅服务端使用，绝不返回给客户端。
type LLMProvider struct {
	ID        string
	Name      string
	Protocol  string
	BaseURL   string
	Model     string
	APIKey    string
	AuthToken string
	IsDefault bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

const llmProviderColumns = `id, name, protocol, base_url, model, api_key, auth_token, is_default, created_at, updated_at`

func scanLLMProvider(row interface{ Scan(...any) error }) (LLMProvider, error) {
	var p LLMProvider
	err := row.Scan(&p.ID, &p.Name, &p.Protocol, &p.BaseURL, &p.Model, &p.APIKey, &p.AuthToken, &p.IsDefault, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

// ListLLMProviders 返回全部服务商（默认在前）。
func (s *Store) ListLLMProviders(ctx context.Context) ([]LLMProvider, error) {
	if s == nil {
		return nil, sql.ErrConnDone
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+llmProviderColumns+` FROM llm_providers ORDER BY is_default DESC, created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]LLMProvider, 0)
	for rows.Next() {
		p, err := scanLLMProvider(rows)
		if err != nil {
			return nil, err
		}
		if err := openProviderSecrets(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetLLMProvider 按 id 读取服务商。
func (s *Store) GetLLMProvider(ctx context.Context, id string) (LLMProvider, bool, error) {
	if s == nil {
		return LLMProvider{}, false, sql.ErrConnDone
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return LLMProvider{}, false, nil
	}
	p, err := scanLLMProvider(s.db.QueryRowContext(ctx, `SELECT `+llmProviderColumns+` FROM llm_providers WHERE id = $1`, id))
	if err == sql.ErrNoRows {
		return LLMProvider{}, false, nil
	}
	if err != nil {
		return LLMProvider{}, false, err
	}
	if err := openProviderSecrets(&p); err != nil {
		return LLMProvider{}, false, err
	}
	return p, true, nil
}

// CreateLLMProvider 写入一个服务商；id 由调用方生成。
func (s *Store) CreateLLMProvider(ctx context.Context, p LLMProvider) error {
	if s == nil {
		return sql.ErrConnDone
	}
	p.ID = strings.TrimSpace(p.ID)
	if p.ID == "" {
		return fmt.Errorf("llm provider id is required")
	}
	if err := sealProviderSecrets(&p); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO llm_providers
(id, name, protocol, base_url, model, api_key, auth_token, is_default)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		p.ID, strings.TrimSpace(p.Name), strings.TrimSpace(p.Protocol), strings.TrimRight(strings.TrimSpace(p.BaseURL), "/"),
		strings.TrimSpace(p.Model), p.APIKey, p.AuthToken, p.IsDefault)
	return err
}

// UpdateLLMProvider 覆盖服务商的公开字段与凭据；id 必须已存在。
func (s *Store) UpdateLLMProvider(ctx context.Context, p LLMProvider) error {
	if s == nil {
		return sql.ErrConnDone
	}
	if err := sealProviderSecrets(&p); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE llm_providers SET
	name = $2, protocol = $3, base_url = $4, model = $5, api_key = $6, auth_token = $7, updated_at = NOW()
WHERE id = $1`,
		p.ID, strings.TrimSpace(p.Name), strings.TrimSpace(p.Protocol), strings.TrimRight(strings.TrimSpace(p.BaseURL), "/"),
		strings.TrimSpace(p.Model), p.APIKey, p.AuthToken)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DeleteLLMProvider 删除服务商。
func (s *Store) DeleteLLMProvider(ctx context.Context, id string) error {
	if s == nil {
		return sql.ErrConnDone
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM llm_providers WHERE id = $1`, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// SetDefaultLLMProvider 在事务内切换默认：先清旧默认，再设置目标服务商。
func (s *Store) SetDefaultLLMProvider(ctx context.Context, id string) error {
	if s == nil {
		return sql.ErrConnDone
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return sql.ErrNoRows
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM llm_providers WHERE id = $1)`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return sql.ErrNoRows
	}
	if _, err := tx.ExecContext(ctx, `UPDATE llm_providers SET is_default = FALSE, updated_at = NOW() WHERE is_default`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE llm_providers SET is_default = TRUE, updated_at = NOW() WHERE id = $1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// DefaultLLMProvider 返回 is_default 的服务商；没有则 ok=false。
func (s *Store) DefaultLLMProvider(ctx context.Context) (LLMProvider, bool, error) {
	if s == nil {
		return LLMProvider{}, false, nil
	}
	p, err := scanLLMProvider(s.db.QueryRowContext(ctx, `SELECT `+llmProviderColumns+` FROM llm_providers WHERE is_default ORDER BY updated_at DESC LIMIT 1`))
	if err == sql.ErrNoRows {
		return LLMProvider{}, false, nil
	}
	if err != nil {
		return LLMProvider{}, false, err
	}
	if err := openProviderSecrets(&p); err != nil {
		return LLMProvider{}, false, err
	}
	return p, true, nil
}

// sealProviderSecrets 对非空凭据列做静态加密（AAD 绑定 provider id 与字段名）。空串保持空串。
func sealProviderSecrets(p *LLMProvider) error {
	if p == nil {
		return nil
	}
	var err error
	if p.APIKey, err = secretbox.Seal(p.APIKey, secretbox.AAD(p.ID, "api_key")); err != nil {
		return fmt.Errorf("llm provider %s: encrypt api_key failed", p.ID)
	}
	if p.AuthToken, err = secretbox.Seal(p.AuthToken, secretbox.AAD(p.ID, "auth_token")); err != nil {
		return fmt.Errorf("llm provider %s: encrypt auth_token failed", p.ID)
	}
	return nil
}

// openProviderSecrets 解密非空凭据列；旧明文（无 enc: 前缀）原样返回。
func openProviderSecrets(p *LLMProvider) error {
	if p == nil {
		return nil
	}
	var err error
	if p.APIKey, err = secretbox.Open(p.APIKey, secretbox.AAD(p.ID, "api_key")); err != nil {
		return fmt.Errorf("llm provider %s: decrypt api_key: %w", p.ID, err)
	}
	if p.AuthToken, err = secretbox.Open(p.AuthToken, secretbox.AAD(p.ID, "auth_token")); err != nil {
		return fmt.Errorf("llm provider %s: decrypt auth_token: %w", p.ID, err)
	}
	return nil
}
