package desktop

import (
	"errors"
	"strings"
	"testing"
)

func TestMapGitEnsureErrTimeout(t *testing.T) {
	err := mapGitEnsureErr(errors.New("等待设备响应超时: x"))
	if err == nil || !strings.Contains(err.Error(), "时限内") {
		t.Fatalf("timeout: %v", err)
	}
	err = mapGitEnsureErr(errors.New("其他"))
	if err == nil || !strings.Contains(err.Error(), "准备 Git 失败") {
		t.Fatalf("other: %v", err)
	}
}
