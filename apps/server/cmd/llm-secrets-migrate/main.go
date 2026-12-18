// llm-secrets-migrate 对 agent.llm_providers 的 api_key/auth_token 做一次性静态加密回填或反向解密。
//
// 用法（在 apps/server 下）：
//
//	go run ./cmd/llm-secrets-migrate --dry-run     # 只统计，不写库
//	go run ./cmd/llm-secrets-migrate               # 把明文行加密为 enc:<version>:...
//	go run ./cmd/llm-secrets-migrate --decrypt     # 回滚：把密文行还原为明文（需对应密钥版本）
//
// 不打印任何明文/密文值，只输出行数统计与 provider id/字段错误。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"autoai/agent/internal/common/store"
	"autoai/agent/internal/secretbox"
)

type rowUpdate struct {
	id        string
	apiKey    string
	authToken string
}

func main() {
	dryRun := flag.Bool("dry-run", false, "只统计需要处理的行，不修改数据库")
	decrypt := flag.Bool("decrypt", false, "反向解密（把 enc: 密文还原为明文，用于回滚）")
	flag.Parse()

	if err := run(*dryRun, *decrypt); err != nil {
		fmt.Fprintln(os.Stderr, "llm-secrets-migrate:", err)
		os.Exit(1)
	}
}

func run(dryRun, decrypt bool) error {
	cfg, err := secretbox.LoadFromEnv()
	if err != nil {
		return fmt.Errorf("加载密钥配置失败: %w", err)
	}
	if cfg.Unconfigured {
		return fmt.Errorf("未配置 AUTOBOT_SECRET_KEY / AUTOBOT_SECRET_KEYS，无法执行静态加密迁移")
	}
	if err := secretbox.InitFromEnv(); err != nil {
		return err
	}
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		return fmt.Errorf("DATABASE_URL 未设置")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		return fmt.Errorf("连接数据库失败: %w", err)
	}
	defer st.Close()
	db := st.DB()

	rows, err := db.QueryContext(ctx, `SELECT id, api_key, auth_token FROM agent.llm_providers ORDER BY id`)
	if err != nil {
		return fmt.Errorf("读取 llm_providers 失败: %w", err)
	}
	total, pending, already, updates := 0, 0, 0, make([]rowUpdate, 0)
	for rows.Next() {
		var id, apiKey, authToken string
		if err := rows.Scan(&id, &apiKey, &authToken); err != nil {
			_ = rows.Close()
			return fmt.Errorf("扫描 llm_providers 失败: %w", err)
		}
		total++
		nextAPI, nextToken := apiKey, authToken
		rowNeeds := false
		for _, field := range []struct {
			name  string
			value string
			dst   *string
		}{
			{"api_key", apiKey, &nextAPI},
			{"auth_token", authToken, &nextToken},
		} {
			if field.value == "" {
				continue
			}
			if decrypt {
				if !secretbox.IsEncrypted(field.value) {
					continue
				}
				plain, err := secretbox.Open(field.value, secretbox.AAD(id, field.name))
				if err != nil {
					_ = rows.Close()
					return fmt.Errorf("provider %s 字段 %s 解密失败: %w", id, field.name, err)
				}
				*field.dst = plain
				rowNeeds = true
				pending++
				continue
			}
			if secretbox.IsEncrypted(field.value) {
				already++
				continue
			}
			sealed, err := secretbox.Seal(field.value, secretbox.AAD(id, field.name))
			if err != nil {
				_ = rows.Close()
				return fmt.Errorf("provider %s 字段 %s 加密失败: %w", id, field.name, err)
			}
			*field.dst = sealed
			rowNeeds = true
			pending++
		}
		if rowNeeds {
			updates = append(updates, rowUpdate{id: id, apiKey: nextAPI, authToken: nextToken})
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	mode := "encrypt"
	if decrypt {
		mode = "decrypt"
	}
	fmt.Printf("mode=%s total=%d pending_fields=%d already_encrypted_fields=%d pending_rows=%d\n", mode, total, pending, already, len(updates))
	if dryRun || len(updates) == 0 {
		if dryRun {
			fmt.Println("dry-run: no database changes")
		}
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, u := range updates {
		if _, err := tx.ExecContext(ctx, `UPDATE agent.llm_providers SET api_key = $2, auth_token = $3, updated_at = NOW() WHERE id = $1`, u.id, u.apiKey, u.authToken); err != nil {
			return fmt.Errorf("更新 provider %s 失败: %w", u.id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	fmt.Printf("updated_rows=%d\n", len(updates))
	return nil
}
