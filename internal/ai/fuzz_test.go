package ai

import (
	"context"
	"testing"

	"baizigui/internal/plan"
)

// AI 回什麼都不能讓程式當掉、弄丟檔案，或產生不合格的抽屜。
func FuzzRefine(f *testing.F) {
	for _, s := range []string{good, "", "{}", "null", `{"drawers":null}`, `{"drawers":[{"name":"a/b","ids":[1,-1]}]}`, `{"drawers":[{"ids":[1]}],"stay":[1,1]}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		p := items(3)
		_, _ = Refine(context.Background(), &fake{answers: []string{s}}, p, "", nil)
		if len(p.Items) != 3 {
			t.Fatal("檔案數變了")
		}
		for _, it := range p.Items {
			if it.Drawer == "" {
				continue
			}
			if _, err := plan.CleanDrawer(it.Drawer); err != nil {
				t.Fatalf("不合格的抽屜 %q", it.Drawer)
			}
		}
	})
}
