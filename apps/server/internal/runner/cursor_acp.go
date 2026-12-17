package runner

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"autoai/agent/internal/agentloop/mcp"

	"github.com/google/uuid"
)

const defaultCursorAPIEndpoint = "https://api2.cursor.sh"

// CursorACPOptions 启动 Cursor ACP 基座时的参数。
type CursorACPOptions struct {
	// Proc 已在会话工作空间内启动的 `cursor-agent acp` 进程；stdin/stdout 即 ACP 通道。
	Proc ACPProc
	// Cwd Cursor 会话目录：工作空间内的绝对路径（session/new 的 cwd）。
	Cwd string
	// MCP 会话的 MCP server（平台 autoai-host 与插件 MCP，${VAR} 已展开），经 session/new|load|resume 交给 Cursor。
	MCP   []mcp.ServerConfig
	Model string
	// Mode 产品层会话模式：agent / plan / ask；握手后经 session/set_mode 应用。
	Mode string
	// RulesFingerprint 常驻记忆规则指纹；与落盘不一致时跳过 resume，强制 session/new。
	RulesFingerprint string
	// WriteFile 向工作空间写文件（入参为工作空间内绝对路径），计划落盘等使用。
	WriteFile func(ctx context.Context, path string, data []byte) error
	// OnExit 进程退出后执行一次：释放工作空间引用。
	OnExit func()
}

type cursorAuthFile struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken,omitempty"`
}

// exchangeCursorUserAPIKey 用 User API Key 换取 access/refresh token（Cursor CLI 同款接口）。
func exchangeCursorUserAPIKey(ctx context.Context, endpoint, apiKey string) (accessToken, refreshToken string, err error) {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		endpoint = defaultCursorAPIEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/auth/exchange_user_api_key", strings.NewReader("{}"))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("cursor API key exchange request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(body))
		var parsed struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		}
		if json.Unmarshal(body, &parsed) == nil && strings.TrimSpace(parsed.Message) != "" {
			msg = strings.TrimSpace(parsed.Message)
		}
		if msg == "" {
			msg = resp.Status
		}
		hint := ""
		if resp.StatusCode == http.StatusUnauthorized || strings.Contains(strings.ToLower(msg), "invalid") {
			hint = "; create a User API Key at https://cursor.com/dashboard/api and paste the full secret from the create dialog (table masks are not valid)"
		}
		return "", "", fmt.Errorf("cursor API key exchange failed (%d): %s%s", resp.StatusCode, msg, hint)
	}
	var out cursorAuthFile
	if err := json.Unmarshal(body, &out); err != nil {
		return "", "", fmt.Errorf("cursor API key exchange decode: %w", err)
	}
	if strings.TrimSpace(out.AccessToken) == "" || strings.TrimSpace(out.RefreshToken) == "" {
		return "", "", fmt.Errorf("cursor API key exchange returned empty tokens")
	}
	return out.AccessToken, out.RefreshToken, nil
}

// CursorAuthJSON 用会话服务商的 User API Key 换取 token，返回 Cursor 配置目录下 cursor/auth.json 的内容。
// 只接受 User API Key（crsr_…）；Auth Token 为 crsr_ 开头时按 Key 兑换；endpoint 为空时用 Cursor 官方地址。
func CursorAuthJSON(ctx context.Context, endpoint, apiKey, authToken string) ([]byte, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" && strings.HasPrefix(strings.TrimSpace(authToken), "crsr_") {
		key = strings.TrimSpace(authToken)
	}
	if key == "" {
		return nil, fmt.Errorf("cursor ACP requires a User API Key (crsr_…) in the active provider")
	}
	access, refresh, err := exchangeCursorUserAPIKey(ctx, endpoint, key)
	if err != nil {
		return nil, err
	}
	return json.Marshal(cursorAuthFile{AccessToken: access, RefreshToken: refresh})
}

const (
	// CursorAuthRenewSkew 复用 ACP 进程前，accessToken 距 exp 少于此值则重新换票。
	CursorAuthRenewSkew = 5 * time.Minute
	// cursorAuthFallbackTTL 读不出 JWT exp 时，按换票时刻起算的有效期。
	cursorAuthFallbackTTL = 50 * time.Minute
)

// CursorAuthExpiry 从 auth.json 读 accessToken 的过期时刻；读不出 exp 时按 now+50m。
func CursorAuthExpiry(authJSON []byte, now time.Time) time.Time {
	if now.IsZero() {
		now = time.Now()
	}
	var file cursorAuthFile
	if json.Unmarshal(authJSON, &file) != nil {
		return now.Add(cursorAuthFallbackTTL)
	}
	if exp, ok := jwtExpUnix(file.AccessToken); ok {
		return exp
	}
	return now.Add(cursorAuthFallbackTTL)
}

// CursorAuthFresh 当前时刻是否还能复用这张 accessToken（预留 RenewSkew）。
func CursorAuthFresh(expiresAt, now time.Time) bool {
	if expiresAt.IsZero() {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}
	return now.Add(CursorAuthRenewSkew).Before(expiresAt)
}

func jwtExpUnix(token string) (time.Time, bool) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		payload, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return time.Time{}, false
		}
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(payload, &claims) != nil || claims.Exp <= 0 {
		return time.Time{}, false
	}
	return time.Unix(claims.Exp, 0), true
}

// StartCursorACP 接管工作空间内已启动的 `cursor-agent acp` 进程，作为标准 ACP Agent。
// 进程 stdin/stdout 即 ACP 通道；进程退出后执行 opts.OnExit。
func StartCursorACP(ctx context.Context, opts CursorACPOptions) (*Process, error) {
	if opts.Proc == nil {
		return nil, fmt.Errorf("cursor acp proc is required")
	}
	if strings.TrimSpace(opts.Cwd) == "" {
		return nil, fmt.Errorf("cursor acp cwd is required")
	}
	if ctx != nil {
		select {
		case <-ctx.Done():
			_ = opts.Proc.Kill()
			return nil, ctx.Err()
		default:
		}
	}
	proc := opts.Proc
	p := &Process{
		proc:               proc,
		stdin:              bufio.NewWriter(proc.Stdin()),
		out:                bufio.NewScanner(proc.Stdout()),
		done:               make(chan struct{}),
		pendingPermissions: map[string]any{},
		cursor:             newCursorDialect(opts.Model, opts.Mode),
		acpCwd:             strings.TrimSpace(opts.Cwd),
		writeFile:          opts.WriteFile,
		mcpServers:         acpMCPServers(opts.MCP),
		mcpFingerprint:     MCPServersFingerprint(opts.MCP),
		rulesFingerprint:   strings.TrimSpace(opts.RulesFingerprint),
	}
	p.out.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	go p.readStderr(proc.Stderr())
	go func() {
		err := proc.Wait()
		if opts.OnExit != nil {
			opts.OnExit()
		}
		p.exitMu.Lock()
		p.exited = true
		p.exitErr = err
		closing := p.closing
		promptCancel := p.promptCancel
		onExit := p.onExit
		p.exitMu.Unlock()
		if p.log != nil {
			p.log.write("exit", formatProcessExit(err))
		}
		close(p.done)
		if !closing && !promptCancel && onExit != nil {
			onExit(formatRunnerExitError(err))
		}
	}()
	return p, nil
}

func (p *Process) initializeCursorACP(ctx context.Context, req Request, model, mode string) error {
	if p.pendingPermissions == nil {
		p.pendingPermissions = map[string]any{}
	}
	if err := p.writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      0,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": 1,
			"clientCapabilities": map[string]any{
				"fs":       map[string]bool{"readTextFile": false, "writeTextFile": false},
				"terminal": false,
			},
			"clientInfo": map[string]string{
				"name":    "auto-ai",
				"title":   "autoai",
				"version": "1.0.0",
			},
		},
	}); err != nil {
		return err
	}
	initEvents, err := p.readUntilResponse(ctx, float64(0), nil)
	if err != nil {
		return err
	}
	// 启动前已用服务商 User API Key 写好隔离 auth.json，不调用 cursor_login。

	cwd := p.acpCwd
	caps := cursorCapsFromEvents(initEvents)
	if !caps.mcpHTTP {
		return fmt.Errorf("cursor-agent does not advertise mcpCapabilities.http; session MCP servers require it")
	}
	savedACP := LoadCursorACPSessionID(req.AgentsRoot, req.SessionID)
	savedCwd := LoadCursorACPSessionCwd(req.AgentsRoot, req.SessionID)
	savedMCP := LoadCursorACPMCPFingerprint(req.AgentsRoot, req.SessionID)
	savedRules := LoadCursorACPRulesFingerprint(req.AgentsRoot, req.SessionID)
	// cwd / MCP / 记忆规则变更时勿 resume：Cursor 会话快照不会重读 rules，工具表也不会换。
	if savedACP != "" {
		cwdChanged := savedCwd != "" && filepath.Clean(savedCwd) != filepath.Clean(cwd)
		mcpChanged := p.mcpFingerprint != "" && savedMCP != p.mcpFingerprint
		rulesChanged := savedRules != p.rulesFingerprint
		if cwdChanged || mcpChanged || rulesChanged {
			if p.log != nil {
				var parts []string
				if cwdChanged {
					parts = append(parts, "cwd")
				}
				if mcpChanged {
					parts = append(parts, "mcp")
				}
				if rulesChanged {
					parts = append(parts, "rules")
				}
				p.log.write("stderr", fmt.Sprintf(
					"cursor session %s changed; skip resume, session/new",
					strings.Join(parts, "+"),
				))
			}
			ClearCursorACPSessionID(req.AgentsRoot, req.SessionID)
			savedACP = ""
		}
	}
	opened := false
	if savedACP != "" {
		// 优先 resume（续同一 Cursor 会话）；失败再 load；再失败才 session/new。
		for _, method := range cursorSessionRestoreMethods(caps) {
			if err := p.openCursorACPSession(ctx, method, savedACP, cwd); err != nil {
				if p.log != nil {
					p.log.write("stderr", fmt.Sprintf("cursor %s failed: %v", method, err))
				}
				continue
			}
			opened = true
			break
		}
	}
	if !opened {
		if err := p.openCursorACPSession(ctx, "session/new", "", cwd); err != nil {
			return err
		}
	}
	if p.acpSessionID == "" {
		p.acpSessionID = req.SessionID
	}
	_ = SaveCursorACPSessionID(req.AgentsRoot, req.SessionID, p.acpSessionID, cwd, p.mcpFingerprint, p.rulesFingerprint)

	if model = strings.TrimSpace(model); model != "" {
		setID := uuid.NewString()
		if err := p.writeFrame(map[string]any{
			"jsonrpc": "2.0",
			"id":      setID,
			"method":  "session/set_config_option",
			"params": map[string]any{
				"sessionId": p.acpSessionID,
				"key":       "model",
				"value":     model,
			},
		}); err != nil {
			return err
		}
		// 部分 Cursor 版本可能不支持该 method；失败不阻断会话。
		_, _ = p.readUntilResponse(ctx, setID, nil)
	}

	if mode = strings.ToLower(strings.TrimSpace(mode)); mode != "" {
		// 握手后应用 agent/plan/ask；失败不阻断（旧 Cursor 可能仅支持 CLI --mode）。
		_ = p.setCursorSessionMode(ctx, mode)
	}

	p.initialized = true
	return nil
}

// setCursorSessionMode 经 ACP session/set_mode 切换 Cursor 会话模式。
func (p *Process) setCursorSessionMode(ctx context.Context, modeID string) error {
	modeID = normalizeCursorModeID(modeID)
	if modeID == "" {
		modeID = "agent"
	}
	if strings.TrimSpace(p.acpSessionID) == "" {
		return fmt.Errorf("cursor set_mode: empty sessionId")
	}
	setID := uuid.NewString()
	if err := p.writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      setID,
		"method":  "session/set_mode",
		"params": map[string]any{
			"sessionId": p.acpSessionID,
			"modeId":    modeID,
		},
	}); err != nil {
		return err
	}
	_, err := p.readUntilResponse(ctx, setID, nil)
	return err
}

type cursorAgentCaps struct {
	loadSession bool
	resume      bool
	mcpHTTP     bool
}

func cursorCapsFromEvents(events []Event) cursorAgentCaps {
	var caps cursorAgentCaps
	for _, event := range events {
		if event.Type != "acp.response" || event.Data == nil {
			continue
		}
		agentCaps, _ := event.Data["agentCapabilities"].(map[string]any)
		if agentCaps == nil {
			continue
		}
		if v, ok := agentCaps["loadSession"].(bool); ok {
			caps.loadSession = v
		}
		if sc, ok := agentCaps["sessionCapabilities"].(map[string]any); ok && sc != nil {
			if _, ok := sc["resume"]; ok {
				caps.resume = true
			}
		}
		if mcp, ok := agentCaps["mcpCapabilities"].(map[string]any); ok && mcp != nil {
			if v, ok := mcp["http"].(bool); ok {
				caps.mcpHTTP = v
			}
		}
	}
	return caps
}

func cursorSessionRestoreMethods(caps cursorAgentCaps) []string {
	// 能力位只影响尝试顺序；两种都试，兼容未正确声明 capability 的 Cursor 版本。
	if caps.loadSession && !caps.resume {
		return []string{"session/load", "session/resume"}
	}
	return []string{"session/resume", "session/load"}
}

// acpMCPServers 把已展开的 MCP 配置写成 ACP mcpServers 条目（headers 为 name/value 列表，按名排序）。
func acpMCPServers(servers []mcp.ServerConfig) []any {
	out := make([]any, 0, len(servers))
	for _, s := range servers {
		names := make([]string, 0, len(s.Headers))
		for name := range s.Headers {
			names = append(names, name)
		}
		sort.Strings(names)
		headers := make([]any, 0, len(names))
		for _, name := range names {
			headers = append(headers, map[string]any{"name": name, "value": s.Headers[name]})
		}
		out = append(out, map[string]any{
			"type":    s.Type,
			"name":    s.Name,
			"url":     s.URL,
			"headers": headers,
		})
	}
	return out
}

func (p *Process) openCursorACPSession(ctx context.Context, method, sessionID, cwd string) error {
	reqID := uuid.NewString()
	params := map[string]any{
		"cwd":        cwd,
		"mcpServers": p.mcpServers,
	}
	if sid := strings.TrimSpace(sessionID); sid != "" {
		params["sessionId"] = sid
	}
	if err := p.writeFrame(map[string]any{
		"jsonrpc": "2.0",
		"id":      reqID,
		"method":  method,
		"params":  params,
	}); err != nil {
		return err
	}
	events, err := p.readUntilResponse(ctx, reqID, nil)
	if err != nil {
		return fmt.Errorf("cursor %s: %w", method, err)
	}
	for _, event := range events {
		if event.Type == "acp.response" {
			if sid, ok := event.Data["sessionId"].(string); ok && strings.TrimSpace(sid) != "" {
				p.acpSessionID = strings.TrimSpace(sid)
			}
		}
	}
	if strings.TrimSpace(p.acpSessionID) == "" && strings.TrimSpace(sessionID) != "" {
		p.acpSessionID = strings.TrimSpace(sessionID)
	}
	if strings.TrimSpace(p.acpSessionID) == "" {
		return fmt.Errorf("cursor %s: empty sessionId", method)
	}
	return nil
}
