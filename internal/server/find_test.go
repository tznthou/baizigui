package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type findOut struct {
	ID   string
	Hits []struct {
		ID             int
		Rel, Kind      string
		Dir, Pkg, View bool
	}
	Total int64
}

func seek(t *testing.T, s *Server, path, q string) (int, findOut) {
	t.Helper()
	r := call(s, "GET", "/api/find?path="+url.QueryEscape(path)+"&q="+url.QueryEscape(q), nil, nil)
	var o findOut
	_ = json.Unmarshal(r.Body.Bytes(), &o)
	return r.Code, o
}

func TestFindOpen(t *testing.T) {
	s, home := start(t)
	var opened, shown []string
	s.launch = func(p string) error { opened = append(opened, p); return nil }
	s.reveal = func(p string) error { shown = append(shown, p); return nil }
	d := filepath.Join(home, "Downloads")
	for _, n := range []string{"目標.pdf", "目標.exe", "裡面/目標.jpg", "目標資料夾/x.txt"} {
		p := filepath.Join(d, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, o := seek(t, s, d, "目標")
	if code != 200 || o.Total != 4 {
		t.Fatalf("%d %+v", code, o)
	}
	open := func(id string, n int) int {
		return call(s, "POST", "/api/open", map[string]any{"find": id, "id": n}, nil).Code
	}
	at := map[string]int{}
	for _, h := range o.Hits {
		at[filepath.ToSlash(h.Rel)] = h.ID
		if want := strings.HasSuffix(h.Rel, ".pdf") || strings.HasSuffix(h.Rel, ".jpg"); h.View != want {
			t.Errorf("%s 能不能直接打開：%v", h.Rel, h.View)
		}
		if c := open(o.ID, h.ID); c != 200 {
			t.Errorf("%s 打不開：%d", h.Rel, c)
		}
	}
	if len(opened) != 2 || len(shown) != 2 {
		t.Errorf("執行檔和資料夾只能顯示位置。打開 %v，顯示 %v", opened, shown)
	}
	for _, bad := range []struct {
		id string
		n  int
	}{{o.ID, -1}, {o.ID, 4}, {"亂猜", 0}} {
		if c := open(bad.id, bad.n); c != http.StatusConflict {
			t.Errorf("%v 應該擋下，得到 %d", bad, c)
		}
	}

	// 找到之後被換掉
	opened, shown = nil, nil
	if err := os.Remove(filepath.Join(d, "目標.exe")); err != nil {
		t.Fatal(err)
	}
	if c := open(o.ID, at["目標.exe"]); c != http.StatusBadRequest {
		t.Errorf("檔案不見了要說，得到 %d", c)
	}
	if runtime.GOOS != "windows" {
		out := t.TempDir()
		if err := os.WriteFile(filepath.Join(out, "目標.jpg"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(d, "裡面")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(out, filepath.Join(d, "裡面")); err != nil {
			t.Fatal(err)
		}
		if c := open(o.ID, at["裡面/目標.jpg"]); c != http.StatusBadRequest {
			t.Errorf("路上的資料夾被換成捷徑要擋，得到 %d", c)
		}
		if err := os.Remove(filepath.Join(d, "目標.pdf")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(out, "目標.jpg"), filepath.Join(d, "目標.pdf")); err != nil {
			t.Fatal(err)
		}
		if c := open(o.ID, at["目標.pdf"]); c != 200 || len(opened) != 0 || len(shown) != 1 {
			t.Errorf("檔案被換成捷徑，只能顯示位置：%d 打開 %v 顯示 %v", c, opened, shown)
		}
	}

	// 只留最近幾次
	for i := range findKeep {
		seek(t, s, d, "目標"+strings.Repeat(" ", i))
	}
	if c := open(o.ID, 0); c != http.StatusConflict {
		t.Errorf("太舊的結果應該過期，得到 %d", c)
	}
	if len(s.finds) != findKeep {
		t.Errorf("留了 %d 份", len(s.finds))
	}
}

func TestFindQueues(t *testing.T) {
	s, home := start(t)
	put(t, filepath.Join(home, "目標.txt"), "x")
	for range cap(s.seeking) {
		s.seeking <- struct{}{}
	}
	ctx, stop := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer stop()
	u := "/api/find?q=" + url.QueryEscape("目標") + "&path=" + url.QueryEscape(home)
	if b := call(s, "GET", u, nil, func(r *http.Request) { *r = *r.WithContext(ctx) }).Body.String(); b != "" {
		t.Error("前面的還沒找完就插隊：" + b)
	}
	<-s.seeking
	for range 2 * cap(s.seeking) { // 做完要把位置讓出來
		if _, o := seek(t, s, home, "目標"); o.Total != 1 {
			t.Fatal("有空位了卻找不到")
		}
	}
}

func TestFindRefuses(t *testing.T) {
	s, home := start(t)
	for name, c := range map[string]struct {
		path, q string
		want    int
	}{
		"相對路徑":   {"Downloads", "x", 400},
		"不見的資料夾": {filepath.Join(home, "沒有"), "x", 400},
		"太長":     {home, strings.Repeat("字", findQuery+1), 400},
		"剛好":     {home, strings.Repeat("字", findQuery), 200},
		"空白":     {home, "  ", 200},
	} {
		if code, _ := seek(t, s, c.path, c.q); code != c.want {
			t.Errorf("%s：%d，應該是 %d", name, code, c.want)
		}
	}
	u := "/api/find?q=x&path=" + url.QueryEscape(home)
	for name, edit := range map[string]func(*http.Request){
		"沒有通行碼": func(r *http.Request) { r.Header.Del("X-Baizi-Token") },
		"別的網站":  func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") },
		"別的主機":  func(r *http.Request) { r.Host = "evil.example" },
	} {
		if c := call(s, "GET", u, nil, edit).Code; c != 401 && c != 403 {
			t.Errorf("%s應該擋下，得到 %d", name, c)
		}
	}
	if files, _ := filepath.Glob(filepath.Join(s.opt.DataDir, "*")); len(files) > 1 { // 只有 history 資料夾
		t.Error("搜尋不該在磁碟留下東西：" + fmt.Sprint(files))
	}
}
