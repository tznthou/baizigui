package mover

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	p, err := plan.Sort(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	return d, m, p
}

func to(p *plan.Plan, drawer string) []Move {
	var out []Move
	for _, it := range p.Items {
		out = append(out, Move{it.ID, drawer})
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
	h, _ := m.History(10)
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
	h, _ = m.History(10)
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
	h, _ := m.History(10)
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
		"空的": nil, "不存在": {{999, "x"}}, "重複": {{id, "x"}, {id, "y"}}, "跳出去": {{id, "../x"}}, "沒名字": {{id, ""}},
	} {
		if _, err := m.Apply(p, mv); err == nil {
			t.Errorf("%s 應該被拒絕", name)
		}
	}
	if body(t, filepath.Join(d, "a.txt")) != "A" {
		t.Error("檔案被動到")
	}
	if h, _ := m.History(10); len(h) != 0 {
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
	r, err := m.Apply(p, []Move{{it.ID, plan.Hold}})
	if err != nil || r.Moved != 0 || len(r.Failed) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if err := os.Remove(filepath.Join(d, "keep.txt")); err != nil {
		t.Fatal(err)
	}
	if r, _ = m.Apply(p, []Move{{it.ID, plan.Hold}}); r.Moved != 0 {
		t.Error("正本不在卻搬了")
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
