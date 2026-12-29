//go:build !windows

package fsx

import (
	"os"
	"path/filepath"
	"testing"
)

// 列出來之後被換成捷徑，也不能走到捷徑另一頭。
func Test列出時不跟著捷徑走(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "a"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "捷徑")
	if err := os.Symlink(d, link); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func(string, func(uint64) bool, func(*Entry) bool) error{"快": list, "慢": listAny} {
		n := 0
		count := func(*Entry) bool { n++; return true }
		all := func(uint64) bool { return true }
		if err := f(link, all, count); err == nil || n != 0 {
			t.Errorf("%s的讀法走進捷徑，看到 %d 個：%v", name, n, err)
		}
		if err := f(d, all, count); err != nil || n != 1 {
			t.Errorf("%s的讀法看到 %d 個：%v", name, n, err)
		}
	}
}
