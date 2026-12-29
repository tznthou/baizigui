package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func Test下載檔附的授權聲明齊全(t *testing.T) {
	t.Chdir("../..")
	found, err := collect()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "LICENSES.txt")
	if err := write(out, found); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{"Copyright (c) 2026 tznthou", "Go standard library and runtime", "Copyright 2009 The Go Authors"} {
		if !strings.Contains(text, want) {
			t.Errorf("少了 %q", want)
		}
	}
	// 執行檔直接用到的套件都要列出來，連同版本。
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	direct, _, _ := strings.Cut(string(mod), ")")
	for _, line := range strings.Split(direct, "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.Contains(f[0], ".") && len(found[f[0]+" "+f[1]]) == 0 {
			t.Errorf("少了 %s", line)
		}
	}
}
