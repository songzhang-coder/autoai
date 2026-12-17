package linuxhost

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const defaultChromeCDPPort = 17080

// resolveDeskRuntimeURL 云桌 runtime 回连网关的 WS URL。
// 优先 AUTOAI_DESK_RUNTIME_WS（完整 ws(s)://host[:port]/ws/device），其次 AUTOAI_HTTP_ORIGIN / AUTH_PUBLIC_URL 派生，最后回落 desk bridge + loopback。
func resolveDeskRuntimeURL(userID string, loopbackPort int, deskGateway string) string {
	userID = strings.TrimSpace(userID)
	q := url.Values{"userId": {userID}}.Encode()

	if raw := strings.TrimSpace(os.Getenv("AUTOAI_DESK_RUNTIME_WS")); raw != "" {
		return appendUserQuery(raw, q)
	}
	for _, key := range []string{"AUTOAI_HTTP_ORIGIN", "AUTH_PUBLIC_URL"} {
		origin := strings.TrimRight(strings.TrimSpace(os.Getenv(key)), "/")
		if origin == "" {
			continue
		}
		ws, err := httpOriginToDeviceWS(origin)
		if err != nil {
			continue
		}
		return ws + "?" + q
	}
	if loopbackPort <= 0 {
		loopbackPort = 8765
	}
	gw := strings.TrimSpace(deskGateway)
	if gw == "" {
		gw = "127.0.0.1"
	}
	return fmt.Sprintf("ws://%s/ws/device?%s", net.JoinHostPort(gw, strconv.Itoa(loopbackPort)), q)
}

func appendUserQuery(raw, q string) string {
	raw = strings.TrimSpace(raw)
	if strings.Contains(raw, "?") {
		return raw + "&" + q
	}
	return raw + "?" + q
}

func httpOriginToDeviceWS(origin string) (string, error) {
	if !strings.Contains(origin, "://") {
		origin = "http://" + origin
	}
	u, err := url.Parse(origin)
	if err != nil {
		return "", err
	}
	host := u.Host
	if host == "" {
		return "", fmt.Errorf("empty host")
	}
	scheme := "ws"
	switch strings.ToLower(u.Scheme) {
	case "https":
		scheme = "wss"
	case "http", "ws":
		scheme = "ws"
	case "wss":
		scheme = "wss"
	default:
		scheme = "ws"
	}
	return scheme + "://" + host + "/ws/device", nil
}
