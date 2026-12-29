//go:build !windows

package mover

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// 紀錄沒有確定寫進磁碟就不能搬。管線寫得進去，但沒辦法要求落地，剛好用來模擬。
func Test紀錄沒落地就停下來(t *testing.T) {
	d := t.TempDir()
	put(t, filepath.Join(d, "a"), "A")
	fi, err := os.Lstat(filepath.Join(d, "a"))
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if err := (&journal{f: w}).intend(&step{n: 1, src: filepath.Join(d, "a"), dst: filepath.Join(d, "b"), fi: fi}); !errors.Is(err, errJournal) {
		t.Errorf("%v", err)
	}
}
