package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"strings"

	"autoai/agent/internal/desktop"
)

// 设备客户端种类：仅无头 autoai-runtime。
const deviceClientKindRuntime = "autoai-runtime"

// resolveDeviceKind 按连接身份（令牌类型）与登记报文校验设备种类。
// kindHint 来自 ResolveRuntimeBearer。报文 deviceId 须为 runtime 自算的 rt-*；
// 与令牌已绑 id 不一致时仍放行，由 ClaimUserDevice 改绑（machine-id 漂移）。
func resolveDeviceKind(kindHint, runtimeDevice, clientKind, deviceID string) (string, string) {
	if clientKind != deviceClientKindRuntime {
		return "", "runtime token only registers autoai-runtime"
	}
	_ = runtimeDevice
	deviceID = strings.TrimSpace(deviceID)
	kindHint = strings.TrimSpace(kindHint)
	if kindHint != desktop.DeviceKindClient {
		return "", "device register requires runtime token (autoai-runtime)"
	}
	if !desktop.IsRuntimeComputedID(deviceID) {
		return "", "client runtime deviceId must be rt- + 16 hex"
	}
	return desktop.DeviceKindClient, ""
}

// handleDeviceRuntimeWS 处理执行目标上线登记、心跳与 runtime.* 回传；
// 结果类消息（runtime.*.result）一律按 requestId 交回等待方。
func (s *Server) handleDeviceRuntimeWS(payload []byte, userID string, runtimeDevice *string, kindHint, token, connID string, writeJSON func(any) error, kick func()) bool {
	if runtimeDevice == nil {
		empty := ""
		runtimeDevice = &empty
	}
	var msg map[string]any
	if err := json.Unmarshal(payload, &msg); err != nil {
		return false
	}
	typ, _ := msg["type"].(string)
	typ = strings.TrimSpace(typ)
	if typ != "device.register" && typ != "device.heartbeat" && !strings.HasPrefix(typ, "runtime.") {
		return false
	}
	mgr := s.desktopManager()
	if mgr == nil || mgr.Devices() == nil {
		_ = writeJSON(map[string]any{"type": "device.error", "message": "device registry unavailable"})
		return true
	}
	reg := mgr.Devices()

	switch typ {
	case "device.register", "device.heartbeat":
		clientKind := strings.TrimSpace(asString(msg["clientKind"]))
		deviceID := strings.TrimSpace(asString(msg["deviceId"]))
		if deviceID == "" {
			_ = writeJSON(map[string]any{"type": "device.error", "message": "deviceId is required"})
			return true
		}
		kind, reason := resolveDeviceKind(kindHint, *runtimeDevice, clientKind, deviceID)
		if kind == "" {
			_ = writeJSON(map[string]any{"type": "device.error", "message": reason})
			return true
		}
		if typ == "device.register" {
			caps := asStringSlice(msg["capabilities"])
			if len(caps) == 0 {
				_ = writeJSON(map[string]any{"type": "device.error", "message": "capabilities is required"})
				return true
			}
			boundID := deviceID
			needClaim := strings.TrimSpace(*runtimeDevice) == "" ||
				desktop.IsEnrollDeviceID(*runtimeDevice) ||
				strings.TrimSpace(*runtimeDevice) != deviceID
			if needClaim {
				rec, err := mgr.ClaimUserDevice(userID, token, deviceID)
				if err != nil {
					_ = writeJSON(map[string]any{"type": "device.error", "message": err.Error()})
					return true
				}
				boundID = rec.DeviceID
				*runtimeDevice = boundID
			}
			osName := strings.TrimSpace(asString(msg["os"]))
			info := desktop.DeviceInfo{
				DeviceID:      boundID,
				UserID:        userID,
				Kind:          kind,
				OS:            osName,
				Arch:          desktop.NormalizeRuntimeArch(asString(msg["arch"])),
				Version:       strings.TrimSpace(asString(msg["version"])),
				Hostname:      strings.TrimSpace(asString(msg["hostname"])),
				Capabilities:  caps,
				WorkspaceRoot: strings.TrimSpace(asString(msg["workspaceRoot"])),
			}
			reg.Upsert(info, writeJSON)
			s.bindDeviceConn(connID, boundID)
			if kick != nil {
				reg.SetKick(boundID, kick)
			}
			if kind == desktop.DeviceKindClient {
				if rec, err := mgr.GetUserDevice(userID, boundID); err == nil && rec.PendingUninstall {
					// 离线解绑后再次上线：推卸载，不写回终端列表。
					go mgr.DeliverPendingUninstall(userID, boundID)
				} else {
					_ = mgr.RememberClientTerminal(info)
					// 终端上线：对齐插件克隆后在该终端投递 terminal.ready，不阻塞登记与心跳。
					s.notifyTerminalReady(userID, boundID)
					// 通用载荷同步：网关版本化文件落到设备（与业务无关；desktop-install 等）。
					s.notifyDevicePayloads(userID, boundID)
				}
			}
			_ = writeJSON(map[string]any{"type": "device.registered", "deviceId": boundID})
			return true
		}
		// 心跳：令牌已吊销则踢下线（不再要求本机因此去「认证清权限」）。
		if kind == desktop.DeviceKindClient && mgr != nil {
			if _, err := mgr.GetUserDevice(userID, deviceID); err != nil {
				_ = writeJSON(map[string]any{"type": "device.error", "message": "device token revoked"})
				if kick != nil {
					kick()
				}
				return true
			}
		}
		info, ok := reg.Get(deviceID)
		if !ok {
			info = desktop.DeviceInfo{DeviceID: deviceID, UserID: userID}
		}
		info.DeviceID = deviceID
		info.UserID = userID
		info.Kind = kind
		if root := strings.TrimSpace(asString(msg["workspaceRoot"])); root != "" {
			info.WorkspaceRoot = root
		}
		if caps := asStringSlice(msg["capabilities"]); len(caps) > 0 {
			info.Capabilities = caps
		}
		if host := strings.TrimSpace(asString(msg["hostname"])); host != "" {
			info.Hostname = host
		}
		if osName := strings.TrimSpace(asString(msg["os"])); osName != "" {
			info.OS = osName
		}
		if arch := desktop.NormalizeRuntimeArch(asString(msg["arch"])); arch != "" {
			info.Arch = arch
		}
		if ver := strings.TrimSpace(asString(msg["version"])); ver != "" {
			info.Version = ver
		}
		reg.Upsert(info, writeJSON)
		s.bindDeviceConn(connID, deviceID)
		if kick != nil {
			reg.SetKick(deviceID, kick)
		}
		if kind == desktop.DeviceKindClient {
			_ = mgr.RememberClientTerminal(info)
			// 网关换版后无需设备重连：心跳发现本进程尚未推过当前载荷目录即同步。
			s.notifyDevicePayloads(userID, deviceID)
		}
		_ = writeJSON(map[string]any{"type": "device.heartbeat.ack", "deviceId": deviceID})
		return true

	case "runtime.pty.opened":
		s.touchBoundFromConn(reg, connID)
		reg.HandlePtyOpened(asString(msg["ptyId"]))
		return true
	case "runtime.pty.error":
		s.touchBoundFromConn(reg, connID)
		reg.HandlePtyOpenError(asString(msg["ptyId"]), asString(msg["message"]))
		return true
	case "runtime.pty.output":
		s.touchBoundFromConn(reg, connID)
		reg.HandlePtyOutput(asString(msg["ptyId"]), asString(msg["data"]))
		return true
	case "runtime.pty.exit":
		s.touchBoundFromConn(reg, connID)
		reg.HandlePtyExit(asString(msg["ptyId"]))
		return true
	case "runtime.proc.started":
		s.touchBoundFromConn(reg, connID)
		pid := 0
		switch v := msg["pid"].(type) {
		case float64:
			pid = int(v)
		case int:
			pid = v
		}
		reg.HandleProcStarted(asString(msg["procId"]), pid)
		return true
	case "runtime.proc.error":
		s.touchBoundFromConn(reg, connID)
		reg.HandleProcError(asString(msg["procId"]), asString(msg["message"]))
		return true
	case "runtime.proc.stdout":
		reg.HandleProcOutput(asString(msg["procId"]), "stdout", asString(msg["data"]))
		return true
	case "runtime.proc.stderr":
		reg.HandleProcOutput(asString(msg["procId"]), "stderr", asString(msg["data"]))
		return true
	case "runtime.proc.exit":
		s.touchBoundFromConn(reg, connID)
		code, _ := msg["exitCode"].(float64)
		reg.HandleProcExit(asString(msg["procId"]), int(code))
		return true
	case "runtime.cdp.ws.message":
		s.touchBoundFromConn(reg, connID)
		raw, err := base64.StdEncoding.DecodeString(asString(msg["data"]))
		if err != nil {
			return true
		}
		reg.HandleCDPBridgeMessage(asString(msg["bridgeId"]), raw)
		return true
	case "runtime.cdp.ws.closed":
		s.touchBoundFromConn(reg, connID)
		reg.HandleCDPBridgeClosed(asString(msg["bridgeId"]))
		return true
	}
	if strings.HasSuffix(typ, ".result") {
		s.touchBoundFromConn(reg, connID)
		reg.HandleRPCResult(asString(msg["requestId"]), msg)
	}
	return true
}

// notifyTerminalReady 终端登记之后异步对齐插件克隆并投递 terminal.ready。
// 动作结果只记在插件调用记录里，不阻塞设备控制面。
func (s *Server) notifyTerminalReady(userID, deviceID string) {
	mod := s.runtimepkgModule()
	if mod == nil {
		return
	}
	go mod.TerminalReady(context.Background(), userID, deviceID)
}

// notifyDevicePayloads 异步同步版本化载荷到设备（成功才记指纹；singleflight 去重）。
func (s *Server) notifyDevicePayloads(userID, deviceID string) {
	mgr := s.desktopManager()
	if mgr == nil || !desktop.DeviceNeedsPayloadSync(deviceID) {
		return
	}
	go func() {
		if err := mgr.SyncPayloadsForDevice(context.Background(), userID, deviceID); err != nil {
			slog.Warn("device payload sync failed", "userId", userID, "deviceId", deviceID, "err", err)
		}
	}()
}

// touchBoundFromConn 用当前连接绑定的设备刷新心跳时间。
func (s *Server) touchBoundFromConn(reg *desktop.DeviceRegistry, connID string) {
	if reg == nil {
		return
	}
	if id := s.deviceIDForConn(connID); id != "" {
		reg.Touch(id)
	}
}

func (s *Server) deviceIDForConn(connID string) string {
	if s == nil {
		return ""
	}
	s.deviceMu.Lock()
	defer s.deviceMu.Unlock()
	return s.deviceByConn[connID]
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func asStringSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s := strings.TrimSpace(asString(item))
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// bindDeviceConn 记录连接对应的远控设备；同一 deviceId 被新连接接管时，旧连接映射作废。
func (s *Server) bindDeviceConn(connID, deviceID string) {
	if s == nil {
		return
	}
	connID = strings.TrimSpace(connID)
	deviceID = strings.TrimSpace(deviceID)
	if connID == "" || deviceID == "" {
		return
	}
	s.deviceMu.Lock()
	takeover := false
	if prev := s.connByDevice[deviceID]; prev != "" && prev != connID {
		delete(s.deviceByConn, prev)
		takeover = true
	}
	s.deviceByConn[connID] = deviceID
	s.connByDevice[deviceID] = connID
	s.deviceMu.Unlock()
	if takeover {
		if mgr := s.desktopManager(); mgr != nil && mgr.Devices() != nil {
			old := mgr.Devices().StealKick(deviceID)
			mgr.Devices().DropStreams(deviceID)
			if old != nil {
				old()
			}
		}
	}
}

// unbindDeviceConn 连接断开时下线设备；仅当本连接仍是该 deviceId 的持有者时才 Remove。
func (s *Server) unbindDeviceConn(connID string) {
	if s == nil {
		return
	}
	connID = strings.TrimSpace(connID)
	s.deviceMu.Lock()
	deviceID := s.deviceByConn[connID]
	delete(s.deviceByConn, connID)
	owner := false
	if deviceID != "" && s.connByDevice[deviceID] == connID {
		delete(s.connByDevice, deviceID)
		owner = true
	}
	s.deviceMu.Unlock()
	if !owner || deviceID == "" {
		return
	}
	if mgr := s.desktopManager(); mgr != nil && mgr.Devices() != nil {
		mgr.Devices().Remove(deviceID)
	}
}

// desktopManager 从运行时取出工作环境/设备管理器。
func (s *Server) desktopManager() *desktop.Manager {
	if s == nil || s.ctx == nil || s.ctx.Runtime == nil {
		return nil
	}
	type hasDesktop interface {
		DesktopManager() *desktop.Manager
	}
	if d, ok := s.ctx.Runtime.(hasDesktop); ok {
		return d.DesktopManager()
	}
	return nil
}
