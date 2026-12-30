package server

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"baizigui/internal/scan"
)

func Test切回看過的資料夾(t *testing.T) {
	s, home := start(t)
	put(t, filepath.Join(home, "甲/a.txt"), "1")
	put(t, filepath.Join(home, "甲/子/b.txt"), "1")
	put(t, filepath.Join(home, "乙/c.txt"), "1")
	cached := func(p string) map[string]any {
		return decode(t, call(s, "GET", "/api/map?cached=1&path="+url.QueryEscape(filepath.Join(home, p)), nil, nil))
	}
	scanIt := func(p string) {
		if w := call(s, "POST", "/api/scan", map[string]string{"path": filepath.Join(home, p)}, nil); w.Code != 200 {
			t.Fatal(w.Body)
		}
	}
	if m := cached("甲"); m["tiles"] != nil {
		t.Error("沒看過的不該有結果")
	}
	scanIt("甲")
	scanIt("乙")
	put(t, filepath.Join(home, "甲/new.txt"), "1")
	if m := cached("甲"); m["files"] != 2.0 || m["stale"] != false {
		t.Errorf("剛掃完：%v", m)
	}
	for _, x := range s.shots {
		x.at = x.at.Add(-time.Minute)
	}
	if m := cached("甲"); m["files"] != 2.0 || m["stale"] != true {
		t.Errorf("放久了要說過期：%v", m)
	}
	if m := cached("甲/子"); m["files"] != 1.0 {
		t.Errorf("子資料夾也找得到：%v", m)
	}
	scanIt("甲")
	if m := cached("甲"); m["files"] != 3.0 || len(s.shots) != 2 {
		t.Errorf("重掃後要換成新的：%v，記住 %d 份", m, len(s.shots))
	}

	// 上層比較新，就用上層的
	scanIt("")
	put(t, filepath.Join(home, "x"), "1")
	if m := cached("乙"); m["stale"] != false {
		t.Errorf("應該用剛掃好的上層：%v", m)
	}
}

func Test搬過檔案就不用舊結果(t *testing.T) {
	s, home := start(t)
	put(t, filepath.Join(home, "D/a.pdf"), "1")
	d := filepath.Join(home, "D")
	call(s, "POST", "/api/scan", map[string]string{"path": d}, nil)
	p := decode(t, call(s, "POST", "/api/plan", map[string]any{"path": d}, nil))["plan"].(map[string]any)
	id := p["items"].([]any)[0].(map[string]any)["id"]
	r := decode(t, call(s, "POST", "/api/apply", map[string]any{"plan": p["id"], "moves": []map[string]any{{"id": id, "drawer": "文件"}}}, nil))
	if len(s.shots) != 0 {
		t.Error("搬完還留著舊結果")
	}
	call(s, "POST", "/api/scan", map[string]string{"path": d}, nil)
	call(s, "POST", "/api/undo", map[string]any{"batch": r["batch"]}, nil)
	if len(s.shots) != 0 {
		t.Error("復原後還留著舊結果")
	}
}

func Test記住的結果有上限(t *testing.T) {
	s, _ := start(t)
	big := (&scan.Dir{Name: strings.Repeat("x", shelfBytes/3)}).Pack()
	for i := range 6 {
		s.remember(fmt.Sprint("/", i), big, "")
	}
	if len(s.shots) != 3 || s.shots[0].root != "/5" {
		t.Errorf("大的只能留兩份加目前這份：%d", len(s.shots))
	}
	huge := (&scan.Dir{Name: strings.Repeat("x", shelfBytes*2)}).Pack()
	s.remember("/huge", huge, "")
	if s.shots[0].root != "/huge" {
		t.Error("目前這份再大也要留著")
	}
	s.remember("/small", (&scan.Dir{}).Pack(), "")
	if len(s.shots) != 1 {
		t.Errorf("換到別處後，太大的要放掉：%d", len(s.shots))
	}
	for i := range 40 {
		s.remember(fmt.Sprint("/s", i), (&scan.Dir{}).Pack(), "")
	}
	if len(s.shots) != shelfCount {
		t.Errorf("份數 %d", len(s.shots))
	}
}

// 常切回去的資料夾不能因為掃得早就先被丟掉。
// 切回去時先用當時的答案顯示，背景重掃才更新；真的要整理時一定重新判斷。
func Test記住能不能整理(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "甲")
	put(t, filepath.Join(d, "a.txt"), "1")
	scanIt := func() any { return decode(t, call(s, "POST", "/api/scan", map[string]string{"path": d}, nil))["guard"] }
	cached := func(p string) any {
		return decode(t, call(s, "GET", "/api/map?cached=1&path="+url.QueryEscape(p), nil, nil))["guard"]
	}
	if scanIt() != "" {
		t.Fatal("一般資料夾應該可以整理")
	}
	put(t, filepath.Join(d, "package.json"), "{}")
	put(t, filepath.Join(d, "子/b.txt"), "1")
	if w := call(s, "POST", "/api/plan", map[string]any{"path": d}, nil); w.Code != 403 {
		t.Errorf("變成程式專案之後不能整理：%d %s", w.Code, w.Body)
	}
	if why := cached(d); why != "" {
		t.Errorf("切回去要用當時的答案：%v", why)
	}
	if why := scanIt(); why == "" || cached(d) != why || cached(filepath.Join(d, "子")) != why {
		t.Errorf("重掃之後要更新：%v", why)
	}
}

func Test最近看過的留著(t *testing.T) {
	s, home := start(t)
	at := func(i int) string { return filepath.Join(home, fmt.Sprint("r", i)) }
	first := at(0)
	s.remember(first, (&scan.Dir{}).Pack(), "")
	for i := 1; i < 3*shelfCount; i++ {
		s.remember(at(i), (&scan.Dir{}).Pack(), "")
		for _, x := range s.shots { // 把時間往前推，不靠時鐘的精細度
			x.used = x.used.Add(-time.Second)
		}
		if d, _, _ := s.recall(first); d == nil {
			t.Fatalf("看到第 %d 個時，一直在用的那份不見了", i)
		}
	}
	if len(s.shots) != shelfCount {
		t.Errorf("記住 %d 份", len(s.shots))
	}
}

// 套件內部和沒權限的資料夾，記住的結果裡沒有內容。不能當成空資料夾拿來顯示。
func Test沒有內容的不拿來顯示(t *testing.T) {
	s, home := start(t)
	put(t, filepath.Join(home, "甲/X.app/Contents/bin"), "1")
	call(s, "POST", "/api/scan", map[string]string{"path": filepath.Join(home, "甲")}, nil)
	at := url.QueryEscape(filepath.Join(home, "甲/X.app"))
	if m := decode(t, call(s, "GET", "/api/map?cached=1&path="+at, nil, nil)); m["tiles"] != nil {
		t.Errorf("套件：%v", m)
	}
	if m := decode(t, call(s, "GET", "/api/map?path="+at, nil, nil)); len(m["tiles"].([]any)) != 1 {
		t.Errorf("走進套件要看得到內容：%v", m)
	}
	s.remember(home, (&scan.Dir{Name: "x", Dirs: []*scan.Dir{{Name: "鎖住", Denied: true}}}).Pack(), "")
	if d, _, known := s.recall(filepath.Join(home, "鎖住")); d != nil || !known {
		t.Errorf("沒權限的：%+v %v", d, known)
	}
}
