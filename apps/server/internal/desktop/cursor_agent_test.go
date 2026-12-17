package desktop

import (
	"errors"
	"strings"
	"testing"
)

func TestMapCursorEnsureErrTimeout(t *testing.T) {
	err := mapCursorEnsureErr(errors.New("等待设备响应超时: abc"))
	if err == nil || !strings.Contains(err.Error(), "时限内") {
		t.Fatalf("timeout: %v", err)
	}
	err = mapCursorEnsureErr(errors.New("其他错误"))
	if err == nil || !strings.Contains(err.Error(), "准备 Cursor CLI 失败") {
		t.Fatalf("other: %v", err)
	}
}
