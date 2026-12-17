package runner

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

const cursorCreatePlanToolName = "CreatePlan"

var planSlugUnsafe = regexp.MustCompile(`[^a-zA-Z0-9._\p{Han}-]+`)

// normalizeCursorCreatePlanToPermission
// 业务逻辑：把 cursor/create_plan 摊平为 CreatePlan 形的 permission.request，
// 并尽量把计划正文落到仓库 `.plan/*.md`，供前端打开 + Build。
func normalizeCursorCreatePlanToPermission(p *Process, params map[string]any) map[string]any {
	if params == nil {
		params = map[string]any{}
	}
	toolCallID, _ := params["toolCallId"].(string)
	name := strings.TrimSpace(stringValue(params["name"]))
	overview := strings.TrimSpace(stringValue(params["overview"]))
	plan := strings.TrimSpace(stringValue(params["plan"]))
	message := overview
	if message == "" {
		message = name
	}
	if message == "" {
		message = "确认计划后将退出 Plan 模式并开始实现"
	}
	input := map[string]any{}
	if name != "" {
		input["name"] = name
	}
	if overview != "" {
		input["overview"] = overview
	}
	if plan != "" {
		input["plan"] = plan
	}
	if todos, ok := params["todos"]; ok && todos != nil {
		input["todos"] = todos
	}
	if phases, ok := params["phases"]; ok && phases != nil {
		input["phases"] = phases
	}
	if rel, err := writeCursorPlanFile(p, name, plan, overview); err == nil && rel != "" {
		input["planFilePath"] = rel
	}
	return map[string]any{
		"requestId":  uuid.NewString(),
		"title":      cursorCreatePlanToolName,
		"toolCallId": strings.TrimSpace(toolCallID),
		"message":    message,
		"input":      input,
	}
}

// buildCursorCreatePlanResult 官方 create_plan 回包：allow→accepted（可带 planUri），deny→rejected。
func buildCursorCreatePlanResult(behavior string, params map[string]any, ask *cursorAskPending) map[string]any {
	if strings.TrimSpace(behavior) == "allow" {
		outcome := map[string]any{
			"outcome": "accepted",
		}
		if uri := planURIFromAsk(ask); uri != "" {
			outcome["planUri"] = uri
		}
		return map[string]any{"outcome": outcome}
	}
	outcome := map[string]any{
		"outcome": "rejected",
	}
	if reason := strings.TrimSpace(stringValue(params["message"])); reason != "" {
		outcome["reason"] = reason
	}
	return map[string]any{"outcome": outcome}
}

// planURIFromAsk 从挂起 plan 的 permission Flat 取出计划路径，供 accepted.planUri。
func planURIFromAsk(ask *cursorAskPending) string {
	if ask == nil || ask.Flat == nil {
		return ""
	}
	input, _ := ask.Flat["input"].(map[string]any)
	if input == nil {
		return ""
	}
	return strings.TrimSpace(stringValue(input["planFilePath"]))
}

// writeCursorPlanFile 经工作空间写入 cwd/.plan/{slug}.md，返回仓库相对路径。
func writeCursorPlanFile(p *Process, name, plan, overview string) (string, error) {
	cwd := processWorkspaceDir(p)
	if cwd == "" {
		return "", fmt.Errorf("cursor plan: empty workspace dir")
	}
	body := strings.TrimSpace(plan)
	if body == "" {
		return "", fmt.Errorf("cursor plan: empty plan body")
	}
	slug := sanitizePlanSlug(name)
	if slug == "" {
		slug = "plan-" + uuid.NewString()[:8]
	}
	fileName := slug + ".md"
	absPath := filepath.Join(cwd, ".plan", fileName)
	content := body
	if overview != "" && !strings.Contains(body, overview) {
		title := strings.TrimSpace(name)
		if title == "" {
			title = "Plan"
		}
		content = "# " + title + "\n\n" + overview + "\n\n" + body
	}
	if p.writeFile == nil {
		return "", fmt.Errorf("cursor plan: workspace writer unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := p.writeFile(ctx, absPath, []byte(content)); err != nil {
		return "", err
	}
	return filepath.ToSlash(filepath.Join(".plan", fileName)), nil
}

// processWorkspaceDir Cursor 会话目录（工作空间内绝对路径）。
func processWorkspaceDir(p *Process) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(p.acpCwd)
}

func sanitizePlanSlug(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range name {
		if unicode.IsSpace(r) {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(r)
	}
	slug := planSlugUnsafe.ReplaceAllString(b.String(), "-")
	slug = strings.Trim(slug, "-._")
	if len(slug) > 64 {
		slug = slug[:64]
	}
	return slug
}
