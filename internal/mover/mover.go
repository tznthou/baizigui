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
	"slices"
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

	// Closed 回傳資料夾不能放東西進去的原因，空字串表示可以。提案和畫面都會先避開，這裡是最後一道。
	Closed func(dir string) string
}

// New 建立 Mover，紀錄存在 dir。
func New(dir string) (*Mover, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Mover{dir: dir, now: time.Now, Closed: func(string) string { return "" }}, nil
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
	Mod  time.Time `json:"mod,omitzero"` // 搬之前的修改時間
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
	Renamed int       `json:"renamed"` // 照使用者採用的建議改了名的檔案數
	Stayed  int       `json:"stayed"`  // 只改名、沒有換資料夾的檔案數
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
	Drawer string `json:"drawer"`         // 空字串表示留在原地，這時一定要有 Name
	Name   string `json:"name,omitempty"` // 新檔名；空字串表示不改
}

type journal struct {
	f    *os.File
	torn bool // 上一行可能只寫了一半，下一行要先換行才不會黏在一起
}

func (j *journal) write(l line) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if j.torn {
		b = append([]byte{'\n'}, b...)
	}
	_, err = j.f.Write(b)
	j.torn = err != nil
	return err
}

// intend 記下接下來要搬什麼，並確定已經寫進磁碟。沒有這一步，斷電時檔案搬了、紀錄卻可能還沒落地。
func (j *journal) intend(steps ...*step) error {
	for _, s := range steps {
		st := fsx.StatOf(s.src, s.fi)
		if err := j.write(line{Op: "try", N: s.n, From: s.src, To: s.dst, Size: s.fi.Size(), Mod: s.fi.ModTime(), Dev: st.Dev, Ino: st.Ino}); err != nil {
			return unwritable(err)
		}
	}
	if err := j.f.Sync(); err != nil {
		return unwritable(err)
	}
	return nil
}

// step 是一個檔案的搬動。
type step struct {
	n        int
	it       *plan.Item
	drawer   string // 抽屜的完整路徑；只改名的話就是原本的資料夾
	name     string // 搬過去後的檔名
	stay     bool   // 只改名，留在原本的資料夾
	src, dst string
	fi       os.FileInfo
}

// check 確認來源還是提案時的那個檔案。真的要搬之前會再確認一次。
func (s *step) check(root string) error {
	fi, err := os.Lstat(s.src)
	if err != nil {
		return errors.New("檔案已經不在原本的位置")
	}
	if !s.it.Same(s.src, fi) {
		return errors.New("提案之後檔案有變動，先不搬")
	}
	if s.it.KeepRel != "" {
		k, err := os.Lstat(filepath.Join(root, s.it.KeepRel))
		if err != nil || k.Size() != s.it.KeepSize || !k.ModTime().Equal(s.it.KeepMod) {
			return errors.New("要保留的那一份已經不在或改過，所以這份不搬")
		}
	}
	s.fi = fi
	return nil
}

// place 替檔案找一個沒人用的名字；taken 是這一輪已經預定、還沒搬進去的位置。
func (s *step) place(taken map[string]bool) error {
	ext := filepath.Ext(s.name)
	stem := strings.TrimSuffix(s.name, ext)
	if stem == "" {
		stem, ext = s.name, ""
	}
	for i := 1; i < 10000; i++ {
		name := s.name
		if i > 1 {
			name = fmt.Sprintf("%s %d%s", stem, i, ext)
		}
		dst := filepath.Join(s.drawer, name)
		if taken[plan.Fold(dst)] {
			continue
		}
		if _, err := os.Lstat(dst); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		taken[plan.Fold(dst)] = true
		s.dst = dst
		return nil
	}
	return errors.New("抽屜裡有太多同名檔案")
}

// Watch 在每個檔案真的搬好之後被呼叫，讓畫面知道它去了哪一格。只改名的話 drawer 是空字串。
type Watch func(name, drawer string)

// Apply 依照使用者確認的內容搬檔案。
func (m *Mover) Apply(p *plan.Plan, moves []Move) (*Result, error) {
	return m.ApplyWatch(p, moves, func(string, string) {})
}

// ApplyWatch 跟 Apply 一樣，並逐一回報搬好的檔案。
func (m *Mover) ApplyWatch(p *plan.Plan, moves []Move, watch Watch) (*Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	byID := make(map[int]*plan.Item, len(p.Items))
	for _, it := range p.Items {
		byID[it.ID] = it
	}
	var steps []*step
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
		s := &step{n: len(steps) + 1, it: it, name: it.Name, src: filepath.Join(p.Root, it.Rel)}
		if mv.Name != "" {
			n, err := plan.CleanFile(mv.Name, it.Name)
			if err != nil {
				return nil, fmt.Errorf("「%s」：%w", mv.Name, err)
			}
			s.name = n
		}
		if mv.Drawer == "" && mv.Name != "" {
			// 只差大小寫的話，不分大小寫的磁碟會以為新名字已經有人用，所以不當成改名。
			if plan.Fold(s.name) == plan.Fold(it.Name) {
				return nil, fmt.Errorf("「%s」沒有要改", it.Name)
			}
			s.drawer, s.stay = filepath.Dir(s.src), true
		} else {
			d, err := plan.CleanDrawer(mv.Drawer)
			if err != nil {
				return nil, fmt.Errorf("「%s」：%w", mv.Drawer, err)
			}
			s.drawer = filepath.Join(p.Root, d)
		}
		steps = append(steps, s)
	}
	if len(steps) == 0 {
		return nil, errors.New("沒有要搬的檔案")
	}
	// 重複的那份要先搬：搬之前會確認保留的那份還在原位，而保留的那份可能也在這一批裡。
	slices.SortStableFunc(steps, func(a, b *step) int {
		switch x, y := a.it.KeepRel != "", b.it.KeepRel != ""; {
		case x && !y:
			return -1
		case y && !x:
			return 1
		}
		return 0
	})

	id, f, err := m.create()
	if err != nil {
		return nil, fmt.Errorf("寫不了復原紀錄，所以沒有搬任何檔案：%s", explain(err))
	}
	defer f.Close()
	m.syncDir()
	j := &journal{f: f}
	if err := j.write(line{Op: "head", Root: p.Root, Kind: p.Kind, Time: m.now()}); err != nil {
		return nil, fmt.Errorf("寫不了復原紀錄，所以沒有搬任何檔案：%s", explain(err))
	}

	res := &Result{Batch: id, Failed: []Failure{}}
	used := map[string]bool{}
	fine := map[string]bool{} // 這一批確認過可以放的抽屜；搬到一半不因為剛放進去的檔案而改判
	for start := 0; start < len(steps); start += syncEvery {
		group := steps[start:min(start+syncEvery, len(steps))]
		ready := group[:0:0]
		taken := map[string]bool{}
		bad := map[string]error{}
		for _, s := range group {
			err := s.check(p.Root)
			if err == nil && !s.stay && sameDir(filepath.Dir(s.src), s.drawer) {
				err = errors.New("已經在這個抽屜裡了") // 照搬的話會變成「檔名 2」
			}
			if err == nil {
				key := plan.Fold(s.drawer)
				if _, ok := bad[key]; !ok {
					if why := ""; !s.stay && !fine[key] {
						if why = m.Closed(s.drawer); why != "" {
							bad[key] = fmt.Errorf("不能放進「%s」：%s", filepath.Base(s.drawer), why)
						}
					}
					if bad[key] == nil {
						fine[key] = true
						bad[key] = openDrawer(j, s.drawer)
					}
				}
				err = bad[key]
			}
			if err == nil {
				err = s.place(taken)
			}
			switch {
			case errors.Is(err, errJournal):
				return res, err
			case err != nil:
				res.fail(s, err)
			default:
				ready = append(ready, s)
			}
		}
		if len(ready) == 0 {
			continue
		}
		if err := j.intend(ready...); err != nil {
			return res, err
		}
		for _, s := range ready {
			err := s.move(j, p.Root, taken)
			if errors.Is(err, errJournal) {
				return res, err
			}
			if err != nil {
				res.fail(s, err)
				continue
			}
			drawer := ""
			if !s.stay {
				drawer = filepath.Base(s.drawer)
				used[plan.Fold(s.drawer)] = true
			} else {
				res.Stayed++
			}
			if s.name != s.it.Name {
				res.Renamed++
			}
			res.Moved++
			res.Bytes += s.it.Alloc
			watch(s.name, drawer)
		}
	}
	res.Drawers = len(used)
	return res, nil
}

func sameDir(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// syncEvery 是一次寫進磁碟的筆數。每個檔案都等磁碟會很慢，分批等就不會。
const syncEvery = 200

func (r *Result) fail(s *step, err error) {
	r.Failed = append(r.Failed, Failure{s.it.Rel, explain(err)})
}

// syncDir 讓新建的紀錄檔本身也落地。有些檔案系統不支援，失敗就算了。
func (m *Mover) syncDir() {
	if d, err := os.Open(m.dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

var errJournal = errors.New("復原紀錄寫不進去，所以停下來了")

func unwritable(err error) error { return fmt.Errorf("%w：%s", errJournal, explain(err)) }

func openDrawer(j *journal, dst string) error {
	err := isDrawer(dst)
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := j.write(line{Op: "mkdir", To: dst}); err != nil {
		return unwritable(err)
	}
	return os.Mkdir(dst, 0o755)
}

// move 真的搬檔案。預定的名字若剛好被別人占走，就換一個，並先把新名字記下來。
func (s *step) move(j *journal, root string, taken map[string]bool) error {
	for {
		if err := s.check(root); err != nil {
			return err
		}
		if err := isDrawer(s.drawer); err != nil {
			return err
		}
		err := fsx.RenameNoReplace(s.src, s.dst)
		if err == nil {
			// done 寫不進去也不必中斷：復原時會用 try 記下的身分認出檔案。
			_ = j.write(line{Op: "done", N: s.n, From: s.src, To: s.dst, Size: s.it.Alloc})
			return nil
		}
		if !errors.Is(err, fsx.ErrExists) {
			return err
		}
		if err := s.place(taken); err != nil {
			return err
		}
		if err := j.intend(s); err != nil {
			return err
		}
	}
}

// isDrawer 確認抽屜是真的資料夾，不是中途被換掉的捷徑。
func isDrawer(dst string) error {
	fi, err := os.Lstat(dst)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return errors.New("已經有同名的檔案或捷徑，抽屜開不了")
	}
	return nil
}

func explain(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "沒有權限搬動"
	case errors.Is(err, fs.ErrNotExist):
		return "檔案已經不在原本的位置"
	}
	if s := fsx.Explain(err); s != "" {
		return s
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

var statOf = fsx.StatOf // 測試用來模擬問不到檔案編號的磁碟

// is 認出檔案是不是當時記下的那一個。外接磁碟重新掛載後 Dev 可能會變，所以大小相同也算。
func (o *op) is(path string) (os.FileInfo, bool) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, false
	}
	st := statOf(path, fi)
	return fi, fsx.Regular(path, fi) && st.Ino != 0 && st.Ino == o.try.Ino && (st.Dev == o.try.Dev || fi.Size() == o.try.Size)
}

// same 確認要放回去的還是當時搬的那個檔案，不是後來放進來的同名檔案。
// 直接改過內容的仍算同一個。exFAT 和網路磁碟重新掛載後編號可能整批換掉，或根本問不到，這時看大小和修改時間。
func (o *op) same(path string, fi os.FileInfo) bool {
	if _, ok := o.is(path); ok {
		return true
	}
	return fi.Size() == o.try.Size && (o.try.Mod.IsZero() || fi.ModTime().Equal(o.try.Mod)) // 0.5.0 和更早的紀錄沒有修改時間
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
	// 搬完還沒記下 done 就斷電的，看檔案在不在抽屜裡就知道。
	for _, o := range r.ops {
		if !o.done && !o.back {
			if fi, ok := o.is(o.try.To); ok {
				o.done, o.size = true, fsx.Usage(o.try.To, fi).Alloc
			}
		}
	}
	return r, sc.Err()
}

// plain 確認 root 到 dir 之間都是真的資料夾。中間若被換成捷徑，搬過去就會跑到別的地方。
func plain(root, dir string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return errors.New("紀錄裡的位置不對，先不動它")
	}
	for ; rel != "."; rel = filepath.Dir(rel) {
		p := filepath.Join(root, rel)
		fi, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !fi.IsDir() {
			return errors.New("資料夾被換成捷徑或檔案了，先不動它")
		}
	}
	return nil
}

// Undo 把一批檔案搬回原位。後來被移走或原位已有新檔案的，會列出來，不硬搬。
func (m *Mover) Undo(id string) (*Result, error) {
	return m.UndoWatch(id, func(string, string) {})
}

// UndoWatch 跟 Undo 一樣，並逐一回報放回去的檔案和它原本待的抽屜。
func (m *Mover) UndoWatch(id string, watch Watch) (*Result, error) {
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
	j := &journal{f: f, torn: true} // 上次可能斷在半行，先換行再寫
	res := &Result{Batch: id, Failed: []Failure{}}
	for i := len(r.ops) - 1; i >= 0; i-- {
		o := r.ops[i]
		if o.back || !o.done {
			continue
		}
		name := filepath.Base(o.try.To)
		if err := o.putBack(r.head.Root); err != nil {
			if _, home := o.is(o.try.From); home {
				_ = j.write(line{Op: "back", To: o.try.To}) // 上次放回去了，只是來不及記
				continue
			}
			res.Failed = append(res.Failed, Failure{name, explain(err)})
			continue
		}
		_ = j.write(line{Op: "back", To: o.try.To})
		res.Moved++
		res.Bytes += o.size
		drawer := filepath.Base(filepath.Dir(o.try.To))
		if filepath.Dir(o.try.To) == filepath.Dir(o.try.From) {
			drawer = "" // 只改過名，沒有離開原本的資料夾
		}
		watch(filepath.Base(o.try.From), drawer)
	}
	for _, d := range r.mkdirs {
		removeIfEmpty(d)
	}
	if len(res.Failed) == 0 {
		_ = j.write(line{Op: "undone", Time: m.now()})
	}
	return res, nil
}

func (o *op) putBack(root string) error {
	if err := errors.Join(plain(root, filepath.Dir(o.try.To)), plain(root, filepath.Dir(o.try.From))); err != nil {
		return err
	}
	fi, err := os.Lstat(o.try.To)
	if err != nil {
		return errors.New("檔案已經不在抽屜裡")
	}
	if !fsx.Regular(o.try.To, fi) {
		return errors.New("抽屜裡的同名項目已經不是原本的檔案")
	}
	if !o.same(o.try.To, fi) {
		return errors.New("抽屜裡的檔案後來被換過或重新存過，不確定是不是原本那個，先留在抽屜裡")
	}
	if err := os.MkdirAll(filepath.Dir(o.try.From), 0o755); err != nil {
		return err
	}
	err = fsx.RenameNoReplace(o.try.To, o.try.From)
	if errors.Is(err, fsx.ErrExists) {
		return errors.New("原本的位置已經有同名檔案，先留在抽屜裡")
	}
	return err
}

// removeIfEmpty 收掉自己建立、而且已經空了的抽屜。Finder 會自動放 .DS_Store，不算內容。
func removeIfEmpty(dir string) {
	if isDrawer(dir) != nil {
		return // 被換成捷徑的話，不能動到捷徑另一頭
	}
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

// History 由新到舊列出紀錄，一次最多 limit 筆。before 是上一次看到的最後一筆，空字串表示從最新的開始。
// more 表示還有更早的。
func (m *Mover) History(limit int, before string) (out []Batch, more bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ents, err := os.ReadDir(m.dir)
	if err != nil {
		return nil, false, err
	}
	var ids []string
	for _, e := range ents {
		id := strings.TrimSuffix(e.Name(), ".jsonl")
		if id != e.Name() && validID(id) && (before == "" || id < before) {
			ids = append(ids, id)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	out = []Batch{}
	for _, id := range ids {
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
		if b.Moved == 0 {
			continue
		}
		if len(out) == limit {
			return out, true, nil
		}
		out = append(out, b)
	}
	return out, false, nil
}
