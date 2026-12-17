package linuxhost

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// RemoteProvisioner 经 desk-worker HTTP 供给。
type RemoteProvisioner struct {
	node   NodeRecord
	client *http.Client
}

// NewRemoteProvisioner 构造远程供给器。
func NewRemoteProvisioner(n NodeRecord) *RemoteProvisioner {
	return &RemoteProvisioner{
		node:   n,
		client: &http.Client{Timeout: 120 * time.Second},
	}
}

func (p *RemoteProvisioner) NodeID() string      { return p.node.NodeID }
func (p *RemoteProvisioner) PublishHost() string { return p.node.PublishHost }

func (p *RemoteProvisioner) do(ctx context.Context, method, path string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(p.node.Addr, "/")+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+p.node.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("worker %s %s: %s: %s", p.node.NodeID, path, resp.Status, strings.TrimSpace(string(raw)))
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (p *RemoteProvisioner) StartOrReuse(ctx context.Context, spec DeskSpec) (*DeskHandle, error) {
	var h DeskHandle
	if err := p.do(ctx, http.MethodPost, "/v1/desks/start", spec, &h); err != nil {
		return nil, err
	}
	h.NodeID = p.NodeID()
	if h.PublishHost == "" {
		h.PublishHost = p.PublishHost()
	}
	return &h, nil
}

func (p *RemoteProvisioner) Stop(ctx context.Context, name string) error {
	return p.do(ctx, http.MethodPost, "/v1/desks/stop", map[string]string{"name": name}, nil)
}

func (p *RemoteProvisioner) Remove(ctx context.Context, name string) error {
	return p.do(ctx, http.MethodPost, "/v1/desks/remove", map[string]string{"name": name}, nil)
}

func (p *RemoteProvisioner) ListRunning(ctx context.Context) ([]DeskInfo, error) {
	var out struct {
		Desks []DeskInfo `json:"desks"`
	}
	if err := p.do(ctx, http.MethodGet, "/v1/desks", nil, &out); err != nil {
		return nil, err
	}
	return out.Desks, nil
}

func (p *RemoteProvisioner) PrepareHome(ctx context.Context, workDir string) error {
	return p.do(ctx, http.MethodPost, "/v1/home/prepare", map[string]string{"workDir": workDir}, nil)
}

func (p *RemoteProvisioner) PullImage(ctx context.Context, image string) error {
	return p.do(ctx, http.MethodPost, "/v1/images/pull", map[string]string{"image": image}, nil)
}

func (p *RemoteProvisioner) SyncHome(ctx context.Context, destDir string, files map[string][]byte) error {
	return p.do(ctx, http.MethodPost, "/v1/home/sync", map[string]any{
		"workDir": destDir,
		"files":   files,
	}, nil)
}
