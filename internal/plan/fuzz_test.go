package plan

import (
	"path/filepath"
	"strings"
	"testing"
)

// 不管輸入什麼，合格的抽屜名稱都只能是根目錄底下的一層。
func FuzzCleanDrawer(f *testing.F) {
	for _, s := range []string{"發票", "../x", ".", "a/b", "\x00", "e\u0301", "CON", "a\u202eb", " . ", "\u00a0.x", "．．/"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n, err := CleanDrawer(s)
		if err != nil {
			return
		}
		root := filepath.FromSlash("/r")
		if filepath.Dir(filepath.Join(root, n)) != root || filepath.Join(root, n) == root || strings.HasPrefix(n, ".") || len(n) > 120 {
			t.Fatalf("%q 變成 %q，跑出根目錄", s, n)
		}
		if again, err := CleanDrawer(n); err != nil || again != n {
			t.Fatalf("%q 整理兩次結果不同：%q %q %v", s, n, again, err)
		}
	})
}
