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
	"unsafe"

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

	mu   sync.Mutex
	seen map[uint64]struct{} // 算過的硬連結。只掃同一顆磁碟，所以編號就夠了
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
	w := &walker{ctx: ctx, dev: fsx.Usage(root, fi).Dev, seen: map[uint64]struct{}{}, prog: prog, run: make(chan struct{}, workers())}
	w.run <- struct{}{}
	d := w.walk(root, filepath.Base(root), 0)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errors.New("這個資料夾剛剛不見了")
	}
	if d.Denied {
		return nil, os.ErrPermission
	}
	return d, nil
}

// walk 讀一個資料夾和底下的全部。呼叫的人要先占住 run 的一格。在別的磁碟上時回傳 nil。
func (w *walker) walk(path, name string, depth int) *Dir {
	d := &Dir{Name: name}
	var subs []string
	other := false
	err := fsx.List(path, func(dev uint64) bool {
		other = dev != w.dev
		return !other && w.ctx.Err() == nil
	}, func(e *fsx.Entry) bool {
		if e.Dir {
			subs = append(subs, strings.Clone(e.Name))
		} else {
			w.addFile(d, e)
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
		if p == "/System/Volumes" || p == "/proc" || p == "/dev" || p == "/sys" {
			continue
		}
		if i == len(subs)-1 { // 最後一個自己做，不用等別人
			kids[i] = w.walk(p, s, depth+1)
			break
		}
		select {
		case w.run <- struct{}{}:
			spawned = true
			wg.Go(func() {
				kids[i] = w.walk(p, s, depth+1)
				<-w.run
			})
		default:
			kids[i] = w.walk(p, s, depth+1)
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
	// 同樣大的照名稱排，重掃時畫面才不會自己跳動
	slices.SortFunc(d.Dirs, func(a, b *Dir) int { return cmp.Or(cmp.Compare(b.Size, a.Size), strings.Compare(a.Name, b.Name)) })
	d.Dirs, d.Top = slices.Clip(d.Dirs), slices.Clip(d.Top)
	return d
}

func (w *walker) addFile(d *Dir, e *fsx.Entry) {
	size := e.Alloc
	if e.Nlink > 1 {
		w.mu.Lock()
		if _, dup := w.seen[e.Ino]; dup {
			size = 0 // 硬連結共用同一份空間，只算一次
		}
		w.seen[e.Ino] = struct{}{}
		w.mu.Unlock()
	}
	k := kind.Of(e.Name)
	d.Size += size
	d.Files++
	d.Kinds[k] += size

	n := len(d.Top)
	after := func(f File) bool { return f.Size < size || f.Size == size && f.Name > e.Name }
	if n == topFiles && !after(d.Top[n-1]) {
		d.Rest += size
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
	d.Top = slices.Insert(d.Top, i, File{strings.Clone(e.Name), size, k})
}

// Cost 粗估這份結果占多少記憶體。
func (d *Dir) Cost() int64 {
	n := int64(unsafe.Sizeof(*d)) + int64(len(d.Name)) + 8
	for _, f := range d.Top {
		n += int64(unsafe.Sizeof(f)) + int64(len(f.Name))
	}
	for _, c := range d.Dirs {
		n += c.Cost()
	}
	return n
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

// Find 依相對路徑找節點。回傳 nil 表示沒有這個節點，或它的細節已經省略。
func (d *Dir) Find(rel string) *Dir {
	cur := d
	if rel == "." || rel == "" {
		return cur
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		var next *Dir
		for _, c := range cur.Dirs {
			if c.Name == part {
				next = c
				break
			}
		}
		if next == nil {
			return nil
		}
		cur = next
	}
	if cur.Pruned {
		return nil
	}
	return cur
}
