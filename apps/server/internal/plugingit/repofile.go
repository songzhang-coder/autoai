package plugingit

import (
	"context"
	"fmt"
	"sync"

	"autoai/agent/internal/agentloop/plugins"
)

// 插件页面等静态文件按已装 commit 从商店仓库读取：内容不随提交变化，读过的留在内存里。
const (
	repoFileMaxBytes   = 16 << 20
	repoFileCacheBytes = 128 << 20
)

type repoFileCache struct {
	mu    sync.Mutex
	files map[string][]byte
	size  int
}

func (c *repoFileCache) get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.files[key]
	return b, ok
}

func (c *repoFileCache) put(key string, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.files == nil || c.size+len(b) > repoFileCacheBytes {
		c.files, c.size = map[string][]byte{}, 0
	}
	c.files[key] = b
	c.size += len(b)
}

// RepoFile 插件仓库在 commit 上的一个文件；rel 为包内相对路径。
func (s *Service) RepoFile(ctx context.Context, name, commit, rel string) ([]byte, error) {
	if !plugins.SafeName(name) || !gitSHA.MatchString(commit) {
		return nil, fmt.Errorf("插件 %s@%s 无效", name, commit)
	}
	key := name + "@" + commit + "/" + rel
	if b, ok := s.files.get(key); ok {
		return b, nil
	}
	b, err := s.admin.RawFile(ctx, s.group+"/"+RepoPath(name), commit, rel, repoFileMaxBytes)
	if err != nil {
		return nil, err
	}
	s.files.put(key, b)
	return b, nil
}
