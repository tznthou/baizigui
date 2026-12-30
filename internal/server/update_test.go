package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func Test只認自己的下載頁(t *testing.T) {
	to := ""
	hits := 0
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		got = r
		if to != "" {
			w.Header().Set("Location", to)
			w.WriteHeader(http.StatusFound)
		}
	}))
	defer srv.Close()
	for in, want := range map[string]string{
		releases + "tag/v0.7.0":                                 "0.7.0",
		releases + "tag/v10.20.30":                              "10.20.30",
		releases + "tag/v0.7.0?x":                               "",
		releases + "tag/v0.7":                                   "",
		releases + "tag/v99999.0.0":                             "",
		releases + "tag/v0.7.0-beta":                            "",
		"https://evil.example/tznthou/baizigui/releases/tag/v9": "",
		"https://github.com/evil/baizigui/releases/tag/v9.9.9":  "",
		srv.URL + "/再轉一次":                                       "",
		"":                                                      "",
	} {
		to, hits = in, 0
		v, err := askLatest(context.Background(), srv.URL)
		if v != want || (err == nil) != (want != "") {
			t.Errorf("%q：%q %v", in, v, err)
		}
		if hits != 1 {
			t.Errorf("%q：不能跟著轉過去，問了 %d 次", in, hits)
		}
	}
	if got.Method != http.MethodHead || got.URL.RawQuery != "" || got.Header.Get("Cookie") != "" || strings.Contains(got.UserAgent(), "百子") {
		t.Errorf("只問，不帶任何資料：%s %s %v", got.Method, got.URL, got.Header)
	}
	srv.Close()
	if _, err := askLatest(context.Background(), srv.URL); err == nil {
		t.Error("連不上要回報")
	}
}

// 問新版時會再開一個自己，在測試裡「自己」就是這支測試程式。
func TestMain(m *testing.M) {
	if a := os.Getenv("BAIZI_FAKE_LATEST"); a != "" && len(os.Args) == 2 && os.Args[1] == "-latest" {
		if a == "卡住" {
			time.Sleep(time.Minute)
		}
		if a == "失敗" {
			os.Exit(1)
		}
		fmt.Println(a)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func Test另開程式去問(t *testing.T) {
	for a, want := range map[string]string{"0.8.0": "0.8.0", "失敗": "", "v0.8.0": "", "0.8.0 x": "", "0.8.0\n0.9.0": "", "<img src=x>": ""} {
		t.Setenv("BAIZI_FAKE_LATEST", a)
		if v, err := askApart(context.Background()); v != want || (err == nil) != (want != "") {
			t.Errorf("%q：%q %v", a, v, err)
		}
	}
	t.Setenv("BAIZI_FAKE_LATEST", "卡住")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	begin := time.Now()
	if _, err := askApart(ctx); err == nil || time.Since(begin) > 5*time.Second {
		t.Errorf("要跟著取消：%v，等了 %v", err, time.Since(begin))
	}
}

func Test比版號(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.7.0", "0.6.9", true}, {"0.10.0", "0.9.0", true}, {"1.0.0", "0.99.99", true}, {"0.7.1", "0.7.0", true},
		{"0.7.0", "0.7.0", false}, {"0.6.0", "0.7.0", false}, {"0.6.9", "0.7.0", false}, {"", "0.7.0", false}, {"0.8", "0.7.0", false}, {"x.y.z", "0.7.0", false}, {"0.8.0", "t", false}} {
		if newer(c.a, c.b) != c.want {
			t.Errorf("%q 比 %q 新：應該是 %v", c.a, c.b, c.want)
		}
	}
}

func Test提醒新版(t *testing.T) {
	s, _ := start(t)
	s.opt.Version = "0.7.0"
	n, answer := 0, "0.8.0"
	auto := map[string]any{} // 畫面打開時自己來問
	var broken error
	s.latest = func(context.Context) (string, error) {
		n++
		return answer, broken
	}
	ask := func(body map[string]any) map[string]any { return decode(t, call(s, "POST", "/api/update", body, nil)) }
	again := func() { s.asked = false } // 就像重新打開程式
	is := func(m map[string]any, latest string, newer, tell bool) {
		t.Helper()
		if m["latest"] != latest || m["newer"] != newer || m["tell"] != tell {
			t.Errorf("%v，應該是 %s %v %v", m, latest, newer, tell)
		}
	}
	is(ask(auto), "0.8.0", true, true)
	again()
	is(ask(auto), "0.8.0", true, true)
	if n != 1 {
		t.Error("一天只問一次，問了", n)
	}
	if c := loadConfig(filepath.Join(s.opt.DataDir, "config.json")); c.Latest != "0.8.0" || time.Since(c.AskedAt) > time.Minute {
		t.Error("要記下來，下次打開才知道今天問過了", c)
	}
	for _, at := range []time.Time{time.Now().Add(-25 * time.Hour), time.Now().Add(time.Hour)} { // 過了一天，或電腦的時間往回調過
		again()
		s.cfg.AskedAt = at
		n = 0
		if ask(auto); n != 1 {
			t.Error("該再問一次", at, n)
		}
	}
	// 不再提醒這一版，出了更新的還是要說
	is(ask(map[string]any{"skip": "9.9.9"}), "0.8.0", true, true)
	if s.cfg.Skip != "" {
		t.Error("不是現在這個新版，不能先記成跳過", s.cfg.Skip)
	}
	is(ask(map[string]any{"skip": "0.8.0"}), "0.8.0", true, false)
	answer = "0.9.0"
	is(ask(map[string]any{"now": true}), "0.9.0", true, true)
	// 關掉提醒就不主動連出去，自己按還是可以問
	call(s, "POST", "/api/settings", map[string]any{"provider": "openai", "noNews": true}, nil)
	again()
	s.cfg.AskedAt, n = time.Time{}, 0
	is(ask(auto), "0.9.0", true, false)
	if n != 0 {
		t.Error("關掉了還去問")
	}
	answer = "0.7.0"
	is(ask(map[string]any{"now": true}), "0.7.0", false, false)
	call(s, "POST", "/api/settings", map[string]any{"provider": "openai"}, nil)
	if s.publicConfig()["noNews"] != false {
		t.Error("打開提醒")
	}
	// 沒網路：自動問的不吵，自己按的要說；原本知道的不能丟
	again()
	broken, n, s.cfg.AskedAt, s.cfg.Latest, s.cfg.Skip = errors.New("斷線"), 0, time.Time{}, "0.8.0", ""
	is(ask(auto), "0.8.0", true, true)
	ask(auto)
	if n != 1 {
		t.Error("沒連上不要一直重試", n)
	}
	if w := call(s, "POST", "/api/update", map[string]any{"now": true}, nil); w.Code != 502 || strings.Contains(w.Body.String(), "斷線") {
		t.Error("自己按的要說問不到", w.Code, w.Body)
	}
	if !s.cfg.AskedAt.IsZero() {
		t.Error("沒問到就不能算今天問過")
	}
}

func Test同時問只連一次(t *testing.T) {
	s, _ := start(t)
	n := 0
	s.latest = func(context.Context) (string, error) {
		n++
		time.Sleep(20 * time.Millisecond)
		return "0.8.0", nil
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { call(s, "POST", "/api/update", map[string]any{}, nil) })
	}
	wg.Wait()
	if n != 1 {
		t.Error("問了", n)
	}
}

func Test從提案打開檔案(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "d")
	for _, n := range []string{"a.PDF", "b.jpg", "c.exe", "d.command", "e.html", "沒有副檔名", "gone.pdf", "link.pdf", "dir.pdf"} {
		put(t, filepath.Join(d, n), n)
	}
	var opened, shown []string
	var broken error
	s.launch = func(p string) error { opened = append(opened, p); return broken }
	s.reveal = func(p string) error { shown = append(shown, p); return broken }
	p := decode(t, call(s, "POST", "/api/plan", map[string]any{"path": d}, nil))["plan"].(map[string]any)
	ids := map[string]any{}
	for _, x := range p["items"].([]any) {
		it := x.(map[string]any)
		ids[it["name"].(string)] = it["id"]
		if v, _ := it["view"].(bool); v != strings.Contains("a.PDF b.jpg gone.pdf link.pdf dir.pdf", it["name"].(string)) {
			t.Error("能不能打開", it["name"], v)
		}
	}
	open := func(plan, id any) int {
		return call(s, "POST", "/api/open", map[string]any{"plan": plan, "id": id}, nil).Code
	}
	for n, id := range ids {
		if strings.Contains(n, "gone") || strings.Contains(n, "link") || strings.Contains(n, "dir") {
			continue
		}
		opened, shown = nil, nil
		if c := open(p["id"], id); c != 200 {
			t.Error(n, c)
		}
		got, other := opened, shown
		if n != "a.PDF" && n != "b.jpg" {
			got, other = shown, opened
		}
		if len(got) != 1 || got[0] != filepath.Join(d, n) || len(other) != 0 {
			t.Errorf("%s：打開 %v，顯示 %v", n, opened, shown)
		}
	}
	// 提案之後不見了、換成捷徑或資料夾，都不打開
	opened, shown = nil, nil
	for _, n := range []string{"gone.pdf", "link.pdf", "dir.pdf"} {
		if err := os.Remove(filepath.Join(d, n)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(d, "dir.pdf"), 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"gone.pdf", "dir.pdf"}
	if err := os.Symlink(filepath.Join(d, "c.exe"), filepath.Join(d, "link.pdf")); err == nil { // Windows 不一定准建捷徑
		names = append(names, "link.pdf")
	}
	for _, n := range names {
		if c := open(p["id"], ids[n]); c != 400 {
			t.Error(n, c)
		}
	}
	if c := open("別的", ids["a.PDF"]); c != 409 {
		t.Error("別份提案", c)
	}
	if c := open(p["id"], 999); c != 409 {
		t.Error("沒有這個編號", c)
	}
	if opened != nil || shown != nil {
		t.Error("不該打開", opened, shown)
	}
	if w := call(s, "POST", "/api/open", map[string]any{"plan": p["id"], "id": ids["a.PDF"], "path": "/etc/passwd"}, func(r *http.Request) { r.Header.Del("X-Baizi-Token") }); w.Code != 401 || opened != nil {
		t.Error("沒有通行碼不能打開", w.Code)
	}
	broken = errors.New("exit 1")
	if w := call(s, "POST", "/api/open", map[string]any{"plan": p["id"], "id": ids["a.PDF"]}, nil); w.Code != 500 || strings.Contains(w.Body.String(), "exit") {
		t.Error("打不開要說人話", w.Code, w.Body)
	}
}
