package gateway

import (
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// 网关 WS 保活。/ws 与 /ws/device 此前只靠业务消息维持，对端异常掉线（半开连接、
// 静默丢包）时连接长期挂在设备表里，动作 RPC 写进死管道后只能等整体超时——
// 用户拉环境列表固定 25s 失败即此场景。这里周期性 ping：写失败立即 Close 连接，
// 读循环随之退出并触发设备下线，后续动作走「设备控制通道不可用」快速失败。
const (
	wsPingInterval  = 30 * time.Second
	wsPingWriteWait = 10 * time.Second
)

// wsKeepalive 启动 ping 循环；writeMu 与业务回包共用，保证同一连接上的写串行。
// 返回的 stop 必须在读循环退出时调用，避免 goroutine 泄漏。
func wsKeepalive(conn *websocket.Conn, writeMu *sync.Mutex) (stop func()) {
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(wsPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				writeMu.Lock()
				_ = conn.SetWriteDeadline(time.Now().Add(wsPingWriteWait))
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					writeMu.Unlock()
					_ = conn.Close()
					return
				}
				// deadline 只为发现死连接；写成功立即清掉，否则残留 deadline 过期后
				// 同一连接上的所有业务写（含设备 RPC 回包）都会立刻 i/o timeout。
				_ = conn.SetWriteDeadline(time.Time{})
				writeMu.Unlock()
			}
		}
	}()
	return func() { close(done) }
}
