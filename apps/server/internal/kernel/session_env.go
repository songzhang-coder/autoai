package kernel

import (
	"context"
	"database/sql"
	"errors"
)

// ErrSessionTerminal 会话终端不可用，无法按其插件判定写入。
type ErrSessionTerminal struct{ Err error }

func (e ErrSessionTerminal) Error() string { return "会话终端不可用: " + e.Err.Error() }
func (e ErrSessionTerminal) Unwrap() error { return e.Err }

// WriteSessionEnv 校验并合并写入会话环境，返回会话环境视图的变化（消失的键为空串）。
// caller 为发起写入的插件，空串表示用户；patch 中空串删除该键。
// 会话终端不可用时，用户仍可写平台保留键（例如切到另一台终端）。
func (k *Kernel) WriteSessionEnv(ctx context.Context, user, sessionID, caller string, patch map[string]string) (map[string]string, error) {
	prev, err := k.store.GetSessionOverrideEnv(ctx, user, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		prev = map[string]string{}
	} else if err != nil {
		return nil, err
	}
	next := mergeSessionEnv(prev, patch)
	b, resolveErr := k.ResolveSession(ctx, user, sessionID, next)
	if resolveErr != nil {
		if (Bundle{}).CheckEnvWrite(caller, patch) != nil {
			return nil, ErrSessionTerminal{Err: resolveErr}
		}
	} else if err := b.CheckEnvWrite(caller, patch); err != nil {
		return nil, err
	}
	if err := k.store.UpsertSessionOverrideEnv(ctx, user, sessionID, patch); err != nil {
		return nil, err
	}
	if resolveErr != nil {
		return diffSessionEnv(prev, next), nil
	}
	before, err := k.SessionEnv(ctx, b, prev)
	if err != nil {
		return nil, err
	}
	after, err := k.SessionEnv(ctx, b, next)
	if err != nil {
		return nil, err
	}
	return diffSessionEnv(before, after), nil
}

// mergeSessionEnv 与 UpsertSessionOverrideEnv 同一合并语义：patch 中空串删除该键，未出现的键保留。
func mergeSessionEnv(prev, patch map[string]string) map[string]string {
	out := make(map[string]string, len(prev)+len(patch))
	for k, v := range prev {
		out[k] = v
	}
	for k, v := range patch {
		if v == "" {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	return out
}

// diffSessionEnv 两份会话环境的差异：变化或新增的键给新值，消失的键给空串。
func diffSessionEnv(before, after map[string]string) map[string]string {
	changed := map[string]string{}
	for k, v := range after {
		if before[k] != v {
			changed[k] = v
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			changed[k] = ""
		}
	}
	return changed
}
