package fsx

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRenameNoReplace(t *testing.T) {
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	for p, s := range map[string]string{a: "A", b: "B"} {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := RenameNoReplace(a, b); !errors.Is(err, ErrExists) {
		t.Fatalf("得到 %v", err)
	}
	if s, _ := os.ReadFile(b); string(s) != "B" {
		t.Fatal("被覆蓋了")
	}
	if err := RenameNoReplace(a, filepath.Join(d, "c")); err != nil {
		t.Fatal(err)
	}
	if err := RenameNoReplace(a, filepath.Join(d, "e")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("得到 %v", err)
	}
}

func TestStat(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sparse")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(1 << 20); err != nil {
		t.Fatal(err)
	}
	f.Close()
	fi, _ := os.Stat(p)
	if !Dataless(fi) {
		t.Skip("這個檔案系統不支援稀疏檔")
	}
	if StatOf(fi).Alloc != 0 || StatOf(fi).Ino == 0 {
		t.Errorf("%+v", StatOf(fi))
	}
}
