package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// UserDeployEnvironmentsRecord 是登录用户级 Deploy 测试环境配置。
type UserDeployEnvironmentsRecord struct {
	OwnerUserID  string
	Environments []any
	DefaultHost  string
	Version      int
	Fingerprint  string
}

// GetUserDeployEnvironments 读取用户级 Deploy 环境；无行时返回空列表。
func (s *Store) GetUserDeployEnvironments(ctx context.Context, ownerUserID string) (UserDeployEnvironmentsRecord, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return UserDeployEnvironmentsRecord{}, errors.New("owner_user_id is required")
	}
	row := s.queryRow(ctx, `SELECT environments_json, default_host, version, fingerprint
		FROM user_deploy_environments WHERE owner_user_id = $1`, ownerUserID)
	var environmentsText, defaultHost, fingerprint string
	var version int
	err := row.Scan(&environmentsText, &defaultHost, &version, &fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return UserDeployEnvironmentsRecord{
			OwnerUserID:  ownerUserID,
			Environments: []any{},
			DefaultHost:  "",
			Version:      0,
			Fingerprint:  "",
		}, nil
	}
	if err != nil {
		return UserDeployEnvironmentsRecord{}, err
	}
	environments := []any{}
	if strings.TrimSpace(environmentsText) != "" {
		if err := json.Unmarshal([]byte(environmentsText), &environments); err != nil {
			return UserDeployEnvironmentsRecord{}, err
		}
	}
	if environments == nil {
		environments = []any{}
	}
	return UserDeployEnvironmentsRecord{
		OwnerUserID:  ownerUserID,
		Environments: environments,
		DefaultHost:  strings.TrimSpace(defaultHost),
		Version:      version,
		Fingerprint:  fingerprint,
	}, nil
}

// UpsertUserDeployEnvironments 写入用户级 Deploy 环境；fingerprint 变化时 version 递增。
func (s *Store) UpsertUserDeployEnvironments(ctx context.Context, ownerUserID string, environments []any, defaultHost string) (UserDeployEnvironmentsRecord, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	if ownerUserID == "" {
		return UserDeployEnvironmentsRecord{}, errors.New("owner_user_id is required")
	}
	if environments == nil {
		environments = []any{}
	}
	defaultHost = strings.TrimSpace(defaultHost)
	normalized := map[string]any{
		"environments": environments,
		"defaultHost":  defaultHost,
	}
	fingerprint, err := fingerprintJSON(normalized)
	if err != nil {
		return UserDeployEnvironmentsRecord{}, err
	}
	existing, err := s.GetUserDeployEnvironments(ctx, ownerUserID)
	if err != nil {
		return UserDeployEnvironmentsRecord{}, err
	}
	version := 1
	if existing.Version > 0 {
		version = existing.Version
		if existing.Fingerprint != fingerprint {
			version++
		}
	}
	environmentsJSON, err := marshalJSON(environments)
	if err != nil {
		return UserDeployEnvironmentsRecord{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = s.exec(ctx, `INSERT INTO user_deploy_environments
		(owner_user_id, environments_json, default_host, version, fingerprint, created_at, updated_at)
		VALUES ($1, $2::jsonb, $3, $4, $5, $6, $7)
		ON CONFLICT(owner_user_id) DO UPDATE SET
			environments_json = EXCLUDED.environments_json,
			default_host = EXCLUDED.default_host,
			version = EXCLUDED.version,
			fingerprint = EXCLUDED.fingerprint,
			updated_at = EXCLUDED.updated_at`,
		ownerUserID, environmentsJSON, defaultHost, version, fingerprint, now, now)
	if err != nil {
		return UserDeployEnvironmentsRecord{}, err
	}
	return UserDeployEnvironmentsRecord{
		OwnerUserID:  ownerUserID,
		Environments: environments,
		DefaultHost:  defaultHost,
		Version:      version,
		Fingerprint:  fingerprint,
	}, nil
}
