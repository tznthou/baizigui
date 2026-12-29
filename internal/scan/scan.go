// Package scan 走訪資料夾並彙整用量。為了省記憶體，只保留看得到的細節：
// 每個資料夾留最大的幾個檔案，小資料夾只留總數，點進去時再重新掃。
package scan

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"

	"baizigui/internal/fsx"
	"baizigui/internal/kind"
)

const (
	topFiles  = 40
	pruneSize = 4 << 20
	readBatch = 256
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

type inode struct{ dev, ino uint64 }

type walker struct {
	ctx  context.Context
	dev  uint64
	seen map[inode]struct{}
	prog *Progress
}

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
	w := &walker{ctx: ctx, dev: fsx.Usage(root, fi).Dev, seen: map[inode]struct{}{}, prog: prog}
	d := w.walk(root, filepath.Base(root), 0)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d.Denied {
		return nil, os.ErrPermission
	}
	return d, nil
}

func (w *walker) walk(path, name string, depth int) *Dir {
	d := &Dir{Name: name}
	f, err := os.Open(path)
	if err != nil {
		d.Denied = true
		return d
	}
	var subs []string
	for {
		if w.ctx.Err() != nil {
			break
		}
		ents, err := f.ReadDir(readBatch)
		for _, e := range ents {
			if e.IsDir() {
				subs = append(subs, e.Name())
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue
			}
			w.addFile(d, filepath.Join(path, fi.Name()), fi)
		}
		if err != nil {
			if err != io.EOF && len(ents) == 0 && d.Files == 0 && len(subs) == 0 {
				d.Denied = true
			}
			break
		}
	}
	f.Close() // 先關檔再往下走，深層資料夾才不會吃光檔案描述子

	for _, s := range subs {
		if w.ctx.Err() != nil {
			break
		}
		p := filepath.Join(path, s)
		if p == "/System/Volumes" || p == "/proc" || p == "/dev" || p == "/sys" {
			continue
		}
		fi, err := os.Lstat(p)
		if err != nil || !fi.IsDir() {
			continue
		}
		if fsx.Usage(p, fi).Dev != w.dev {
			continue
		}
		c := w.walk(p, s, depth+1)
		if kind.IsPackage(s) {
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
	sort.Slice(d.Dirs, func(i, j int) bool { return d.Dirs[i].Size > d.Dirs[j].Size })
	if depth >= 2 && d.Size < pruneSize {
		d.Dirs, d.Top, d.Rest, d.RestN = nil, nil, 0, 0
		d.Pruned = true
	}
	return d
}

func (w *walker) addFile(d *Dir, path string, fi os.FileInfo) {
	st := fsx.Usage(path, fi)
	size := st.Alloc
	if st.Nlink > 1 && fi.Mode().IsRegular() {
		k := inode{st.Dev, st.Ino}
		if _, dup := w.seen[k]; dup {
			size = 0 // 硬連結共用同一份空間，只算一次
		}
		w.seen[k] = struct{}{}
	}
	k := kind.Of(fi.Name())
	d.Size += size
	d.Files++
	d.Kinds[k] += size
	w.prog.Files.Add(1)
	w.prog.Bytes.Add(size)

	n := len(d.Top)
	if n == topFiles && size <= d.Top[n-1].Size {
		d.Rest += size
		d.RestN++
		return
	}
	i := sort.Search(n, func(i int) bool { return d.Top[i].Size < size })
	d.Top = append(d.Top, File{})
	copy(d.Top[i+1:], d.Top[i:])
	d.Top[i] = File{fi.Name(), size, k}
	if len(d.Top) > topFiles {
		last := d.Top[topFiles]
		d.Rest += last.Size
		d.RestN++
		d.Top = d.Top[:topFiles]
	}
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
