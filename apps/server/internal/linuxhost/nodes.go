package linuxhost

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	NodeReady    = "ready"
	NodeDraining = "draining"
	NodeOffline  = "offline"
	NodeRetired  = "retired"

	nodeHeartbeatStale = 45 * time.Second
	joinTokenTTL       = 2 * time.Hour
)

// NodeRecord 机群中一台物理机 Worker。
type NodeRecord struct {
	NodeID           string    `json:"nodeId"`
	Site             string    `json:"site"`
	PublishHost      string    `json:"publishHost"`
	Addr             string    `json:"addr"` // Worker HTTP 基址，如 http://10.0.0.2:9876
	Token            string    `json:"token"`
	MaxDesks         int       `json:"maxDesks"`
	RunningDesks     int       `json:"runningDesks"`
	Status           string    `json:"status"`
	DesktopImage     string    `json:"desktopImage,omitempty"`
	WorkerVersion    string    `json:"workerVersion,omitempty"`
	LastHeartbeat    time.Time `json:"lastHeartbeat"`
	CreatedAt        time.Time `json:"createdAt"`
}

// JoinToken 一次性加入令牌。
type JoinToken struct {
	Token     string    `json:"token"`
	Site      string    `json:"site"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// NodeStore 节点表（文件持久化 + 内存索引）。
type NodeStore struct {
	mu     sync.Mutex
	dir    string
	nodes  map[string]*NodeRecord
	joins  map[string]*JoinToken
}

// NewNodeStore 打开 agentsRoot/desk-nodes。
func NewNodeStore(agentsRoot string) (*NodeStore, error) {
	dir := filepath.Join(filepath.Clean(agentsRoot), "desk-nodes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &NodeStore{dir: dir, nodes: map[string]*NodeRecord{}, joins: map[string]*JoinToken{}}
	_ = s.loadAll()
	return s, nil
}

func (s *NodeStore) path(id string) string {
	return filepath.Join(s.dir, id+".json")
}

func (s *NodeStore) loadAll() error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if strings.HasPrefix(e.Name(), "join-") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			continue
		}
		var n NodeRecord
		if json.Unmarshal(raw, &n) != nil || n.NodeID == "" {
			continue
		}
		s.nodes[n.NodeID] = &n
	}
	return nil
}

func (s *NodeStore) save(n *NodeRecord) error {
	raw, err := json.MarshalIndent(n, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path(n.NodeID), raw, 0o600)
}

// IssueJoinToken 签发加入令牌。
func (s *NodeStore) IssueJoinToken(site string) (*JoinToken, error) {
	if s == nil {
		return nil, fmt.Errorf("node store unavailable")
	}
	site = strings.TrimSpace(site)
	if site == "" {
		site = defaultSite()
	}
	tok, err := randomToken(24)
	if err != nil {
		return nil, err
	}
	jt := &JoinToken{Token: tok, Site: site, ExpiresAt: time.Now().Add(joinTokenTTL)}
	s.mu.Lock()
	s.joins[tok] = jt
	s.mu.Unlock()
	return jt, nil
}

// ConsumeJoinToken 校验并消费加入令牌，返回 site。
func (s *NodeStore) ConsumeJoinToken(token string) (site string, err error) {
	token = strings.TrimSpace(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	jt := s.joins[token]
	if jt == nil {
		return "", fmt.Errorf("invalid join token")
	}
	if time.Now().After(jt.ExpiresAt) {
		delete(s.joins, token)
		return "", fmt.Errorf("join token expired")
	}
	delete(s.joins, token)
	return jt.Site, nil
}

// PeekJoinToken 安装脚本用：校验令牌不消费（register 时再消费）。
func (s *NodeStore) PeekJoinToken(token string) (*JoinToken, error) {
	token = strings.TrimSpace(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	jt := s.joins[token]
	if jt == nil {
		return nil, fmt.Errorf("invalid join token")
	}
	if time.Now().After(jt.ExpiresAt) {
		delete(s.joins, token)
		return nil, fmt.Errorf("join token expired")
	}
	cp := *jt
	return &cp, nil
}

// Register 注册或更新 Worker。
func (s *NodeStore) Register(n NodeRecord) (*NodeRecord, error) {
	if s == nil {
		return nil, fmt.Errorf("node store unavailable")
	}
	n.NodeID = strings.TrimSpace(n.NodeID)
	if n.NodeID == "" || n.NodeID == LocalNodeID {
		return nil, fmt.Errorf("invalid nodeId")
	}
	n.Site = strings.TrimSpace(n.Site)
	if n.Site == "" {
		n.Site = defaultSite()
	}
	n.Addr = strings.TrimRight(strings.TrimSpace(n.Addr), "/")
	n.PublishHost = strings.TrimSpace(n.PublishHost)
	n.Token = strings.TrimSpace(n.Token)
	if n.Token == "" {
		tok, err := randomToken(24)
		if err != nil {
			return nil, err
		}
		n.Token = tok
	}
	if n.MaxDesks <= 0 {
		n.MaxDesks = 4
	}
	n.Status = NodeReady
	n.LastHeartbeat = time.Now()
	if n.CreatedAt.IsZero() {
		n.CreatedAt = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.nodes[n.NodeID]; old != nil && old.Status == NodeRetired {
		return nil, fmt.Errorf("node retired")
	}
	if old := s.nodes[n.NodeID]; old != nil && old.CreatedAt.Before(n.CreatedAt) {
		n.CreatedAt = old.CreatedAt
	}
	cp := n
	s.nodes[n.NodeID] = &cp
	if err := s.save(&cp); err != nil {
		return nil, err
	}
	out := cp
	return &out, nil
}

// Heartbeat 更新心跳与负载。
func (s *NodeStore) Heartbeat(nodeID, token string, running int, desktopImage, workerVersion string) (*NodeRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.nodes[strings.TrimSpace(nodeID)]
	if n == nil {
		return nil, fmt.Errorf("unknown node")
	}
	if token != "" && n.Token != token {
		return nil, fmt.Errorf("unauthorized")
	}
	if n.Status == NodeRetired {
		return nil, fmt.Errorf("node retired")
	}
	n.RunningDesks = running
	n.LastHeartbeat = time.Now()
	if desktopImage != "" {
		n.DesktopImage = desktopImage
	}
	if workerVersion != "" {
		n.WorkerVersion = workerVersion
	}
	if n.Status == NodeOffline {
		n.Status = NodeReady
	}
	_ = s.save(n)
	out := *n
	return &out, nil
}

// Get 按 id 取节点（含 offline 推断）。
func (s *NodeStore) Get(nodeID string) (*NodeRecord, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.nodes[strings.TrimSpace(nodeID)]
	if n == nil {
		return nil, false
	}
	out := *n
	if out.Status != NodeRetired && out.Status != NodeDraining && time.Since(out.LastHeartbeat) > nodeHeartbeatStale {
		out.Status = NodeOffline
	}
	return &out, true
}

// List 全部节点。
func (s *NodeStore) List() []NodeRecord {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]NodeRecord, 0, len(s.nodes))
	now := time.Now()
	for _, n := range s.nodes {
		cp := *n
		if cp.Status != NodeRetired && cp.Status != NodeDraining && now.Sub(cp.LastHeartbeat) > nodeHeartbeatStale {
			cp.Status = NodeOffline
		}
		out = append(out, cp)
	}
	return out
}

// SetStatus 排水/退役等。
func (s *NodeStore) SetStatus(nodeID, status string) (*NodeRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.nodes[strings.TrimSpace(nodeID)]
	if n == nil {
		return nil, fmt.Errorf("unknown node")
	}
	n.Status = status
	if status == NodeRetired {
		n.Token = ""
	}
	_ = s.save(n)
	out := *n
	return &out, nil
}

// AuthNode 校验 Worker 调用 token。
func (s *NodeStore) AuthNode(nodeID, token string) (*NodeRecord, error) {
	n, ok := s.Get(nodeID)
	if !ok {
		return nil, fmt.Errorf("unknown node")
	}
	s.mu.Lock()
	real := s.nodes[nodeID]
	tok := ""
	if real != nil {
		tok = real.Token
	}
	s.mu.Unlock()
	if tok == "" || tok != strings.TrimSpace(token) {
		return nil, fmt.Errorf("unauthorized")
	}
	if n.Status == NodeRetired {
		return nil, fmt.Errorf("node retired")
	}
	return n, nil
}

// PickReady 同 site 内选在跑桌最少的 ready 节点。
func (s *NodeStore) PickReady(site string) (*NodeRecord, bool) {
	site = strings.TrimSpace(site)
	if site == "" {
		site = defaultSite()
	}
	var best *NodeRecord
	for _, n := range s.List() {
		if n.Status != NodeReady {
			continue
		}
		if n.Site != site {
			continue
		}
		if n.MaxDesks > 0 && n.RunningDesks >= n.MaxDesks {
			continue
		}
		cp := n
		if best == nil || cp.RunningDesks < best.RunningDesks {
			best = &cp
		}
	}
	if best == nil {
		return nil, false
	}
	return best, true
}

// HasRemoteNodes 是否有未退役的远程节点。
func (s *NodeStore) HasRemoteNodes() bool {
	for _, n := range s.List() {
		if n.Status != NodeRetired {
			return true
		}
	}
	return false
}

func defaultSite() string {
	if s := strings.TrimSpace(os.Getenv("AUTOAI_DESK_DEFAULT_SITE")); s != "" {
		return s
	}
	return "default"
}

func randomToken(nbytes int) (string, error) {
	b := make([]byte, nbytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
