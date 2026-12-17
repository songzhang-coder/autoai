package sessionfs

// LiteSessionFile holds head/tail chunks and file metadata for list display.
type LiteSessionFile struct {
	MTime int64
	Size  int64
	Head  string
	Tail  string
}

// SessionInfo is compatible with the TS SessionInfo shape used by the frontend.
type SessionInfo struct {
	SessionID    string `json:"sessionId"`
	Summary      string `json:"summary"`
	LastModified int64  `json:"lastModified"`
	FileSize     int64  `json:"fileSize,omitempty"`
	CustomTitle  string `json:"customTitle,omitempty"`
	FirstPrompt  string `json:"firstPrompt,omitempty"`
	GitBranch    string `json:"gitBranch,omitempty"`
	CWD          string `json:"cwd,omitempty"`
	Tag          string `json:"tag,omitempty"`
	CreatedAt    *int64 `json:"createdAt,omitempty"`
	Running      bool   `json:"running,omitempty"`
}
