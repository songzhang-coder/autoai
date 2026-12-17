package plugingit

import (
	"fmt"
	"regexp"
	"strings"
)

var gitSHA = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// readGitHead 解析克隆当前 commit；read 按 .git/ 内的相对路径读文件（HEAD、refs/…、packed-refs）。
func readGitHead(read func(rel string) ([]byte, error)) (string, error) {
	raw, err := read("HEAD")
	if err != nil {
		return "", fmt.Errorf("读取 .git/HEAD: %w", err)
	}
	head := strings.TrimSpace(string(raw))
	if gitSHA.MatchString(head) {
		return head, nil
	}
	ref, ok := strings.CutPrefix(head, "ref: ")
	if !ok {
		return "", fmt.Errorf(".git/HEAD 内容无法识别: %q", head)
	}
	ref = strings.TrimSpace(ref)
	if !strings.HasPrefix(ref, "refs/") || strings.Contains(ref, "..") {
		return "", fmt.Errorf(".git/HEAD 引用非法: %q", ref)
	}
	if raw, err := read(ref); err == nil {
		if sha := strings.TrimSpace(string(raw)); gitSHA.MatchString(sha) {
			return sha, nil
		}
	}
	packed, err := read("packed-refs")
	if err != nil {
		return "", fmt.Errorf("找不到 %s 的 commit", ref)
	}
	for _, line := range strings.Split(string(packed), "\n") {
		sha, name, ok := strings.Cut(strings.TrimSpace(line), " ")
		if ok && name == ref && gitSHA.MatchString(sha) {
			return sha, nil
		}
	}
	return "", fmt.Errorf("找不到 %s 的 commit", ref)
}
