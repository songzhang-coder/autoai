package desktop

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// EnsureCDP 保证工作空间上的 Chromium debugging 口可用，返回端口。
// 经设备通道拉起专用 Chrome（含平台内置 Linux runtime）。
func (d *clientDesktop) EnsureCDP(ctx context.Context) (int, error) {
	if d == nil || d.reg == nil {
		return 0, fmt.Errorf("client desktop is required")
	}
	res, err := d.plane().rpc(ctx, map[string]any{
		"type": "runtime.chrome.ensure",
	}, 45*time.Second)
	if err != nil {
		return 0, err
	}
	if err := rpcErr(res); err != nil {
		return 0, err
	}
	port := asMapInt(res, "port")
	if port <= 0 {
		return 0, fmt.Errorf("client chrome CDP port missing")
	}
	d.device.CDPPort = port
	d.reg.SetCDPPort(d.device.DeviceID, port)
	return port, nil
}


// CDPHTTP 在客户端本机访问 CDP HTTP（path 如 /json/list）。
func (d *clientDesktop) CDPHTTP(ctx context.Context, method, path string) (status int, body []byte, err error) {
	port := d.ChromeCDPPort()
	if port <= 0 {
		port, err = d.EnsureCDP(ctx)
		if err != nil {
			return 0, nil, err
		}
	}
	res, err := d.plane().rpc(ctx, map[string]any{
		"type":   "runtime.cdp.http",
		"method": strings.ToUpper(strings.TrimSpace(method)),
		"path":   path,
		"port":   port,
	}, 30*time.Second)
	if err != nil {
		return 0, nil, err
	}
	if err := rpcErr(res); err != nil {
		return 0, nil, err
	}
	return asMapInt(res, "status"), []byte(asMapString(res, "body")), nil
}

// CDPWDDial 在客户端拨 CDP WebSocket，经控制面桥接读写。
func (d *clientDesktop) CDPWDDial(ctx context.Context, wsURL string) (*CDPBridgeConn, error) {
	if d == nil || d.reg == nil {
		return nil, fmt.Errorf("client desktop is required")
	}
	bridgeID := "b-" + uuid.NewString()
	conn := d.reg.BeginCDPBridge(d.device.DeviceID, bridgeID)
	res, err := d.plane().rpc(ctx, map[string]any{
		"type":     "runtime.cdp.ws.open",
		"bridgeId": bridgeID,
		"url":      wsURL,
	}, 30*time.Second)
	if err != nil {
		d.reg.CloseCDPBridge(bridgeID)
		return nil, err
	}
	if err := rpcErr(res); err != nil {
		d.reg.CloseCDPBridge(bridgeID)
		return nil, err
	}
	return conn, nil
}

// CDPBridgeConn 网关侧看到的 CDP WebSocket（字节经设备中继）。
type CDPBridgeConn struct {
	deviceID string
	bridge   string
	reg      *DeviceRegistry
	readCh   chan []byte
	closed   chan struct{}
	once     sync.Once
}

func (c *CDPBridgeConn) WriteMessage(_ int, data []byte) error {
	if c == nil || c.reg == nil {
		return fmt.Errorf("cdp bridge closed")
	}
	select {
	case <-c.closed:
		return fmt.Errorf("cdp bridge closed")
	default:
	}
	push := c.reg.Push(c.deviceID)
	if push == nil {
		return fmt.Errorf("设备控制通道不可用")
	}
	return push(map[string]any{
		"type":     "runtime.cdp.ws.send",
		"bridgeId": c.bridge,
		"data":     base64.StdEncoding.EncodeToString(data),
	})
}

func (c *CDPBridgeConn) ReadMessage() (int, []byte, error) {
	if c == nil {
		return 0, nil, fmt.Errorf("cdp bridge closed")
	}
	select {
	case <-c.closed:
		return 0, nil, fmt.Errorf("cdp bridge closed")
	case data, ok := <-c.readCh:
		if !ok {
			return 0, nil, fmt.Errorf("cdp bridge closed")
		}
		return websocket.TextMessage, data, nil
	}
}

func (c *CDPBridgeConn) Close() error {
	if c == nil {
		return nil
	}
	c.once.Do(func() {
		close(c.closed)
		close(c.readCh)
		reg, deviceID, bridge := c.reg, c.deviceID, c.bridge
		if reg == nil {
			return
		}
		reg.forgetCDPBridge(bridge)
		go func() {
			if push := reg.Push(deviceID); push != nil {
				_ = push(map[string]any{
					"type":     "runtime.cdp.ws.close",
					"bridgeId": bridge,
				})
			}
		}()
	})
	return nil
}

// BeginCDPBridge 登记一座 CDP WS 桥。
func (r *DeviceRegistry) BeginCDPBridge(deviceID, bridgeID string) *CDPBridgeConn {
	if r == nil {
		return nil
	}
	conn := &CDPBridgeConn{
		deviceID: strings.TrimSpace(deviceID),
		bridge:   strings.TrimSpace(bridgeID),
		reg:      r,
		readCh:   make(chan []byte, 64),
		closed:   make(chan struct{}),
	}
	r.mu.Lock()
	if r.cdpBridges == nil {
		r.cdpBridges = map[string]*CDPBridgeConn{}
	}
	r.cdpBridges[conn.bridge] = conn
	r.mu.Unlock()
	return conn
}

// HandleCDPBridgeMessage 客户端上送的 CDP WS 帧。
func (r *DeviceRegistry) HandleCDPBridgeMessage(bridgeID string, data []byte) {
	if r == nil {
		return
	}
	r.mu.Lock()
	conn := r.cdpBridges[strings.TrimSpace(bridgeID)]
	r.mu.Unlock()
	if conn == nil {
		return
	}
	select {
	case conn.readCh <- data:
	case <-conn.closed:
	}
}

// HandleCDPBridgeClosed 客户端关闭桥。
func (r *DeviceRegistry) HandleCDPBridgeClosed(bridgeID string) {
	r.CloseCDPBridge(bridgeID)
}

func (r *DeviceRegistry) forgetCDPBridge(bridgeID string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	delete(r.cdpBridges, strings.TrimSpace(bridgeID))
	r.mu.Unlock()
}

// CloseCDPBridge 拆除桥登记。
func (r *DeviceRegistry) CloseCDPBridge(bridgeID string) {
	if r == nil {
		return
	}
	bridgeID = strings.TrimSpace(bridgeID)
	r.mu.Lock()
	conn := r.cdpBridges[bridgeID]
	delete(r.cdpBridges, bridgeID)
	r.mu.Unlock()
	if conn == nil {
		return
	}
	conn.once.Do(func() {
		close(conn.closed)
		close(conn.readCh)
	})
}

// SetCDPPort 刷新设备 CDP 端口缓存。
func (r *DeviceRegistry) SetCDPPort(deviceID string, port int) {
	if r == nil || port <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.byID[strings.TrimSpace(deviceID)]; e != nil {
		e.info.CDPPort = port
	}
}
