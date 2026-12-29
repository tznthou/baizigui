package plan

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"baizigui/internal/fsx"
)

// KindGather 是跨子資料夾彙整的提案。
const KindGather = "gather"

const (
	treeDepth = 3   // 資料夾清單最多列幾層，更深的併進上一層
	treeRows  = 300 // 清單太長時少列一層
	shutRows  = 3   // 同一層不能選的最多列幾個
)

// Folder 是挑資料夾清單裡的一列。
type Folder struct {
	Rel   string `json:"rel"` // 相對於 Root；Root 本身是「.」
	Name  string `json:"name"`
	Depth int    `json:"depth"`
	Files int    `json:"files"` // 可以搬的檔案數，含底下的資料夾
	Bytes int64  `json:"bytes"`
	Own   bool   `json:"own,omitempty"`  // 只指直接放在這個資料夾裡的檔案
	Lock  string `json:"lock,omitempty"` // 不能選的原因
}

// Pick 是使用者勾選的範圍。
type Pick struct {
	Rel  string `json:"rel"`
	Deep bool   `json:"deep"` // 連底下的資料夾一起；false 表示只要直接放在裡面的檔案
}

type node struct {
	rel, name  string
	own, files int
	ownB, size int64
	lock       string
	kids       []*node
}

func (n *node) seen() bool { return n.files > 0 || n.lock != "" }

// Folders 列出 root 底下可以挑的資料夾。more 是列不下、畫面要提醒的資料夾數。
func Folders(ctx context.Context, root, home string, prog *Progress) (rows []Folder, more int, err error) {
	if prog == nil {
		prog = &Progress{}
	}
	if _, err := os.ReadDir(root); err != nil {
		return nil, 0, err
	}
	top := &node{rel: "."}
	all := map[string]*node{".": top}
	// 太深的資料夾不另外記，找最近的上層
	near := func(rel string) *node {
		for ; ; rel = filepath.Dir(rel) {
			if n := all[rel]; n != nil {
				return n
			}
		}
	}
	err = walk(ctx, root, home, func(rel, why string) error {
		n := all[rel]
		if n == nil {
			if strings.Count(rel, string(filepath.Separator)) >= treeDepth {
				return nil
			}
			n = &node{rel: rel, name: filepath.Base(rel)}
			up := near(filepath.Dir(rel))
			up.kids = append(up.kids, n)
			all[rel] = n
		}
		n.lock = why
		return nil
	}, func(rel string, fi os.FileInfo) {
		prog.Files.Add(1)
		prog.Bytes.Add(fi.Size())
		n := near(filepath.Dir(rel))
		n.own++
		n.ownB += fi.Size()
	})
	if err != nil {
		return nil, 0, err
	}
	top.add()
	total := 0
	for depth := treeDepth; depth > 0; depth-- {
		rows = top.list(nil, 0, depth)
		total = max(total, len(rows))
		if len(rows) <= treeRows {
			break
		}
	}
	rows = rows[:min(len(rows), treeRows)]
	return rows, total - len(rows), nil
}

// add 把底下的數量加總上來。
func (n *node) add() {
	n.files, n.size = n.own, n.ownB
	for _, k := range n.kids {
		k.add()
		n.files += k.files
		n.size += k.size
	}
}

// list 由上往下排成一列一列。left 是還能往下列幾層。
func (n *node) list(rows []Folder, depth, left int) []Folder {
	if left == 0 {
		return rows
	}
	open, shut := []*node{}, []*node{}
	for _, k := range n.kids {
		if k.lock != "" {
			shut = append(shut, k)
		} else if k.seen() {
			open = append(open, k)
		}
	}
	// 底下還有別的資料夾可以挑時，直接放在這裡的檔案自己一列，勾了什麼才不會含糊
	if n.own > 0 && (len(open) > 0 || n.rel == ".") {
		rows = append(rows, Folder{Rel: n.rel, Name: "直接放在這裡的檔案", Depth: depth, Files: n.own, Bytes: n.ownB, Own: true})
	}
	slices.SortFunc(open, func(a, b *node) int { return strings.Compare(a.name, b.name) })
	for _, k := range open {
		rows = append(rows, Folder{Rel: k.rel, Name: k.name, Depth: depth, Files: k.files, Bytes: k.size})
		rows = k.list(rows, depth+1, left-1)
	}
	slices.SortFunc(shut, func(a, b *node) int { return strings.Compare(a.name, b.name) })
	for i, k := range shut {
		if i == shutRows && len(shut) > shutRows+1 {
			return append(rows, Folder{Rel: k.rel, Name: fmt.Sprintf("另外 %d 個資料夾", len(shut)-i), Depth: depth, Lock: "也是拆開會壞或讀不到的"})
		}
		rows = append(rows, Folder{Rel: k.rel, Name: k.name, Depth: depth, Lock: k.lock})
	}
	return rows
}

// Gather 列出勾選範圍裡可以搬的檔案。一開始全部留在原地，由 AI 挑出要收的。
func Gather(ctx context.Context, root, home string, picks []Pick) (*Plan, error) {
	if len(picks) == 0 {
		return nil, errors.New("還沒有勾選資料夾")
	}
	if _, err := os.ReadDir(root); err != nil {
		return nil, err
	}
	deep, own, way := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, x := range picks {
		rel := filepath.Clean(x.Rel)
		if x.Rel == "" || !filepath.IsLocal(rel) {
			return nil, errors.New("勾選的資料夾不在這個範圍裡")
		}
		if x.Deep {
			deep[rel] = true
		} else {
			own[rel] = true
		}
		for up := rel; up != "."; up = filepath.Dir(up) {
			way[up] = true // 走到勾選的資料夾會經過的路
		}
	}
	inside := func(rel string) bool {
		for ; ; rel = filepath.Dir(rel) {
			if deep[rel] {
				return true
			}
			if rel == "." {
				return false
			}
		}
	}
	p := &Plan{Kind: KindGather, Root: root, Items: []*Item{}, Folders: []string{}, Notes: []string{}}
	err := walk(ctx, root, home, func(rel, why string) error {
		if filepath.Dir(rel) == "." {
			if why == "" {
				p.Folders = append(p.Folders, rel)
				if way[rel] || inside(rel) {
					p.Near = append(p.Near, rel)
				}
			} else {
				p.shut = append(p.shut, rel)
				p.Folders = slices.DeleteFunc(p.Folders, func(f string) bool { return f == rel }) // 進去才發現讀不到
			}
		}
		if why != "" || way[rel] || inside(rel) {
			return nil
		}
		return fs.SkipDir
	}, func(rel string, fi os.FileInfo) {
		dir := filepath.Dir(rel)
		if !own[dir] && !inside(dir) {
			return
		}
		if len(p.Items) >= MaxItems {
			p.Truncated++
			return
		}
		it := newItem(0, root, rel, fi)
		it.Reason = "不在要收的範圍，留在原地"
		p.Items = append(p.Items, it)
	})
	if err != nil {
		return nil, err
	}
	// 同一個資料夾的排在一起，畫面才能照來源分段
	slices.SortStableFunc(p.Items, func(a, b *Item) int {
		return cmp.Or(strings.Compare(filepath.Dir(a.Rel), filepath.Dir(b.Rel)), strings.Compare(a.Name, b.Name))
	})
	for i, it := range p.Items {
		it.ID = i + 1
	}
	return p, nil
}

// Settle 在 AI 挑完之後收尾：不放進不能動的資料夾、已經在抽屜裡的不用搬、內容完全相同的只收一份。
func (p *Plan) Settle(ctx context.Context) error {
	home := func(it *Item) bool { return Fold(filepath.Dir(it.Rel)) == Fold(it.Drawer) }
	bySize := map[int64][]found{}
	byRel := map[string]*Item{}
	for _, it := range p.Items {
		if it.Drawer == "" {
			continue
		}
		it.Drawer = MatchFolder(it.Drawer, p.Folders) // AI 不知道有這個資料夾，名稱剛好一樣就沿用
		if slices.ContainsFunc(p.shut, func(s string) bool { return Fold(s) == Fold(it.Drawer) }) {
			it.Drawer, it.Reason = "", "「"+it.Drawer+"」不能放東西進去，先留在原地"
			continue
		}
		path := filepath.Join(p.Root, it.Rel)
		fi, err := os.Lstat(path)
		if err != nil || it.Size == 0 || !it.Same(path, fi) || fsx.Dataless(fi) {
			continue
		}
		bySize[it.Size] = append(bySize[it.Size], found{it.Rel, fi})
		byRel[it.Rel] = it
	}
	group := 0
	for _, same := range bySize {
		for _, g := range sameContent(ctx, p.Root, uniqueInodes(p.Root, same), &Progress{}) {
			sortKeepFirst(g)
			slices.SortStableFunc(g, func(a, b found) int { // 已經在抽屜裡的那份優先留著
				return cmp.Compare(b2i(home(byRel[b.rel])), b2i(home(byRel[a.rel])))
			})
			group++
			for _, x := range g[1:] {
				it := byRel[x.rel]
				if home(it) {
					continue
				}
				it.Drawer, it.Group, it.KeepRel = Hold, group, g[0].rel
				it.KeepSize, it.KeepMod = g[0].fi.Size(), g[0].fi.ModTime()
				it.Reason = "內容和「" + g[0].rel + "」完全相同"
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	for _, it := range p.Items {
		if it.Drawer != "" && home(it) {
			it.Drawer, it.Reason = "", "已經在「"+it.Drawer+"」裡了"
		}
	}
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
