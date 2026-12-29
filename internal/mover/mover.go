// Package mover 搬動檔案、記錄每一步，並且可以整批復原。
// 它從不刪除使用者的檔案，也從不覆蓋既有檔案。
package mover

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"baizigui/internal/fsx"
	"baizigui/internal/plan"
)

// Mover 負責搬檔案和歷史紀錄。
type Mover struct {
	dir string
	mu  sync.Mutex
	now func() time.Time
}

// New 建立 Mover，紀錄存在 dir。
func New(dir string) (*Mover, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Mover{dir: dir, now: time.Now}, nil
}

// line 是紀錄檔的一行。先寫 try 再搬，搬完寫 done，中途斷電也知道做到哪。
type line struct {
	Op   string    `json:"op"` // head, mkdir, try, done, back, undone
	Root string    `json:"root,omitempty"`
	Kind string    `json:"kind,omitempty"`
	Time time.Time `json:"time,omitzero"`
	N    int       `json:"n,omitempty"`
	From string    `json:"from,omitempty"`
	To   string    `json:"to,omitempty"`
	Size int64     `json:"size,omitempty"`
	Dev  uint64    `json:"dev,omitempty"`
	Ino  uint64    `json:"ino,omitempty"`
}

// Failure 說明哪個檔案沒搬成。
type Failure struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Result 是一次套用或復原的結果。
type Result struct {
	Batch   string    `json:"batch"`
	Moved   int       `json:"moved"`
	Bytes   int64     `json:"bytes"`
	Drawers int       `json:"drawers"`
	Failed  []Failure `json:"failed"`
}

// Batch 是歷史紀錄的一筆。
type Batch struct {
	ID      string    `json:"id"`
	Root    string    `json:"root"`
	Kind    string    `json:"kind"`
	Time    time.Time `json:"time"`
	Moved   int       `json:"moved"`
	Bytes   int64     `json:"bytes"`
	Undone  bool      `json:"undone"`
	Pending int       `json:"pending"` // 還可以復原的檔案數
}

// Move 是使用者確認過的一筆搬動。
type Move struct {
	ID     int    `json:"id"`
	Drawer string `json:"drawer"`
}

type journal struct{ f *os.File }

func (j *journal) write(l line) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	_, err = j.f.Write(append(b, '\n'))
	return err
}

// Apply 依照使用者確認的內容搬檔案。
func (m *Mover) Apply(p *plan.Plan, moves []Move) (*Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	byID := make(map[int]*plan.Item, len(p.Items))
	for _, it := range p.Items {
		byID[it.ID] = it
	}
	type job struct {
		it     *plan.Item
		drawer string
	}
	var jobs []job
	seen := map[int]bool{}
	for _, mv := range moves {
		it := byID[mv.ID]
		if it == nil {
			return nil, fmt.Errorf("提案裡沒有第 %d 個檔案", mv.ID)
		}
		if seen[mv.ID] {
			return nil, fmt.Errorf("「%s」被指定了兩次", it.Name)
		}
		seen[mv.ID] = true
		d, err := plan.CleanDrawer(mv.Drawer)
		if err != nil {
			return nil, fmt.Errorf("「%s」：%w", mv.Drawer, err)
		}
		jobs = append(jobs, job{it, d})
	}
	if len(jobs) == 0 {
		return nil, errors.New("沒有要搬的檔案")
	}

	id, f, err := m.create()
	if err != nil {
		return nil, fmt.Errorf("寫不了復原紀錄，所以沒有搬任何檔案：%w", err)
	}
	defer f.Close()
	j := &journal{f}
	if err := j.write(line{Op: "head", Root: p.Root, Kind: p.Kind, Time: m.now()}); err != nil {
		return nil, fmt.Errorf("寫不了復原紀錄，所以沒有搬任何檔案：%w", err)
	}

	res := &Result{Batch: id, Failed: []Failure{}}
	drawers := map[string]error{}
	usedDrawers := map[string]bool{}
	for n, jb := range jobs {
		fail := func(why string) { res.Failed = append(res.Failed, Failure{jb.it.Rel, why}) }
		src := filepath.Join(p.Root, jb.it.Rel)
		fi, err := os.Lstat(src)
		if err != nil {
			fail("檔案已經不在原本的位置")
			continue
		}
		if !jb.it.Same(fi) {
			fail("提案之後檔案有變動，先不搬")
			continue
		}
		if jb.it.KeepRel != "" {
			k, err := os.Lstat(filepath.Join(p.Root, jb.it.KeepRel))
			if err != nil || k.Size() != jb.it.KeepSize || !k.ModTime().Equal(jb.it.KeepMod) {
				fail("要保留的那一份已經不在或改過，所以這份不搬")
				continue
			}
		}
		key := plan.Fold(jb.drawer)
		dst := filepath.Join(p.Root, jb.drawer)
		derr, ok := drawers[key]
		if !ok {
			derr = openDrawer(j, dst)
			drawers[key] = derr
		}
		if derr != nil {
			fail(derr.Error())
			continue
		}
		if err := moveInto(j, n+1, src, dst, jb.it, fi); err != nil {
			if errors.Is(err, errJournal) {
				return res, fmt.Errorf("復原紀錄寫不進去，已停在第 %d 個檔案：%w", n+1, err)
			}
			fail(explain(err))
			continue
		}
		usedDrawers[key] = true
		res.Moved++
		res.Bytes += jb.it.Alloc
	}
	res.Drawers = len(usedDrawers)
	return res, nil
}

var errJournal = errors.New("紀錄寫入失敗")

func openDrawer(j *journal, dst string) error {
	fi, err := os.Lstat(dst)
	switch {
	case err == nil && fi.IsDir():
		return nil
	case err == nil:
		return errors.New("已經有同名的檔案或捷徑，抽屜開不了")
	case !errors.Is(err, fs.ErrNotExist):
		return errors.New(explain(err))
	}
	if err := j.write(line{Op: "mkdir", To: dst}); err != nil {
		return errJournal
	}
	if err := os.Mkdir(dst, 0o755); err != nil {
		return errors.New(explain(err))
	}
	return nil
}

func moveInto(j *journal, n int, src, dstDir string, it *plan.Item, fi os.FileInfo) error {
	ext := filepath.Ext(it.Name)
	stem := strings.TrimSuffix(it.Name, ext)
	if stem == "" {
		stem, ext = it.Name, ""
	}
	st := fsx.StatOf(fi)
	for i := 1; i < 1000; i++ {
		name := it.Name
		if i > 1 {
			name = fmt.Sprintf("%s %d%s", stem, i, ext)
		}
		dst := filepath.Join(dstDir, name)
		if _, err := os.Lstat(dst); err == nil {
			continue
		}
		l := line{Op: "try", N: n, From: src, To: dst, Size: fi.Size(), Dev: st.Dev, Ino: st.Ino}
		if err := j.write(l); err != nil {
			return errJournal
		}
		err := fsx.RenameNoReplace(src, dst)
		if errors.Is(err, fsx.ErrExists) {
			continue
		}
		if err != nil {
			return err
		}
		// done 寫不進去也不必中斷：復原時會用 try 記下的身分認出檔案。
		_ = j.write(line{Op: "done", N: n, From: src, To: dst, Size: it.Alloc})
		return nil
	}
	return errors.New("抽屜裡有太多同名檔案")
}

func explain(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "沒有權限搬動"
	case errors.Is(err, fs.ErrNotExist):
		return "檔案已經不在原本的位置"
	case strings.Contains(err.Error(), "cross-device"):
		return "抽屜在另一顆磁碟上，不能直接搬"
	case strings.Contains(err.Error(), "no space"):
		return "磁碟沒有空間了"
	case strings.Contains(err.Error(), "name too long"):
		return "檔名太長"
	}
	return err.Error()
}

func (m *Mover) create() (string, *os.File, error) {
	base := m.now().Format("20060102-150405")
	for i := 0; i < 1000; i++ {
		id := fmt.Sprintf("%s-%03d", base, i)
		f, err := os.OpenFile(filepath.Join(m.dir, id+".jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return id, f, err
	}
	return "", nil, errors.New("紀錄檔名稱用完了")
}

type record struct {
	head   line
	mkdirs []string
	ops    []*op
	undone bool
}

type op struct {
	try  line
	done bool
	back bool
	size int64
}

func validID(id string) bool {
	if len(id) != len("20060102-150405-000") {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

func (m *Mover) load(id string) (*record, error) {
	if !validID(id) {
		return nil, errors.New("找不到這筆紀錄")
	}
	f, err := os.Open(filepath.Join(m.dir, id+".jsonl"))
	if err != nil {
		return nil, errors.New("找不到這筆紀錄")
	}
	defer f.Close()
	r := &record{}
	byDst := map[string]*op{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var l line
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue // 斷電時可能留下半行
		}
		switch l.Op {
		case "head":
			r.head = l
		case "mkdir":
			r.mkdirs = append(r.mkdirs, l.To)
		case "try":
			o := &op{try: l}
			r.ops = append(r.ops, o)
			byDst[l.To] = o
		case "done":
			if o := byDst[l.To]; o != nil {
				o.done, o.size = true, l.Size
			}
		case "back":
			if o := byDst[l.To]; o != nil {
				o.back = true
			}
		case "undone":
			r.undone = true
		}
	}
	return r, sc.Err()
}

// Undo 把一批檔案搬回原位。後來被移走或原位已有新檔案的，會列出來，不硬搬。
func (m *Mover) Undo(id string) (*Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, err := m.load(id)
	if err != nil {
		return nil, err
	}
	if r.undone {
		return nil, errors.New("這批已經復原過了")
	}
	f, err := os.OpenFile(filepath.Join(m.dir, id+".jsonl"), os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	j := &journal{f}
	res := &Result{Batch: id, Failed: []Failure{}}
	for i := len(r.ops) - 1; i >= 0; i-- {
		o := r.ops[i]
		if o.back {
			continue
		}
		fi, err := os.Lstat(o.try.To)
		same := false
		if err == nil {
			st := fsx.StatOf(fi)
			same = st.Ino == o.try.Ino && st.Dev == o.try.Dev
		}
		if !o.done && !same {
			continue // 這一步當時沒有搬成
		}
		name := filepath.Base(o.try.To)
		if err != nil {
			res.Failed = append(res.Failed, Failure{name, "檔案已經不在抽屜裡"})
			continue
		}
		if err := os.MkdirAll(filepath.Dir(o.try.From), 0o755); err != nil {
			res.Failed = append(res.Failed, Failure{name, explain(err)})
			continue
		}
		if err := fsx.RenameNoReplace(o.try.To, o.try.From); err != nil {
			why := explain(err)
			if errors.Is(err, fsx.ErrExists) {
				why = "原本的位置已經有同名檔案，先留在抽屜裡"
			}
			res.Failed = append(res.Failed, Failure{name, why})
			continue
		}
		_ = j.write(line{Op: "back", To: o.try.To})
		res.Moved++
		res.Bytes += o.size
	}
	for _, d := range r.mkdirs {
		removeIfEmpty(d)
	}
	if len(res.Failed) == 0 {
		_ = j.write(line{Op: "undone", Time: m.now()})
	}
	return res, nil
}

// removeIfEmpty 收掉自己建立、而且已經空了的抽屜。Finder 會自動放 .DS_Store，不算內容。
func removeIfEmpty(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.Name() != ".DS_Store" {
			return
		}
	}
	if len(ents) == 1 {
		_ = os.Remove(filepath.Join(dir, ".DS_Store"))
	}
	_ = os.Remove(dir)
}

// History 由新到舊列出最近的紀錄。
func (m *Mover) History(limit int) ([]Batch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ents, err := os.ReadDir(m.dir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range ents {
		id := strings.TrimSuffix(e.Name(), ".jsonl")
		if id != e.Name() && validID(id) {
			ids = append(ids, id)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	out := []Batch{}
	for _, id := range ids {
		if len(out) >= limit {
			break
		}
		r, err := m.load(id)
		if err != nil {
			continue
		}
		b := Batch{ID: id, Root: r.head.Root, Kind: r.head.Kind, Time: r.head.Time, Undone: r.undone}
		for _, o := range r.ops {
			if o.done {
				b.Moved++
				b.Bytes += o.size
				if !o.back {
					b.Pending++
				}
			}
		}
		if b.Moved > 0 {
			out = append(out, b)
		}
	}
	return out, nil
}
