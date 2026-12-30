// Package scan 走訪資料夾並彙整用量。為了省記憶體，只保留看得到的細節：
// 每個資料夾留最大的幾個檔案，小資料夾只留總數，點進去時再重新掃。
package scan

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"baizigui/internal/fsx"
	"baizigui/internal/kind"
)

const (
	topFiles  = 40
	pruneSize = 4 << 20
)

// File 是一個檔案的用量。
type File struct {
	Name string
	Size int64
	Kind kind.Kind
}

// Dir 是一個資料夾的彙整結果。
type Dir struct {
	Name   string
	Size   int64
	Files  int64
	Kinds  [kind.N]int64
	Dirs   []*Dir
	Top    []File // 直屬檔案中最大的幾個，由大到小
	RestN  int64  // 沒列進 Top 的直屬檔案數
	Rest   int64
	Pruned bool // 細節被省略，要看得重新掃
	Opaque bool // 套件，不往下看
	Denied bool // 沒有權限讀
}

// Progress 讓畫面可以顯示目前掃到哪。
type Progress struct {
	Files atomic.Int64
	Bytes atomic.Int64
}

type walker struct {
	ctx  context.Context
	dev  uint64
	prog *Progress

	run chan struct{} // 同時讀幾個資料夾；拿到一格才能動

	mu    sync.Mutex
	links map[uint64]link // 硬連結，掃完才決定算在誰頭上。只掃同一顆磁碟，所以編號就夠了
}

// spot 是一個資料夾在樹上的位置，掃完要把硬連結的大小往上加時才用得到。
type spot struct {
	d    *Dir
	up   *spot
	path string
}

// link 是好幾個檔案共用的同一份空間，和目前算在哪一個頭上。
type link struct {
	size int64
	at   *spot
	name string
}

// workers 是同時讀幾個資料夾。等磁碟的時間多過計算，所以比核心數多一些；再多就只是互相等。
var workers = func() int { return min(max(2*runtime.GOMAXPROCS(0), 4), 16) }

// Run 掃描 root。
func Run(ctx context.Context, root string, prog *Progress) (*Dir, error) {
	fi, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, errors.New("這不是資料夾")
	}
	if prog == nil {
		prog = &Progress{}
	}
	w := &walker{ctx: ctx, dev: fsx.Usage(root, fi).Dev, links: map[uint64]link{}, prog: prog, run: make(chan struct{}, workers())}
	w.run <- struct{}{}
	d := w.walk(root, filepath.Base(root), 0, nil)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errors.New("這個資料夾剛剛不見了")
	}
	if d.Denied {
		return nil, os.ErrPermission
	}
	w.settle(d)
	return d, nil
}

// settle 把每一份共用的空間算給路徑排最前面的那個檔案。資料夾是同時讀的，
// 先讀到誰就算誰的話，檔案沒變，每次掃出來的大小也會不一樣。
func (w *walker) settle(root *Dir) {
	for _, l := range w.links {
		if l.size == 0 {
			continue
		}
		k := kind.Of(l.name)
		if !l.at.d.Pruned && !l.at.d.Opaque {
			l.at.d.lift(l.name, l.size, k)
		}
		for s := l.at; s != nil; s = s.up {
			s.d.Size += l.size
			s.d.Kinds[k] += l.size
		}
	}
	root.sort()
}

// lift 把掃的時候先當成 0 的檔案改成真正的大小，排到該在的位置。
func (d *Dir) lift(name string, size int64, k kind.Kind) {
	if i := slices.IndexFunc(d.Top, func(f File) bool { return f.Name == name }); i >= 0 {
		d.Top = slices.Delete(d.Top, i, i+1)
	} else {
		d.RestN-- // 原本算在沒列出來的那些裡
	}
	d.list(File{name, size, k})
}

func (d *Dir) sort() {
	// 同樣大的照名稱排，重掃時畫面才不會自己跳動
	slices.SortFunc(d.Dirs, func(a, b *Dir) int { return cmp.Or(cmp.Compare(b.Size, a.Size), strings.Compare(a.Name, b.Name)) })
	for _, c := range d.Dirs {
		c.sort()
	}
}

// away 是不必看的系統位置，裡面不是使用者的檔案。
func away(p string) bool {
	return p == "/System/Volumes" || p == "/proc" || p == "/dev" || p == "/sys"
}

// walk 讀一個資料夾和底下的全部。呼叫的人要先占住 run 的一格。在別的磁碟上時回傳 nil。
func (w *walker) walk(path, name string, depth int, up *spot) *Dir {
	d := &Dir{Name: name}
	here := &spot{d, up, path}
	var subs []string
	other := false
	err := fsx.List(path, func(dev uint64) bool {
		other = dev != w.dev
		return !other && w.ctx.Err() == nil
	}, func(e *fsx.Entry) bool {
		if e.Dir {
			subs = append(subs, strings.Clone(e.Name))
		} else {
			w.addFile(here, e)
		}
		return w.ctx.Err() == nil
	})
	if other {
		return nil
	}
	if err != nil && d.Files == 0 && len(subs) == 0 {
		d.Denied = true
	}
	w.prog.Files.Add(d.Files)
	w.prog.Bytes.Add(d.Size)

	// 有空的格子就分出去同時做，沒有就自己做。到這裡檔案都關了，深層資料夾不會吃光檔案描述子。
	kids := make([]*Dir, len(subs))
	var wg sync.WaitGroup
	spawned := false
	for i, s := range subs {
		if w.ctx.Err() != nil {
			break
		}
		p := filepath.Join(path, s)
		if away(p) {
			continue
		}
		if i == len(subs)-1 { // 最後一個自己做，不用等別人
			kids[i] = w.walk(p, s, depth+1, here)
			break
		}
		select {
		case w.run <- struct{}{}:
			spawned = true
			wg.Go(func() {
				kids[i] = w.walk(p, s, depth+1, here)
				<-w.run
			})
		default:
			kids[i] = w.walk(p, s, depth+1, here)
		}
	}
	if spawned {
		<-w.run // 等的時候把格子讓出來
		wg.Wait()
		w.run <- struct{}{}
	}

	for _, c := range kids {
		if c == nil {
			continue
		}
		if kind.IsPackage(c.Name) {
			c.Opaque = true
			c.Dirs, c.Top, c.Rest, c.RestN = nil, nil, 0, 0
		}
		d.Size += c.Size
		d.Files += c.Files
		for i, v := range c.Kinds {
			d.Kinds[i] += v
		}
		d.Dirs = append(d.Dirs, c)
	}
	if depth >= 2 && d.Size < pruneSize {
		d.Dirs, d.Top, d.Rest, d.RestN = nil, nil, 0, 0
		d.Pruned = true
		return d
	}
	d.Dirs, d.Top = slices.Clip(d.Dirs), slices.Clip(d.Top)
	return d
}

func (w *walker) addFile(at *spot, e *fsx.Entry) {
	d, size, k := at.d, e.Alloc, kind.Of(e.Name)
	if e.Nlink > 1 {
		w.mu.Lock()
		l, dup := w.links[e.Ino]
		if !dup {
			w.prog.Bytes.Add(size)
		}
		if !dup || cmp.Or(strings.Compare(at.path, l.at.path), strings.Compare(e.Name, l.name)) < 0 {
			w.links[e.Ino] = link{size, at, strings.Clone(e.Name)}
		}
		w.mu.Unlock()
		size = 0 // 硬連結共用同一份空間，只算一次；算誰的等全部掃完再說
	}
	d.Size += size
	d.Files++
	d.Kinds[k] += size
	d.list(File{e.Name, size, k})
}

// list 把檔案排進最大的那幾個；排不進去的只記數量和大小。
func (d *Dir) list(f File) {
	n := len(d.Top)
	after := func(x File) bool { return x.Size < f.Size || x.Size == f.Size && x.Name > f.Name }
	if n == topFiles && !after(d.Top[n-1]) {
		d.Rest += f.Size
		d.RestN++
		return
	}
	if n == topFiles {
		n--
		d.Rest += d.Top[n].Size
		d.RestN++
		d.Top = d.Top[:n]
	}
	i := sort.Search(n, func(i int) bool { return after(d.Top[i]) })
	f.Name = strings.Clone(f.Name)
	d.Top = slices.Insert(d.Top, i, f)
}

// Main 回傳占最多空間的種類。
func (d *Dir) Main() kind.Kind {
	best := kind.Other
	var max int64
	for i, v := range d.Kinds {
		if v > max {
			best, max = kind.Kind(i), v
		}
	}
	return best
}
