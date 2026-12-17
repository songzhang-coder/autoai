package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func stateFileNameOK(name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && !strings.Contains(name, "/") && !strings.Contains(name, `\`) && !strings.Contains(name, "..")
}

// StateFile 网关状态文件 {agentsRoot}/host/{userID}/{name}。
func StateFile(agentsRoot, userID, name string) (string, error) {
	if !stateFileNameOK(name) {
		return "", fmt.Errorf("invalid state file name")
	}
	dir, err := HostDir(agentsRoot, userID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

func legacyStateFile(agentsRoot, userID, name string) (string, error) {
	if !stateFileNameOK(name) {
		return "", fmt.Errorf("invalid state file name")
	}
	dir, err := UserDir(agentsRoot, userID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// ReadStateFile 读网关状态；host 下没有时从旧的 users/{uid}/{name} 迁过来。
func ReadStateFile(agentsRoot, userID, name string) ([]byte, error) {
	path, err := StateFile(agentsRoot, userID, name)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err == nil {
		return raw, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	legacy, err := legacyStateFile(agentsRoot, userID, name)
	if err != nil {
		return nil, err
	}
	raw, err = os.ReadFile(legacy)
	if err != nil {
		return nil, err
	}
	if werr := WriteStateFile(agentsRoot, userID, name, raw, 0o600); werr != nil {
		return raw, nil
	}
	_ = os.Remove(legacy)
	return raw, nil
}

// WriteStateFile 只写 host/{userID}/{name}，并清掉挂载树里的旧副本。
func WriteStateFile(agentsRoot, userID, name string, raw []byte, mode os.FileMode) error {
	path, err := StateFile(agentsRoot, userID, name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if legacy, lerr := legacyStateFile(agentsRoot, userID, name); lerr == nil {
		_ = os.Remove(legacy)
	}
	return nil
}

// RemoveStateFile 删除 host 与挂载树里的旧副本。
func RemoveStateFile(agentsRoot, userID, name string) error {
	path, err := StateFile(agentsRoot, userID, name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	if legacy, lerr := legacyStateFile(agentsRoot, userID, name); lerr == nil {
		_ = os.Remove(legacy)
	}
	return nil
}
