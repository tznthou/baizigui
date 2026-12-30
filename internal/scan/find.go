package scan

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"baizigui/internal/fsx"
	"baizigui/internal/kind"

	"golang.org/x/text/unicode/norm"
)

// Hit 是一個檔名相符的項目。
type Hit struct {
	Rel  string
	Dir  bool
	Size int64
}

const findMax = 200

func fold(s string) string { return strings.ToLower(norm.NFKC.String(s)) }

// Find 直接讀磁碟找檔名，不建索引：不多占記憶體，結果也一定是現在的樣子。
func Find(ctx context.Context, root, query string) (hits []Hit, total, seen int64) {
	words := strings.Fields(fold(query))
	if len(words) == 0 {
		return
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var n, all atomic.Int64
	run := make(chan struct{}, workers())
	better := func(a, b Hit) int {
		return cmp.Or(cmp.Compare(strings.Count(a.Rel, string(filepath.Separator)), strings.Count(b.Rel, string(filepath.Separator))), strings.Compare(a.Rel, b.Rel))
	}
	var walk func(path, rel string)
	walk = func(path, rel string) {
		var subs []string
		fsx.List(path, func(uint64) bool { return ctx.Err() == nil }, func(e *fsx.Entry) bool {
			all.Add(1)
			if strings.HasPrefix(e.Name, ".") {
				return true
			}
			name := fold(e.Name)
			if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, w) }) {
				n.Add(1)
				h := Hit{filepath.Join(rel, e.Name), e.Dir, e.Alloc}
				mu.Lock()
				if i, _ := slices.BinarySearchFunc(hits, h, better); i < findMax {
					hits = slices.Insert(hits, i, h)
					hits = hits[:min(len(hits), findMax)]
				}
				mu.Unlock()
			}
			if e.Dir && !kind.IsPackage(e.Name) {
				subs = append(subs, strings.Clone(e.Name))
			}
			return ctx.Err() == nil
		})
		for _, s := range subs {
			p, r := filepath.Join(path, s), filepath.Join(rel, s)
			select {
			case run <- struct{}{}:
				wg.Go(func() { walk(p, r); <-run })
			default:
				walk(p, r)
			}
		}
	}
	walk(root, "")
	wg.Wait()
	return hits, n.Load(), all.Load()
}
