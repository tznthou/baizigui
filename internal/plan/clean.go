package plan

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"baizigui/internal/fsx"
	"baizigui/internal/guard"
	"baizigui/internal/kind"
)

const (
	minDup       = 16 << 10
	headSize     = 64 << 10
	oldInstaller = 30 * 24 * time.Hour
)

// Progress 給畫面看目前比對到哪。
type Progress struct{ Files, Bytes atomic.Int64 }

type found struct {
	rel string
	fi  os.FileInfo
}

// Clean 找出內容完全相同的檔案和放很久的安裝檔，提議移到「待清理」。
func Clean(ctx context.Context, root, home string, now time.Time, prog *Progress) (*Plan, error) {
	if prog == nil {
		prog = &Progress{}
	}
	if _, err := os.ReadDir(root); err != nil {
		return nil, err
	}
	p := &Plan{Kind: "clean", Root: root, Items: []*Item{}, Folders: []string{}, Notes: []string{}}

	// 第一輪只記「多大的檔案有幾個」，第二輪才記路徑，檔案再多也不會把清單全放進記憶體。
	sizes := map[int64]uint8{}
	var installers []found
	err := walkFiles(ctx, root, home, func(rel string, fi os.FileInfo) {
		prog.Files.Add(1)
		if fi.Size() >= minDup && sizes[fi.Size()] < 2 {
			sizes[fi.Size()]++
		}
		if kind.Installer(fi.Name()) && now.Sub(fi.ModTime()) > oldInstaller {
			installers = append(installers, found{rel, fi})
		}
	})
	if err != nil {
		return nil, err
	}
	bySize := map[int64][]found{}
	skippedCloud := 0
	err = walkFiles(ctx, root, home, func(rel string, fi os.FileInfo) {
		if sizes[fi.Size()] < 2 {
			return
		}
		if fsx.Dataless(fi) {
			skippedCloud++
			return
		}
		bySize[fi.Size()] = append(bySize[fi.Size()], found{rel, fi})
	})
	if err != nil {
		return nil, err
	}

	used := map[string]bool{}
	group := 0
	order := make([]int64, 0, len(bySize))
	for s := range bySize {
		order = append(order, s)
	}
	sort.Slice(order, func(i, j int) bool { return order[i] > order[j] })
	for _, s := range order {
		for _, g := range sameContent(ctx, root, uniqueInodes(root, bySize[s]), prog) {
			sortKeepFirst(g)
			group++
			for _, x := range g[1:] {
				if len(p.Items) >= MaxItems {
					p.Truncated++
					continue
				}
				it := newItem(len(p.Items)+1, root, x.rel, x.fi)
				it.Drawer, it.Group, it.KeepRel = Hold, group, g[0].rel
				it.KeepSize, it.KeepMod = g[0].fi.Size(), g[0].fi.ModTime()
				it.Reason = "內容和「" + g[0].rel + "」完全相同"
				p.Items = append(p.Items, it)
				used[x.rel] = true
			}
			used[g[0].rel] = true
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	for _, x := range installers {
		if used[x.rel] || len(p.Items) >= MaxItems {
			continue
		}
		it := newItem(len(p.Items)+1, root, x.rel, x.fi)
		it.Drawer = Hold
		what := "安裝檔"
		if strings.EqualFold(filepath.Ext(x.rel), ".exe") {
			what = "可能是安裝檔" // exe 也可能是免安裝的小工具，不說死
		}
		it.Reason = fmt.Sprintf("%s，已經放了 %d 天", what, int(now.Sub(x.fi.ModTime()).Hours()/24))
		p.Items = append(p.Items, it)
	}
	if skippedCloud > 0 {
		p.Notes = append(p.Notes, fmt.Sprintf("有 %d 個檔案的內容只在雲端，沒有比對，以免觸發下載。", skippedCloud))
	}
	return p, nil
}

func walkFiles(ctx context.Context, root, home string, fn func(rel string, fi os.FileInfo)) error {
	return walk(ctx, root, home, nil, fn)
}

// walk 走訪 root 底下可以搬的檔案。拆開會壞的、看不到的資料夾不進去。
// dir 不是 nil 時，每個子資料夾都會先問它：why 是不能進去的原因，空字串表示可以進去；回傳 fs.SkipDir 就不進去。
func walk(ctx context.Context, root, home string, dir func(rel, why string) error, fn func(rel string, fi os.FileInfo)) error {
	rfi, err := os.Stat(root)
	if err != nil {
		return err
	}
	if dir == nil {
		dir = func(string, string) error { return nil }
	}
	dev := fsx.Usage(root, rfi).Dev
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if err != nil {
			if d != nil && d.IsDir() {
				if path != root {
					_ = dir(relTo(root, path), "讀不到這個資料夾")
				}
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path == root {
				return nil
			}
			why, skip := closed(root, path, home, d, dev)
			if !skip {
				return dir(relTo(root, path), "")
			}
			if why != "" {
				_ = dir(relTo(root, path), why)
			}
			return fs.SkipDir
		}
		// 名稱不是 UTF-8 的檔案寫不進復原紀錄，搬了就回不來，所以不列入。
		if !utf8.ValidString(d.Name()) || hidden(d.Name()) || kind.Partial(d.Name()) || kind.Shortcut(d.Name()) {
			return nil
		}
		fi, err := d.Info()
		if err != nil || fsx.Hidden(fi) || !fsx.Regular(path, fi) {
			return nil
		}
		fn(relTo(root, path), fi)
		return nil
	})
}

// closed 判斷資料夾能不能進去拿檔案。why 是空字串時，表示本來就不必跟使用者提。
func closed(root, path, home string, d fs.DirEntry, dev uint64) (why string, skip bool) {
	name := d.Name()
	if hidden(name) || !utf8.ValidString(name) || kind.IsPackage(name) || name == "node_modules" ||
		(name == Hold && filepath.Dir(path) == root) {
		return "", true
	}
	if guard.IsAppData(path, home) {
		return "App 存放資料的地方，拆開會壞", true
	}
	fi, err := d.Info()
	if err != nil || fsx.Hidden(fi) {
		return "", true
	}
	if fsx.Usage(path, fi).Dev != dev {
		return "在另一顆磁碟上", true
	}
	if guard.IsProject(path) {
		return "程式專案，拆開會壞", true
	}
	if guard.IsProgram(path) {
		return "程式的檔案，拆開會壞", true
	}
	return "", false
}

var statOf = fsx.StatOf // 測試用來模擬問不到檔案編號的磁碟

// uniqueInodes 去掉硬連結：它們共用空間，移走也省不到。
func uniqueInodes(root string, in []found) []found {
	type key struct{ d, i uint64 }
	seen := map[key]bool{}
	out := in[:0]
	for _, x := range in {
		st := statOf(filepath.Join(root, x.rel), x.fi)
		k := key{st.Dev, st.Ino}
		if st.Ino != 0 && seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, x)
	}
	return out
}

// sameContent 先比開頭再比全部，回傳內容完全相同的群組。
func sameContent(ctx context.Context, root string, in []found, prog *Progress) [][]found {
	if len(in) < 2 {
		return nil
	}
	var out [][]found
	for _, g := range bucket(ctx, root, in, headSize, prog) {
		if g[0].fi.Size() <= headSize {
			out = append(out, g)
			continue
		}
		out = append(out, bucket(ctx, root, g, -1, prog)...)
	}
	return out
}

func bucket(ctx context.Context, root string, in []found, limit int64, prog *Progress) [][]found {
	m := map[[32]byte][]found{}
	var keys [][32]byte
	for _, x := range in {
		h, err := hashFile(ctx, filepath.Join(root, x.rel), limit, prog)
		if err != nil {
			continue
		}
		if m[h] == nil {
			keys = append(keys, h)
		}
		m[h] = append(m[h], x)
	}
	var out [][]found
	for _, k := range keys {
		if len(m[k]) > 1 {
			out = append(out, m[k])
		}
	}
	return out
}

type ctxReader struct {
	ctx  context.Context
	r    io.Reader
	prog *Progress
}

func (c ctxReader) Read(b []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(b)
	c.prog.Bytes.Add(int64(n))
	return n, err
}

func hashFile(ctx context.Context, path string, limit int64, prog *Progress) (sum [32]byte, err error) {
	f, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	var r io.Reader = f
	if limit >= 0 {
		r = io.LimitReader(f, limit)
	}
	h := sha256.New()
	if _, err := io.CopyBuffer(h, ctxReader{ctx, r, prog}, make([]byte, 256<<10)); err != nil {
		return sum, err
	}
	h.Sum(sum[:0])
	return sum, nil
}

var reCopy = regexp.MustCompile(`(?i)([ _-]*\(\d+\)|[ _-]+copy( \d+)?|的?(副本|拷貝)( ?\d+)?| \d)$`)

func looksLikeCopy(rel string) bool {
	base := filepath.Base(rel)
	return reCopy.MatchString(strings.TrimSuffix(base, filepath.Ext(base)))
}

// sortKeepFirst 把最像正本的排第一：檔名不像複本、比較早、路徑比較短。
func sortKeepFirst(g []found) {
	sort.SliceStable(g, func(i, j int) bool {
		a, b := g[i], g[j]
		if ca, cb := looksLikeCopy(a.rel), looksLikeCopy(b.rel); ca != cb {
			return !ca
		}
		if !a.fi.ModTime().Equal(b.fi.ModTime()) {
			return a.fi.ModTime().Before(b.fi.ModTime())
		}
		if len(a.rel) != len(b.rel) {
			return len(a.rel) < len(b.rel)
		}
		return a.rel < b.rel
	})
}
