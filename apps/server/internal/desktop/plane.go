package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// FileInfo 执行面返回的文件元数据。
type FileInfo struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Mode    uint32 `json:"mode"`
	ModTime int64  `json:"modTime"`
	IsDir   bool   `json:"isDir"`
}

// DirEnt 目录项。
type DirEnt struct {
	Name    string `json:"name"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime"`
}

// ExecReq 在用户桌面内起进程。
// Dir 必须是虚拟机路径（空则 /home/autoai）；argv 内路径也须为 guest。
type ExecReq struct {
	Argv      []string `json:"argv"`
	Dir       string   `json:"dir"`
	Env       []string `json:"env"`
	TimeoutMs int      `json:"timeoutMs"`
}

// ExecResult 进程输出。
type ExecResult struct {
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	ExitCode int    `json:"exitCode"`
	// TimedOut 执行目标按 TimeoutMs 结束了进程组；Stdout/Stderr 为已读到的部分输出。
	TimedOut bool `json:"timedOut"`
}

// Executor 用户工作区数据面：读写与 exec。
// 路径入参必须是虚拟机路径（/home/autoai/... 或商店路径）；包内再映射到 bind 做本机 IO。
type Executor interface {
	Read(ctx context.Context, path string) ([]byte, FileInfo, error)
	Write(ctx context.Context, path string, data []byte) error
	Stat(ctx context.Context, path string) (FileInfo, error)
	ReadDir(ctx context.Context, path string, recurse bool) ([]DirEnt, error)
	// Remove 删除文件或整个目录；路径不存在视为成功。
	Remove(ctx context.Context, path string) error
	// Mkdir 递归创建目录。
	Mkdir(ctx context.Context, path string) error
	Exec(ctx context.Context, req ExecReq) (ExecResult, error)
}

// ValidateUser 校验 userId，禁止路径穿越。
func ValidateUser(userID string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return fmt.Errorf("user id is required")
	}
	if strings.Contains(userID, "/") || strings.Contains(userID, `\`) || strings.Contains(userID, "..") {
		return fmt.Errorf("invalid user id")
	}
	return nil
}

// UserDir 用户数据根 {agentsRoot}/users/{userID}。
// 云桌面家目录只在其子目录 desk-{flavor}，容器挂载该目录 → /home/autoai。
func UserDir(agentsRoot, userID string) (string, error) {
	return agentsUserPath(agentsRoot, userID, "users")
}

// HostDir 网关状态目录 {agentsRoot}/host/{userID}，不进工作区挂载。
func HostDir(agentsRoot, userID string) (string, error) {
	return agentsUserPath(agentsRoot, userID, "host")
}

func agentsUserPath(agentsRoot, userID, kind string) (string, error) {
	if err := ValidateUser(userID); err != nil {
		return "", err
	}
	root := strings.TrimSpace(agentsRoot)
	if root == "" {
		return "", fmt.Errorf("agents root is required")
	}
	return filepath.Join(root, kind, strings.TrimSpace(userID)), nil
}
