package desktop

// PtyIO 一条交互进程的字节流与窗口尺寸（Docker / 桌面客户端共用）。
type PtyIO interface {
	Read(p []byte) (int, error)
	Write(p []byte) (int, error)
	Setsize(cols, rows int) error
	Close() error
	// Wait 阻塞至进程结束。
	Wait() error
}
