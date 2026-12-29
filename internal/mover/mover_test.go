package mover

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"baizigui/internal/fsx"
	"baizigui/internal/plan"
)

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func body(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("讀不到 %s：%v", path, err)
	}
	return string(b)
}

func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("%s 應該不存在", path)
	}
}

func setup(t *testing.T, files map[string]string) (string, *Mover, *plan.Plan) {
	t.Helper()
	d := t.TempDir()
	for n, b := range files {
		put(t, filepath.Join(d, n), b)
	}
	m, err := New(filepath.Join(t.TempDir(), "history"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := plan.Sort(context.Background(), d, "")
	if err != nil {
		t.Fatal(err)
	}
	return d, m, p
}

func to(p *plan.Plan, drawer string) []Move {
	var out []Move
	for _, it := range p.Items {
		out = append(out, Move{ID: it.ID, Drawer: drawer})
	}
	return out
}

func TestApply再Undo完全還原(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A", "b.txt": "B"})
	r, err := m.Apply(p, to(p, "文件"))
	if err != nil || r.Moved != 2 || r.Drawers != 1 || len(r.Failed) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	if body(t, filepath.Join(d, "文件/a.txt")) != "A" {
		t.Error("內容不對")
	}
	gone(t, filepath.Join(d, "a.txt"))
	h, _, _ := m.History(10, "")
	if len(h) != 1 || h[0].Moved != 2 || h[0].Pending != 2 || h[0].Undone {
		t.Fatalf("紀錄 %+v", h)
	}
	put(t, filepath.Join(d, "文件/.DS_Store"), "finder")
	u, err := m.Undo(r.Batch)
	if err != nil || u.Moved != 2 || len(u.Failed) != 0 {
		t.Fatalf("%+v %v", u, err)
	}
	if body(t, filepath.Join(d, "a.txt")) != "A" || body(t, filepath.Join(d, "b.txt")) != "B" {
		t.Error("沒有還原")
	}
	gone(t, filepath.Join(d, "文件"))
	if _, err := m.Undo(r.Batch); err == nil {
		t.Error("同一批不該能復原兩次")
	}
	h, _, _ = m.History(10, "")
	if !h[0].Undone || h[0].Pending != 0 {
		t.Errorf("紀錄 %+v", h)
	}
}

func Test絕不覆蓋既有檔案(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "新", "文件/a.txt": "舊", "文件/a 2.txt": "舊二"})
	r, err := m.Apply(p, to(p, "文件"))
	if err != nil || r.Moved != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if body(t, filepath.Join(d, "文件/a.txt")) != "舊" || body(t, filepath.Join(d, "文件/a 2.txt")) != "舊二" || body(t, filepath.Join(d, "文件/a 3.txt")) != "新" {
		t.Error("既有檔案被動到了")
	}
	if u, err := m.Undo(r.Batch); err != nil || u.Moved != 1 {
		t.Fatalf("%+v %v", u, err)
	}
	if body(t, filepath.Join(d, "a.txt")) != "新" || body(t, filepath.Join(d, "文件/a.txt")) != "舊" {
		t.Error("復原弄錯檔案")
	}
}

func TestUndo原位已有新檔案時不硬搬(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A", "b.txt": "B"})
	r, _ := m.Apply(p, to(p, "文件"))
	put(t, filepath.Join(d, "a.txt"), "後來的")
	u, err := m.Undo(r.Batch)
	if err != nil || u.Moved != 1 || len(u.Failed) != 1 {
		t.Fatalf("%+v %v", u, err)
	}
	if body(t, filepath.Join(d, "a.txt")) != "後來的" || body(t, filepath.Join(d, "文件/a.txt")) != "A" {
		t.Error("檔案被覆蓋")
	}
	h, _, _ := m.History(10, "")
	if h[0].Undone || h[0].Pending != 1 {
		t.Errorf("應該還能復原剩下的一個：%+v", h[0])
	}
	if err := os.Remove(filepath.Join(d, "a.txt")); err != nil {
		t.Fatal(err)
	}
	if u, err := m.Undo(r.Batch); err != nil || u.Moved != 1 || len(u.Failed) != 0 {
		t.Fatalf("第二次復原 %+v %v", u, err)
	}
}

func Test提案後檔案變動就不搬(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A", "b.txt": "B", "c.txt": "C"})
	put(t, filepath.Join(d, "a.txt"), "改過而且變長")
	if err := os.Remove(filepath.Join(d, "b.txt")); err != nil {
		t.Fatal(err)
	}
	r, err := m.Apply(p, to(p, "文件"))
	if err != nil || r.Moved != 1 || len(r.Failed) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	if body(t, filepath.Join(d, "a.txt")) != "改過而且變長" {
		t.Error("變動過的檔案被搬走")
	}
}

func Test大小一樣但改過內容也不搬(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "AAAA"})
	f := filepath.Join(d, "a.txt")
	put(t, f, "BBBB")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(f, later, later); err != nil {
		t.Fatal(err)
	}
	r, err := m.Apply(p, to(p, "文件"))
	if err != nil || r.Moved != 0 || len(r.Failed) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if body(t, f) != "BBBB" {
		t.Error("檔案被搬走")
	}
}

func Test抽屜位置被占用或是捷徑(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A"})
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(d, "外面")); err != nil {
		t.Fatal(err)
	}
	r, err := m.Apply(p, to(p, "外面"))
	if err != nil || r.Moved != 0 || len(r.Failed) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if e, _ := os.ReadDir(outside); len(e) != 0 {
		t.Error("檔案順著捷徑跑出去了")
	}
	if r, err = m.Apply(p, to(p, "a.txt")); err != nil || r.Moved != 0 {
		t.Fatalf("抽屜和檔案同名：%+v %v", r, err)
	}
	if body(t, filepath.Join(d, "a.txt")) != "A" {
		t.Error("檔案不見了")
	}
}

func TestApply拒絕不合格的要求(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A"})
	id := p.Items[0].ID
	for name, mv := range map[string][]Move{
		"空的": nil, "不存在": {{ID: 999, Drawer: "x"}}, "重複": {{ID: id, Drawer: "x"}, {ID: id, Drawer: "y"}}, "跳出去": {{ID: id, Drawer: "../x"}}, "沒名字": {{ID: id, Drawer: ""}},
	} {
		if _, err := m.Apply(p, mv); err == nil {
			t.Errorf("%s 應該被拒絕", name)
		}
	}
	if body(t, filepath.Join(d, "a.txt")) != "A" {
		t.Error("檔案被動到")
	}
	if h, _, _ := m.History(10, ""); len(h) != 0 {
		t.Errorf("不該留下紀錄：%+v", h)
	}
}

func Test正本不在或改過就不搬重複檔(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A", "keep.txt": "A"})
	var it *plan.Item
	for _, x := range p.Items {
		if x.Rel == "a.txt" {
			it = x
		}
	}
	fi, _ := os.Stat(filepath.Join(d, "keep.txt"))
	it.KeepRel, it.KeepSize, it.KeepMod = "keep.txt", fi.Size(), fi.ModTime()
	put(t, filepath.Join(d, "keep.txt"), "改了內容")
	r, err := m.Apply(p, []Move{{ID: it.ID, Drawer: plan.Hold}})
	if err != nil || r.Moved != 0 || len(r.Failed) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if err := os.Remove(filepath.Join(d, "keep.txt")); err != nil {
		t.Fatal(err)
	}
	if r, _ = m.Apply(p, []Move{{ID: it.ID, Drawer: plan.Hold}}); r.Moved != 0 {
		t.Error("正本不在卻搬了")
	}
}

// 大小和修改時間各自都要把關：只有其中一個變了，也不能把另一份移走。
func Test正本只變一點也不搬重複檔(t *testing.T) {
	for name, change := range map[string]func(p string, was os.FileInfo) error{
		"大小一樣、內容改過": func(p string, was os.FileInfo) error {
			if err := os.WriteFile(p, []byte("B"), 0o644); err != nil {
				return err
			}
			return os.Chtimes(p, time.Time{}, was.ModTime().Add(time.Hour))
		},
		"時間一樣、大小不同": func(p string, was os.FileInfo) error {
			if err := os.WriteFile(p, []byte("AA"), 0o644); err != nil {
				return err
			}
			return os.Chtimes(p, time.Time{}, was.ModTime())
		},
	} {
		d, m, p := setup(t, map[string]string{"a.txt": "A", "keep.txt": "A"})
		keep := filepath.Join(d, "keep.txt")
		fi, err := os.Stat(keep)
		if err != nil {
			t.Fatal(err)
		}
		it := byName(p)["a.txt"]
		it.KeepRel, it.KeepSize, it.KeepMod = "keep.txt", fi.Size(), fi.ModTime()
		if err := change(keep, fi); err != nil {
			t.Fatal(err)
		}
		if r, err := m.Apply(p, []Move{{ID: it.ID, Drawer: plan.Hold}}); err != nil || r.Moved != 0 || len(r.Failed) != 1 {
			t.Errorf("%s：%+v %v", name, r, err)
		}
	}
}

// 抽屜裡的檔案後來被換成同名的資料夾，復原時不能把那個資料夾搬走。
func Test復原不搬同名的資料夾(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A"})
	r, _ := m.Apply(p, to(p, "文件"))
	at := filepath.Join(d, "文件/a.txt")
	if err := os.Remove(at); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(at, "裡面.txt"), "後來")
	if u, err := m.Undo(r.Batch); err != nil || u.Moved != 0 || len(u.Failed) != 1 {
		t.Errorf("%+v %v", u, err)
	}
	if body(t, filepath.Join(at, "裡面.txt")) != "後來" {
		t.Error("資料夾被動到")
	}
	gone(t, filepath.Join(d, "a.txt"))
}

// 有些網路磁碟問不到檔案編號。這時認不出誰是誰，不能把別的檔案當成當時那一個。
func Test問不到檔案編號就不亂認(t *testing.T) {
	d := t.TempDir()
	statOf = func(path string, fi os.FileInfo) fsx.Stat {
		st := fsx.StatOf(path, fi)
		st.Ino = 0
		return st
	}
	t.Cleanup(func() { statOf = fsx.StatOf })
	put(t, filepath.Join(d, "文件/a.txt"), "別")
	o := &op{try: line{To: filepath.Join(d, "文件/a.txt"), Size: 3}}
	if fi, err := os.Lstat(o.try.To); err != nil || fi.Size() != o.try.Size {
		t.Fatal(err, fi.Size())
	}
	if _, ok := o.is(o.try.To); ok {
		t.Error("認成同一個檔案")
	}
}

// 模擬搬完檔案、還沒寫 done 就斷電。
func Test斷電後仍可復原(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A", "b.txt": "B"})
	r, _ := m.Apply(p, to(p, "文件"))
	jf := filepath.Join(m.dir, r.Batch+".jsonl")
	lines := strings.Split(strings.TrimSpace(body(t, jf)), "\n")
	last := lines[len(lines)-1]
	if !strings.Contains(last, `"done"`) {
		t.Fatalf("最後一行應該是 done：%s", last)
	}
	cut := strings.Join(lines[:len(lines)-1], "\n") + "\n" + last[:len(last)/2]
	if err := os.WriteFile(jf, []byte(cut), 0o600); err != nil {
		t.Fatal(err)
	}
	u, err := m.Undo(r.Batch)
	if err != nil || u.Moved != 2 {
		t.Fatalf("%+v %v", u, err)
	}
	body(t, filepath.Join(d, "a.txt"))
	body(t, filepath.Join(d, "b.txt"))
}

// try 寫了但沒搬成，之後別人放了同名檔案：不能把別人的檔案搬走。
func TestUndo不碰沒搬成的那一步(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A"})
	r, _ := m.Apply(p, to(p, "文件"))
	jf := filepath.Join(m.dir, r.Batch+".jsonl")
	lines := strings.Split(strings.TrimSpace(body(t, jf)), "\n")
	if err := os.WriteFile(jf, []byte(strings.Join(lines[:len(lines)-1], "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(d, "文件/a.txt"), filepath.Join(d, "別處.txt")); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(d, "文件/a.txt"), "別人的")
	u, err := m.Undo(r.Batch)
	if err != nil || u.Moved != 0 {
		t.Fatalf("%+v %v", u, err)
	}
	if body(t, filepath.Join(d, "文件/a.txt")) != "別人的" {
		t.Error("動到別人的檔案")
	}
}

func TestUndo不認得的編號(t *testing.T) {
	_, m, _ := setup(t, nil)
	for _, id := range []string{"", "../../etc/passwd", "20260101-000000-000"} {
		if _, err := m.Undo(id); err == nil {
			t.Errorf("%q 應該失敗", id)
		}
	}
}

func TestUndo保留使用者後來放進抽屜的東西(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A"})
	r, _ := m.Apply(p, to(p, "文件"))
	put(t, filepath.Join(d, "文件/後來.txt"), "後來")
	if _, err := m.Undo(r.Batch); err != nil {
		t.Fatal(err)
	}
	if body(t, filepath.Join(d, "文件/後來.txt")) != "後來" {
		t.Error("後來的檔案不見了")
	}
}

func Test紀錄寫不進去就不搬(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A"})
	if err := os.RemoveAll(m.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Apply(p, to(p, "文件")); err == nil {
		t.Fatal("應該失敗")
	}
	body(t, filepath.Join(d, "a.txt"))
	gone(t, filepath.Join(d, "文件"))
}

// 斷電留下半行時，之後寫的紀錄不能跟它黏在一起。
func Test半行紀錄不影響復原(t *testing.T) {
	_, m, p := setup(t, map[string]string{"a.txt": "A", "b.txt": "B"})
	r, _ := m.Apply(p, to(p, "文件"))
	f, err := os.OpenFile(filepath.Join(m.dir, r.Batch+".jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"op":"try","fr`)
	f.Close()
	if _, err := m.Undo(r.Batch); err != nil {
		t.Fatal(err)
	}
	h, _, _ := m.History(1, "")
	if len(h) != 1 || !h[0].Undone || h[0].Pending != 0 {
		t.Errorf("%+v", h)
	}
}

func Test斷電那批看得到也能復原(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A"})
	r, _ := m.Apply(p, to(p, "文件"))
	jf := filepath.Join(m.dir, r.Batch+".jsonl")
	keep := ""
	for _, l := range strings.SplitAfter(body(t, jf), "\n") {
		if !strings.Contains(l, `"done"`) {
			keep += l
		}
	}
	put(t, jf, keep)
	if h, _, _ := m.History(1, ""); len(h) != 1 || h[0].Moved != 1 || h[0].Pending != 1 || h[0].Bytes == 0 {
		t.Errorf("%+v", h)
	}
	if u, err := m.Undo(r.Batch); err != nil || u.Moved != 1 {
		t.Errorf("%+v %v", u, err)
	}
	body(t, filepath.Join(d, "a.txt"))
}

// 復原到一半斷電：檔案已經回家、只是沒記到，再按一次復原不該報錯。
func Test復原到一半斷電(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A", "b.txt": "B"})
	r, _ := m.Apply(p, to(p, "文件"))
	if err := os.Rename(filepath.Join(d, "文件/b.txt"), filepath.Join(d, "b.txt")); err != nil {
		t.Fatal(err)
	}
	u, err := m.Undo(r.Batch)
	if err != nil || u.Moved != 1 || len(u.Failed) != 0 {
		t.Fatalf("%+v %v", u, err)
	}
	if h, _, _ := m.History(1, ""); !h[0].Undone || h[0].Pending != 0 {
		t.Errorf("%+v", h)
	}
}

func Test復原不跟著捷徑走(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A"})
	r, _ := m.Apply(p, to(p, "文件"))
	other := t.TempDir()
	put(t, filepath.Join(other, "a.txt"), "別人的")
	put(t, filepath.Join(other, ".DS_Store"), "x")
	if err := os.Rename(filepath.Join(d, "文件"), filepath.Join(d, "舊文件")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(d, "文件")); err != nil {
		t.Fatal(err)
	}
	u, err := m.Undo(r.Batch)
	if err != nil || u.Moved != 0 || len(u.Failed) != 1 {
		t.Fatalf("%+v %v", u, err)
	}
	gone(t, filepath.Join(d, "a.txt"))
	if body(t, filepath.Join(other, "a.txt")) != "別人的" {
		t.Error("動到捷徑另一頭")
	}
	// 捷徑另一頭只剩 .DS_Store 時，也不能被當成空抽屜收掉
	if err := os.Remove(filepath.Join(other, "a.txt")); err != nil {
		t.Fatal(err)
	}
	_, _ = m.Undo(r.Batch)
	body(t, filepath.Join(other, ".DS_Store"))
}

// 紀錄檔被改過也不能把檔案搬到整理範圍外。
func Test復原不離開整理的資料夾(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A"})
	r, _ := m.Apply(p, to(p, "文件"))
	out := filepath.Join(t.TempDir(), "a.txt")
	jf := filepath.Join(m.dir, r.Batch+".jsonl")
	quote := func(s string) string { b, _ := json.Marshal(s); return `"from":` + string(b) } // Windows 路徑的反斜線要跳脫
	changed := strings.ReplaceAll(body(t, jf), quote(filepath.Join(d, "a.txt")), quote(out))
	if !strings.Contains(changed, quote(out)) {
		t.Fatal("紀錄沒有改到")
	}
	put(t, jf, changed)
	if u, err := m.Undo(r.Batch); err != nil || u.Moved != 0 {
		t.Errorf("%+v %v", u, err)
	}
	gone(t, out)
}

func Test一批裡很多同名檔案(t *testing.T) {
	files := map[string]string{}
	for i := range 2*syncEvery + 5 {
		files[fmt.Sprintf("%03d/同名.txt", i)] = fmt.Sprint(i)
	}
	d, m, _ := setup(t, files)
	p := &plan.Plan{Root: d}
	var mv []Move
	for i := range len(files) {
		rel := fmt.Sprintf("%03d/同名.txt", i)
		fi, err := os.Lstat(filepath.Join(d, rel))
		if err != nil {
			t.Fatal(err)
		}
		st := fsx.StatOf(filepath.Join(d, rel), fi)
		p.Items = append(p.Items, &plan.Item{ID: i + 1, Rel: rel, Name: "同名.txt", Size: fi.Size(), Mod: fi.ModTime(), Dev: st.Dev, Ino: st.Ino})
		mv = append(mv, Move{ID: i + 1, Drawer: "抽屜"})
	}
	r, err := m.Apply(p, mv)
	if err != nil || r.Moved != len(files) {
		t.Fatalf("%+v %v", r, err)
	}
	seen := map[string]bool{}
	ents, _ := os.ReadDir(filepath.Join(d, "抽屜"))
	for _, e := range ents {
		seen[body(t, filepath.Join(d, "抽屜", e.Name()))] = true
	}
	if len(seen) != len(files) {
		t.Errorf("只剩 %d 份內容，應該有 %d 份", len(seen), len(files))
	}
	if u, err := m.Undo(r.Batch); err != nil || u.Moved != len(files) {
		t.Fatalf("%+v %v", u, err)
	}
	for n, b := range files {
		if body(t, filepath.Join(d, n)) != b {
			t.Errorf("%s 內容不對", n)
		}
	}
}

// 確認過抽屜之後、真的要搬之前，抽屜被換成捷徑。
func Test搬的當下抽屜被換掉就不搬(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A"})
	other := t.TempDir()
	if err := os.Symlink(other, filepath.Join(d, "文件")); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(m.dir, "x"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := &step{it: p.Items[0], drawer: filepath.Join(d, "文件"), src: filepath.Join(d, "a.txt"), dst: filepath.Join(d, "文件/a.txt")}
	if err := s.move(&journal{f: f}, d, map[string]bool{}); err == nil {
		t.Error("應該要停下來")
	}
	body(t, filepath.Join(d, "a.txt"))
	gone(t, filepath.Join(other, "a.txt"))
}

func byName(p *plan.Plan) map[string]*plan.Item {
	m := map[string]*plan.Item{}
	for _, it := range p.Items {
		m[it.Name] = it
	}
	return m
}

func Test改名後能復原(t *testing.T) {
	d, m, p := setup(t, map[string]string{"IMG_1.png": "1", "IMG_2.png": "2", "IMG_3.png": "3", "清楚.txt": "4", "山景.png": "原本就有"})
	it := byName(p)
	var saw []string
	r, err := m.ApplyWatch(p, []Move{
		{ID: it["IMG_1.png"].ID, Drawer: "旅行", Name: "金閣寺.png"},
		{ID: it["IMG_2.png"].ID, Drawer: "旅行", Name: "金閣寺.png"}, // 兩個建議一樣
		{ID: it["IMG_3.png"].ID, Name: "山景.png"},                // 留在原地，而且名字已經有人用
		{ID: it["清楚.txt"].ID, Drawer: "旅行", Name: "清楚.txt"},     // 名字沒變不算改名
	}, func(n, dr string) { saw = append(saw, dr+"/"+n) })
	if err != nil || r.Moved != 4 || r.Renamed != 3 || r.Stayed != 1 || r.Drawers != 1 || len(r.Failed) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	for f, want := range map[string]string{"旅行/金閣寺.png": "1", "旅行/金閣寺 2.png": "2", "山景 2.png": "3", "山景.png": "原本就有", "旅行/清楚.txt": "4"} {
		if got := body(t, filepath.Join(d, f)); got != want {
			t.Errorf("%s：%q", f, got)
		}
	}
	if strings.Join(saw, " ") != "旅行/金閣寺.png 旅行/金閣寺.png /山景.png 旅行/清楚.txt" {
		t.Errorf("%q", saw)
	}
	saw = nil
	u, err := m.UndoWatch(r.Batch, func(n, dr string) { saw = append(saw, dr+"/"+n) })
	if err != nil || u.Moved != 4 {
		t.Fatalf("%+v %v", u, err)
	}
	for f, want := range map[string]string{"IMG_1.png": "1", "IMG_2.png": "2", "IMG_3.png": "3", "山景.png": "原本就有", "清楚.txt": "4"} {
		if got := body(t, filepath.Join(d, f)); got != want {
			t.Errorf("復原 %s：%q", f, got)
		}
	}
	gone(t, filepath.Join(d, "旅行"))
	gone(t, filepath.Join(d, "山景 2.png"))
	if saw[1] != "/IMG_3.png" {
		t.Errorf("只改名的復原時沒有抽屜：%q", saw)
	}
}

func Test不合格的新檔名一個都不搬(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.pdf": "A", "b.pdf": "B"})
	it := byName(p)
	for _, bad := range []string{"../x.pdf", "x.exe", "x", ".x.pdf", "x/y.pdf", ".pdf", " .pdf", "x\u202Efdp.pdf", "~x.pdf", strings.Repeat("長", 90) + ".pdf"} {
		if _, err := m.Apply(p, []Move{{ID: it["b.pdf"].ID, Drawer: "抽屜"}, {ID: it["a.pdf"].ID, Drawer: "抽屜", Name: bad}}); err == nil {
			t.Errorf("%q 應該被拒絕", bad)
		}
	}
	for _, same := range []string{"a.pdf", "A.pdf"} {
		if _, err := m.Apply(p, []Move{{ID: it["a.pdf"].ID, Name: same}}); err == nil {
			t.Errorf("留在原地又沒改名（%s）應該被拒絕", same)
		}
	}
	if body(t, filepath.Join(d, "a.pdf")) != "A" || body(t, filepath.Join(d, "b.pdf")) != "B" {
		t.Error("檔案被動到")
	}
	gone(t, filepath.Join(d, "抽屜"))
}

func gathered(t *testing.T, files map[string]string, picks ...string) (string, *Mover, *plan.Plan, map[string]*plan.Item) {
	t.Helper()
	d, m, _ := setup(t, files)
	var ps []plan.Pick
	for _, x := range picks {
		ps = append(ps, plan.Pick{Rel: x, Deep: true})
	}
	p, err := plan.Gather(context.Background(), d, "", ps)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]*plan.Item{}
	for _, it := range p.Items {
		by[filepath.ToSlash(it.Rel)] = it
	}
	return d, m, p, by
}

func Test跨資料夾彙整後可以完全復原(t *testing.T) {
	files := map[string]string{"2026/甲/發票.pdf": "甲", "2026/乙/發票.pdf": "乙", "2025/舊/發票.pdf": "舊", "2025/舊/合約.pdf": "合約"}
	d, m, p, by := gathered(t, files, "2025", "2026")
	r, err := m.Apply(p, []Move{
		{ID: by["2025/舊/發票.pdf"].ID, Drawer: "發票"},
		{ID: by["2026/甲/發票.pdf"].ID, Drawer: "發票", Name: "發票（甲）.pdf"},
		{ID: by["2026/乙/發票.pdf"].ID, Drawer: "發票"},
	})
	if err != nil || r.Moved != 3 || r.Drawers != 1 || r.Stayed != 0 || r.Renamed != 1 || len(r.Failed) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	for n, want := range map[string]string{"發票/發票.pdf": "舊", "發票/發票（甲）.pdf": "甲", "發票/發票 2.pdf": "乙", "2025/舊/合約.pdf": "合約"} {
		if body(t, filepath.Join(d, n)) != want {
			t.Errorf("%s 的內容不對", n)
		}
	}
	if fi, err := os.Stat(filepath.Join(d, "2026/甲")); err != nil || !fi.IsDir() {
		t.Error("搬空的資料夾要留著")
	}
	seen := map[string]string{}
	if r, err = m.UndoWatch(r.Batch, func(n, drawer string) { seen[n] = drawer }); err != nil || r.Moved != 3 || seen["發票.pdf"] != "發票" {
		t.Fatalf("%+v %v %v", r, err, seen)
	}
	for n, want := range files {
		if body(t, filepath.Join(d, n)) != want {
			t.Errorf("%s 沒有復原", n)
		}
	}
	gone(t, filepath.Join(d, "發票"))
}

// 保留的那份也在同一批裡搬走時，重複的那份要先搬，不然會以為正本不見了。
func Test正本和複本一起搬(t *testing.T) {
	d, m, p, by := gathered(t, map[string]string{"甲/a.pdf": "一樣", "乙/a 副本.pdf": "一樣"}, "甲", "乙")
	for _, it := range p.Items {
		it.Drawer = "發票"
	}
	if err := p.Settle(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, err := m.Apply(p, []Move{{ID: by["甲/a.pdf"].ID, Drawer: "發票"}, {ID: by["乙/a 副本.pdf"].ID, Drawer: plan.Hold}})
	if err != nil || r.Moved != 2 || len(r.Failed) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	body(t, filepath.Join(d, "發票/a.pdf"))
	body(t, filepath.Join(d, plan.Hold, "a 副本.pdf"))
	if r, err = m.Undo(r.Batch); err != nil || r.Moved != 2 || len(r.Failed) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

func Test本來就在抽屜裡的不會被改成編號(t *testing.T) {
	d, m, p, by := gathered(t, map[string]string{"發票/a.pdf": "A", "甲/b.pdf": "B"}, "發票", "甲")
	r, err := m.Apply(p, []Move{{ID: by["發票/a.pdf"].ID, Drawer: "發票"}, {ID: by["甲/b.pdf"].ID, Drawer: "發票"}})
	if err != nil || r.Moved != 1 || len(r.Failed) != 1 || !strings.Contains(r.Failed[0].Reason, "已經在") {
		t.Fatalf("%+v %v", r, err)
	}
	if body(t, filepath.Join(d, "發票/a.pdf")) != "A" || body(t, filepath.Join(d, "發票/b.pdf")) != "B" {
		t.Error("檔案不對")
	}
}

func Test子資料夾裡的檔案只改名(t *testing.T) {
	d, m, p, by := gathered(t, map[string]string{"甲/a.pdf": "A"}, "甲")
	var drawers []string
	watch := func(_, drawer string) { drawers = append(drawers, drawer) }
	r, err := m.ApplyWatch(p, []Move{{ID: by["甲/a.pdf"].ID, Name: "新名字.pdf"}}, watch)
	if err != nil || r.Moved != 1 || r.Stayed != 1 || r.Drawers != 0 || body(t, filepath.Join(d, "甲/新名字.pdf")) != "A" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := m.UndoWatch(r.Batch, watch); err != nil || body(t, filepath.Join(d, "甲/a.pdf")) != "A" {
		t.Fatal(err)
	}
	if strings.Join(drawers, "|") != "|" {
		t.Errorf("沒有換資料夾，畫面卻看到抽屜 %q", drawers)
	}
}

// swap 把 path 換成另一個同名檔案。舊的先留著，免得檔案系統把同一個編號再發出去。
func swap(t *testing.T, path, data string) {
	t.Helper()
	if err := os.Rename(path, path+".舊"); err != nil {
		t.Fatal(err)
	}
	put(t, path, data)
}

func Test復原只放回當時搬的那個檔案(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "AAA", "b.txt": "BBB", "c.txt": "CCC"})
	r, err := m.Apply(p, to(p, "文件"))
	if err != nil {
		t.Fatal(err)
	}
	swap(t, filepath.Join(d, "文件/a.txt"), "別的檔案")
	swap(t, filepath.Join(d, "文件/b.txt"), "XXX") // 大小剛好一樣
	f, err := os.OpenFile(filepath.Join(d, "文件/c.txt"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("＋自己加的")
	f.Close()
	u, err := m.Undo(r.Batch)
	if err != nil || u.Moved != 1 || len(u.Failed) != 2 {
		t.Fatalf("%+v %v", u, err)
	}
	gone(t, filepath.Join(d, "a.txt"))
	gone(t, filepath.Join(d, "b.txt"))
	if body(t, filepath.Join(d, "文件/a.txt")) != "別的檔案" || body(t, filepath.Join(d, "c.txt")) != "CCC＋自己加的" {
		t.Error("換過的要留在抽屜，直接改過內容的要放回去")
	}
	if h, _, _ := m.History(1, ""); h[0].Undone || h[0].Pending != 2 {
		t.Errorf("%+v", h[0])
	}
}

// exFAT 和網路磁碟重新掛載後，檔案編號可能整批換掉，或根本問不到。
func Test檔案編號變了也能復原(t *testing.T) {
	for name, ino := range map[string]func(uint64) uint64{"換掉": func(i uint64) uint64 { return i + 1000 }, "問不到": func(uint64) uint64 { return 0 }} {
		d, m, p := setup(t, map[string]string{"a.txt": "AAA", "b.txt": "BBB"})
		r, err := m.Apply(p, to(p, "文件"))
		if err != nil {
			t.Fatal(err)
		}
		swap(t, filepath.Join(d, "文件/b.txt"), "XXX")
		if err := os.Chtimes(filepath.Join(d, "文件/b.txt"), time.Time{}, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		statOf = func(path string, fi os.FileInfo) fsx.Stat {
			st := fsx.StatOf(path, fi)
			st.Ino = ino(st.Ino)
			return st
		}
		u, err := m.Undo(r.Batch)
		statOf = fsx.StatOf
		if err != nil || u.Moved != 1 || len(u.Failed) != 1 || body(t, filepath.Join(d, "a.txt")) != "AAA" {
			t.Errorf("%s：%+v %v", name, u, err)
		}
	}
}

// 0.5.0 以前的紀錄沒有修改時間，更新後也要能復原。
func Test舊版的紀錄也能復原(t *testing.T) {
	_, m, p := setup(t, map[string]string{"a.txt": "AAA"})
	r, _ := m.Apply(p, to(p, "文件"))
	jf := filepath.Join(m.dir, r.Batch+".jsonl")
	old := regexp.MustCompile(`"mod":"[^"]*",`).ReplaceAllString(body(t, jf), "")
	old = regexp.MustCompile(`"ino":\d+`).ReplaceAllString(old, `"ino":1`)
	if old == body(t, jf) || strings.Contains(old, `"mod"`) {
		t.Fatal("紀錄沒有改到")
	}
	put(t, jf, old)
	if u, err := m.Undo(r.Batch); err != nil || u.Moved != 1 {
		t.Errorf("%+v %v", u, err)
	}
}

func Test不放進不能動的資料夾(t *testing.T) {
	d, m, p := setup(t, map[string]string{"a.txt": "A", "b.txt": "B", "專案/go.mod": "", "一般/x": ""})
	m.Closed = func(dir string) string {
		if filepath.Base(dir) == "專案" {
			return "程式專案"
		}
		return ""
	}
	r, err := m.Apply(p, []Move{{ID: 1, Drawer: "專案"}, {ID: 2, Drawer: "一般"}})
	if err != nil || r.Moved != 1 || len(r.Failed) != 1 || !strings.Contains(r.Failed[0].Reason, "程式專案") {
		t.Fatalf("%+v %v", r, err)
	}
	body(t, filepath.Join(d, "a.txt"))
	body(t, filepath.Join(d, "一般/b.txt"))
}

// 搬進去的檔案讓抽屜看起來像程式時，同一批剩下的還是要收完。
func Test搬到一半不改判(t *testing.T) {
	files := map[string]string{}
	for i := range syncEvery + 5 {
		files[fmt.Sprintf("%03d.txt", i)] = "x"
	}
	d, m, p := setup(t, files)
	m.Closed = func(dir string) string {
		if _, err := os.Lstat(filepath.Join(dir, "000.txt")); err == nil {
			return "像程式"
		}
		return ""
	}
	if r, err := m.Apply(p, to(p, "抽屜")); err != nil || r.Moved != len(files) {
		t.Fatalf("%+v %v", r, err)
	}
	body(t, filepath.Join(d, "抽屜/204.txt"))
}

func Test紀錄可以一直往前翻(t *testing.T) {
	d, m, _ := setup(t, nil)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local)
	m.now = func() time.Time { return at }
	for i := range 7 {
		put(t, filepath.Join(d, "a.txt"), "x")
		p, _ := plan.Sort(context.Background(), d, "")
		if _, err := m.Apply(p, to(p, fmt.Sprint("格", i))); err != nil {
			t.Fatal(err)
		}
		if i%2 == 0 { // 有些在同一秒內
			at = at.Add(time.Second)
		}
	}
	var ids []string
	last := ""
	for page := range 4 {
		h, more, err := m.History(3, last)
		if err != nil || more != (page < 2) {
			t.Fatalf("第 %d 頁：%v %v", page, more, err)
		}
		for _, b := range h {
			ids = append(ids, b.ID)
			last = b.ID
		}
		if !more {
			break
		}
	}
	if len(ids) != 7 || !slices.IsSortedFunc(ids, func(a, b string) int { return strings.Compare(b, a) }) || len(slices.Compact(ids)) != 7 {
		t.Errorf("%v", ids)
	}
	if u, err := m.Undo(ids[6]); err != nil || u.Moved != 1 {
		t.Errorf("最早的一批：%+v %v", u, err)
	}
}
