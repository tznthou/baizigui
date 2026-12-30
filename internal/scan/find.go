package scan

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"baizigui/internal/fsx"
	"baizigui/internal/kind"

	"golang.org/x/text/unicode/norm"
)

// Hit 是一個名稱相符的檔案或資料夾。
type Hit struct {
	Rel  string // 相對於開始找的資料夾
	Dir  bool
	Size int64 // 資料夾不算大小
}

// Found 是找到的結果。
type Found struct {
	Hits   []Hit // 最多 findMax 個，離得近的排前面
	Total  int64
	Denied int64 // 沒有權限看的資料夾
}

const findMax = 200

// fold 讓大小寫、全形半形、台和臺都當成一樣。Mac 有時把一個字拆成兩段存，這裡也會合起來。
// app.js 的 same 用同一套規則標出相符的字，要改就一起改。
func fold(s string) string {
	return strings.ReplaceAll(strings.ToLower(norm.NFKC.String(s)), "臺", "台")
}

type finder struct {
	ctx   context.Context
	words []string
	dev   uint64
	run   chan struct{} // 同時讀幾個資料夾
	wg    sync.WaitGroup

	mu sync.Mutex
	Found
}

// Find 在 root 和底下找名稱含有每一個字的檔案和資料夾，字用空白隔開。
// 不建索引，每次都直接讀磁碟：不多占記憶體，也不必把檔名存下來。
// 隱藏的項目和套件裡面不找，別的磁碟也不去。
func Find(ctx context.Context, root, query string) (Found, error) {
	f := &finder{ctx: ctx, words: strings.Fields(fold(query)), run: make(chan struct{}, workers())}
	fi, err := os.Stat(root)
	if err != nil {
		return Found{}, err
	}
	if !fi.IsDir() {
		return Found{}, errors.New("這不是資料夾")
	}
	if len(f.words) == 0 {
		return Found{}, nil
	}
	f.dev = fsx.Usage(root, fi).Dev
	err = f.walk(root, "")
	f.wg.Wait()
	if e := ctx.Err(); e != nil {
		return Found{}, e
	}
	if err != nil {
		return Found{}, err
	}
	return f.Found, nil
}

func (f *finder) match(name string) bool {
	name = fold(name)
	for _, w := range f.words {
		if !strings.Contains(name, w) {
			return false
		}
	}
	return true
}

func (f *finder) walk(path, rel string) error {
	var subs []string
	var hits []Hit
	total := int64(0)
	err := fsx.List(path, func(dev uint64) bool { return dev == f.dev && f.ctx.Err() == nil }, func(e *fsx.Entry) bool {
		if strings.HasPrefix(e.Name, ".") || !utf8.ValidString(e.Name) { // 名稱不是 UTF-8 的，畫面上顯示不出來
			return true
		}
		if f.match(e.Name) {
			total++
			hits = append(hits, Hit{Rel: strings.Clone(e.Name), Dir: e.Dir, Size: e.Alloc})
			if len(hits) >= 4*findMax { // 同一層有幾萬個相符時，不必全部留著
				hits = nearest(hits)
			}
		}
		if e.Dir && !kind.IsPackage(e.Name) {
			subs = append(subs, strings.Clone(e.Name))
		}
		return f.ctx.Err() == nil
	})
	if err != nil || total > 0 {
		for i := range hits {
			hits[i].Rel = filepath.Join(rel, hits[i].Rel)
		}
		f.mu.Lock()
		if errors.Is(err, os.ErrPermission) {
			f.Denied++
		}
		f.Total += total
		f.Hits = nearest(append(f.Hits, hits...))
		f.mu.Unlock()
	}
	for _, s := range subs {
		if f.ctx.Err() != nil {
			break
		}
		p, r := filepath.Join(path, s), filepath.Join(rel, s)
		if away(p) {
			continue
		}
		select {
		case f.run <- struct{}{}:
			f.wg.Go(func() { _ = f.walk(p, r); <-f.run })
		default:
			_ = f.walk(p, r)
		}
	}
	return err
}

// nearest 只留最前面的幾個：離開始的地方近的優先，同一層照名稱排。
func nearest(h []Hit) []Hit {
	depth := func(x Hit) int { return strings.Count(x.Rel, string(filepath.Separator)) }
	slices.SortFunc(h, func(a, b Hit) int { return cmp.Or(cmp.Compare(depth(a), depth(b)), strings.Compare(a.Rel, b.Rel)) })
	return h[:min(len(h), findMax)]
}
