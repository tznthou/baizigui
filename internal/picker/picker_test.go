//go:build !windows

package picker

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func Test執行開視窗的程式(t *testing.T) {
	for out, want := range map[string]string{"/a/照片 \n": "/a/照片 ", "/a/b\n\n": "/a/b\n", "\n": "", "": ""} {
		if got, err := run(t.Context(), "/usr/bin/printf", "%s", out); err != nil || got != want {
			t.Errorf("%q：得到 %q %v", out, got, err)
		}
	}
	if _, err := run(t.Context(), "/bin/sh", "-c", "echo 壞了 >&2; exit 3"); err == nil || !strings.Contains(err.Error(), "壞了") {
		t.Error("失敗要帶原因", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	t0 := time.Now()
	if _, err := run(ctx, "/bin/sleep", "30"); !errors.Is(err, context.DeadlineExceeded) || time.Since(t0) > 5*time.Second {
		t.Error("取消時要馬上關掉", err, time.Since(t0))
	}
}
