package mover

import (
	"os"
	"path/filepath"
	"testing"
)

// 紀錄檔壞掉時，復原不能當掉，也不能動到紀錄以外的檔案。
func FuzzLoad(f *testing.F) {
	f.Add([]byte(`{"op":"head","root":"/x"}` + "\n" + `{"op":"try","to":"/a","from":"/b"}` + "\n" + `{"op":"do`))
	f.Add([]byte("null\n[]\n{}\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		m, err := New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		const id = "20260101-000000-000"
		if err := os.WriteFile(filepath.Join(m.dir, id+".jsonl"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		_, _ = m.load(id)
		_, _, _ = m.History(5, "")
	})
}
