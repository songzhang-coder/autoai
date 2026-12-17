package sessionfs

const (
	// SessionDirName is the relative directory under users/<userId>/<agent>/ for transcripts.
	SessionDirName = "session"
	// LiteReadBufSize matches TS readSessionLite head/tail buffer size.
	LiteReadBufSize = 65536
	// DefaultSessionTitle is shown when a session has no custom title.
	DefaultSessionTitle = "新任务"
)
