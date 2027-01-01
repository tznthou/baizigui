package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"baizigui/internal/ai"
	"baizigui/internal/fsx"
	"baizigui/internal/mover"
	"baizigui/internal/plan"
)

const host = "127.0.0.1:4321"

func start(t *testing.T) (*Server, string) {
	t.Helper()
	home, err := fsx.Resolve(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// macOS 的暫存目錄在 /private 底下，會被當成系統資料夾；測試改用使用者的快取目錄。
	if strings.HasPrefix(home, "/private") || strings.HasPrefix(home, "/var") {
		c, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		if home, err = os.MkdirTemp(c, "baizigui-test-"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(home) })
	}
	s, err := New(Options{DataDir: t.TempDir(), Home: home, Port: 4321, Token: "tok", Version: "t"})
	if err != nil {
		t.Fatal(err)
	}
	return s, home
}

func call(s *Server, method, path string, body any, edit func(*http.Request)) *httptest.ResponseRecorder {
	var b bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&b).Encode(body)
	}
	r := httptest.NewRequest(method, "http://"+host+path, &b)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Baizi-Token", "tok")
	if edit != nil {
		edit(r)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return m
}

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func Test擋掉外來的要求(t *testing.T) {
	s, _ := start(t)
	for name, c := range map[string]struct {
		edit func(*http.Request)
		code int
	}{
		"正常":        {nil, 200},
		"別的主機名":     {func(r *http.Request) { r.Host = "evil.com" }, 403},
		"localhost": {func(r *http.Request) { r.Host = "localhost:4321" }, 403},
		"別的來源":      {func(r *http.Request) { r.Header.Set("Origin", "https://evil.com") }, 403},
		"null 來源":   {func(r *http.Request) { r.Header.Set("Origin", "null") }, 403},
		"沒有通行碼":     {func(r *http.Request) { r.Header.Del("X-Baizi-Token") }, 401},
		"錯的通行碼":     {func(r *http.Request) { r.Header.Set("X-Baizi-Token", "no") }, 401},
		"通行碼放在 cookie": {func(r *http.Request) {
			r.Header.Del("X-Baizi-Token")
			r.AddCookie(&http.Cookie{Name: "baizi_4321", Value: "tok"})
		}, 401},
	} {
		if w := call(s, "GET", "/api/state", nil, c.edit); w.Code != c.code {
			t.Errorf("%s：%d，應該是 %d", name, w.Code, c.code)
		}
	}
	form := func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }
	if w := call(s, "POST", "/api/scan", map[string]string{"path": "/"}, form); w.Code != 415 {
		t.Errorf("表單格式：%d", w.Code)
	}
}

func Test入場券只能用一次(t *testing.T) {
	s, _ := start(t)
	enter := func(code string) *httptest.ResponseRecorder {
		return call(s, "POST", "/api/enter", map[string]string{"code": code}, func(r *http.Request) { r.Header.Del("X-Baizi-Token") })
	}
	code, ok := strings.CutPrefix(s.EntryURL(), "http://"+host+"/#c=")
	if !ok {
		t.Fatal("入場券要放在 # 後面")
	}
	// 同時搶同一張，只能有一個成功。
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if w := enter(code); w.Code == 200 {
				won.Add(1)
				if decode(t, w)["token"] != "tok" || w.Header().Get("Set-Cookie") != "" {
					t.Errorf("%s %v", w.Body, w.Header())
				}
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Errorf("成功 %d 次", won.Load())
	}
	s.EntryURL()
	for k := range s.codes {
		s.codes[k] = time.Now().Add(-time.Second)
		if w := enter(k); w.Code != 401 {
			t.Errorf("過期的：%d", w.Code)
		}
	}
	if w := enter(""); w.Code != 401 {
		t.Errorf("空的：%d", w.Code)
	}
}

func Test只有畫面檔案不用通行碼(t *testing.T) {
	s, _ := start(t)
	no := func(r *http.Request) { r.Header.Del("X-Baizi-Token") }
	for _, p := range []string{"/", "/app.js", "/flow.js", "/app.css"} {
		w := call(s, "GET", p, nil, no)
		if w.Code != 200 || strings.Contains(w.Body.String(), "tok\"") || strings.Contains(w.Body.String(), s.opt.Home) {
			t.Errorf("%s：%d", p, w.Code)
		}
	}
	for _, p := range []string{"/api/ping", "/api/history", "/api/alive", "//api/state", "/x/../api/state", "/api%2Fstate", "/%61pi/state", "/api/enter/../state"} {
		if w := call(s, "GET", p, nil, no); w.Code == 200 {
			t.Errorf("%s 沒有通行碼卻通過了", p)
		}
	}
}

func Test長連線有上限(t *testing.T) {
	s, _ := start(t)
	s.viewers.Store(maxAlive)
	if w := call(s, "GET", "/api/alive", nil, nil); w.Code != 204 || s.viewers.Load() != maxAlive {
		t.Errorf("%d，計數 %d", w.Code, s.viewers.Load())
	}
}

func Test太大的圖不解碼(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.png")
	for _, c := range []struct {
		img  image.Image
		want bool
	}{
		{image.NewGray(image.Rect(0, 0, 5000, 5000)), true},
		{image.NewNRGBA(image.Rect(0, 0, 5000, 5000)), false},
		{image.NewNRGBA64(image.Rect(0, 0, 2000, 2000)), true},
		{image.NewNRGBA64(image.Rect(0, 0, 3000, 3000)), false},
	} {
		var b bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, c.img); err != nil {
			t.Fatal(err)
		}
		put(t, p, b.String())
		if _, err := decodePicture(p, thumbSide, maxDecode); (err == nil) != c.want {
			t.Errorf("%T %v：%v", c.img, c.img.Bounds(), err)
		}
	}
}

func Test掃描提案套用復原(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "Downloads")
	for _, n := range []string{"a.txt", "b.txt", "照片 1.png", "照片 2.png"} {
		put(t, filepath.Join(d, n), n)
	}
	m := decode(t, call(s, "POST", "/api/scan", map[string]string{"path": "~/Downloads"}, nil))
	if m["loose"] != 4.0 || m["guard"] != "" || m["path"] != d {
		t.Fatalf("%v", m)
	}
	p := decode(t, call(s, "POST", "/api/plan", map[string]any{"path": d}, nil))["plan"].(map[string]any)
	var moves []map[string]any
	for _, x := range p["items"].([]any) {
		it := x.(map[string]any)
		moves = append(moves, map[string]any{"id": it["id"], "drawer": it["drawer"]})
	}
	body := map[string]any{"plan": p["id"], "moves": moves}
	r := decode(t, call(s, "POST", "/api/apply", body, nil))
	if r["moved"] != 4.0 || r["drawers"] != 2.0 {
		t.Fatalf("%v", r)
	}
	if w := call(s, "POST", "/api/apply", body, nil); w.Code != 409 {
		t.Errorf("同一份提案套用兩次：%d", w.Code)
	}
	u := decode(t, call(s, "POST", "/api/undo", map[string]any{"batch": r["batch"]}, nil))
	if u["moved"] != 4.0 {
		t.Fatalf("%v", u)
	}
	if _, err := os.Stat(filepath.Join(d, "a.txt")); err != nil {
		t.Error(err)
	}
}

func Test不能整理的地方(t *testing.T) {
	s, home := start(t)
	lib, sys := "Library", []string{"/", "/usr"}
	if runtime.GOOS == "windows" {
		lib, sys = "AppData", []string{`C:\`, `C:\Windows`, `c:\windows\system32`, `C:\PROGRA~1`, `"C:\Windows"`, `\\?\C:\Windows`, "C:"}
	}
	put(t, filepath.Join(home, lib, "x.txt"), "1")
	put(t, filepath.Join(home, "code/go.mod"), "1")
	if err := os.Symlink(filepath.Join(home, lib), filepath.Join(home, "捷徑")); err != nil {
		t.Fatal(err)
	}
	for _, p := range append(sys, filepath.Join(home, lib), filepath.Join(home, "code"), filepath.Join(home, "捷徑")) {
		for _, api := range []string{"/api/plan", "/api/clean"} {
			if w := call(s, "POST", api, map[string]any{"path": p}, nil); w.Code != 403 {
				t.Errorf("%s %s：%d", api, p, w.Code)
			}
		}
	}
	for _, p := range []string{"", "Downloads", filepath.Join(home, "沒有"), filepath.Join(home, "code/go.mod")} {
		if w := call(s, "POST", "/api/scan", map[string]any{"path": p}, nil); w.Code != 400 {
			t.Errorf("%q：%d", p, w.Code)
		}
	}
}

func Test地圖不能走出掃描範圍(t *testing.T) {
	s, home := start(t)
	put(t, filepath.Join(home, "a/b/c/d.txt"), "1")
	put(t, filepath.Join(home, "z/x.txt"), "1")
	if w := call(s, "GET", "/api/map?path="+url.QueryEscape(home), nil, nil); w.Code != 409 {
		t.Errorf("還沒掃描：%d", w.Code)
	}
	call(s, "POST", "/api/scan", map[string]string{"path": filepath.Join(home, "a")}, nil)
	if m := decode(t, call(s, "GET", "/api/map?path="+url.QueryEscape(filepath.Join(home, "a/b/c")), nil, nil)); m["loose"] != 1.0 {
		t.Errorf("省略過的資料夾應該重新掃：%v", m)
	}
	for _, p := range []string{home, filepath.Join(home, "z"), filepath.Dir(home)} {
		if w := call(s, "GET", "/api/map?path="+url.QueryEscape(p), nil, nil); w.Code != 400 {
			t.Errorf("%s：%d", p, w.Code)
		}
	}
}

func Test一次儲存好幾個服務(t *testing.T) {
	s, _ := start(t)
	set := func(others ...map[string]any) int {
		return call(s, "POST", "/api/settings", map[string]any{"provider": "deepseek", "model": "d", "key": "k1", "others": others}, nil).Code
	}
	if c := set(map[string]any{"provider": "openai", "model": "o", "key": "k2"}, map[string]any{"provider": "gemini", "baseURL": "http://evil.com"}); c != 400 {
		t.Fatalf("有一個不合格就該整批擋下：%d", c)
	}
	if s.cfg.Profiles[ai.OpenAI].Key != "" || s.cfg.Provider == "deepseek" {
		t.Error("擋下時不該只存一半")
	}
	if c := set(map[string]any{"provider": "openai", "model": "o", "key": "k2"}); c != 200 {
		t.Fatal(c)
	}
	if s.cfg.Provider != "deepseek" || s.cfg.Profiles["deepseek"].Key != "k1" || s.cfg.Profiles[ai.OpenAI].Key != "k2" {
		t.Errorf("%+v", s.cfg)
	}
}

// 畫面估費用和提醒上限都用這幾個數字，少一個就會算成 NaN。
func Test畫面拿得到上限(t *testing.T) {
	s, _ := start(t)
	got := decode(t, call(s, "GET", "/api/state", nil, nil))["limits"]
	want := map[string]any{"items": float64(plan.MaxItems), "peek": float64(maxPeek), "chunk": float64(ai.Chunk), "readChunk": float64(ai.ReadChunk)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v，應該是 %v", got, want)
	}
}

func Test金鑰不外洩也不會送到新網址(t *testing.T) {
	s, _ := start(t)
	set := func(m map[string]any) *httptest.ResponseRecorder { return call(s, "POST", "/api/settings", m, nil) }
	w := set(map[string]any{"provider": "openai", "model": "m", "key": "sk-secret"})
	if w.Code != 200 || strings.Contains(w.Body.String(), "sk-secret") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if strings.Contains(call(s, "GET", "/api/state", nil, nil).Body.String(), "sk-secret") {
		t.Error("state 洩漏金鑰")
	}
	fi, err := os.Stat(filepath.Join(s.opt.DataDir, "config.json"))
	if err != nil || fi.Mode().Perm() != 0o600 && runtime.GOOS != "windows" { // Windows 靠資料夾的存取控制
		t.Errorf("設定檔權限 %v %v", fi, err)
	}
	set(map[string]any{"provider": "openai", "model": "m2"})
	if s.cfg.Profiles[ai.OpenAI].Key != "sk-secret" {
		t.Error("只改型號不該弄丟金鑰")
	}
	if w := set(map[string]any{"provider": "openai", "baseURL": "http://evil.com", "model": "m"}); w.Code != 400 {
		t.Errorf("明文網址：%d", w.Code)
	}
	set(map[string]any{"provider": "openai", "baseURL": "https://evil.com", "model": "m"})
	if s.cfg.Profiles[ai.OpenAI].Key != "" {
		t.Error("換了網址，舊金鑰應該作廢")
	}
	set(map[string]any{"provider": "anthropic", "key": "k1"})
	set(map[string]any{"provider": "anthropic", "clearKey": true})
	if s.cfg.Profiles[ai.Anthropic].Key != "" {
		t.Error("金鑰沒有刪掉")
	}
	if w := set(map[string]any{"provider": "駭客"}); w.Code != 400 {
		t.Errorf("不認得的服務：%d", w.Code)
	}
	if got := loadConfig(filepath.Join(s.opt.DataDir, "config.json")); got.Provider != ai.Anthropic {
		t.Errorf("重新載入：%+v", got)
	}
}

func TestAI失敗時仍有提案(t *testing.T) {
	s, home := start(t)
	put(t, filepath.Join(home, "d/a.txt"), "1")
	put(t, filepath.Join(home, "d/b.txt"), "1")
	s.cfg.Provider = ai.OpenAI // 沒有金鑰
	m := decode(t, call(s, "POST", "/api/plan", map[string]any{"path": filepath.Join(home, "d"), "useAI": true, "preference": "照年份"}, nil))
	if m["aiError"] == nil || len(m["plan"].(map[string]any)["items"].([]any)) != 2 {
		t.Fatalf("%v", m)
	}
	if s.cfg.Preference != "照年份" {
		t.Error("沒記住整理偏好")
	}
}

func Test壞掉的設定檔會留備份(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	put(t, p, "{壞")
	if c := loadConfig(p); c.Provider != ai.Anthropic || c.Profiles == nil {
		t.Errorf("%+v", c)
	}
	if _, err := os.Stat(p + ".broken"); err != nil {
		t.Error(err)
	}
}

func Test閒置判斷(t *testing.T) {
	s, _ := start(t)
	s.last.Store(time.Now().Add(-time.Hour).UnixNano())
	if s.Idle() < 59*time.Minute {
		t.Error("應該算閒置")
	}
	s.viewers.Add(1)
	if s.Idle() != 0 {
		t.Error("有人在看就不算閒置")
	}
	s.viewers.Add(-1)
	call(s, "GET", "/api/ping", nil, nil)
	if s.Idle() > time.Minute {
		t.Error("有動作就該重新計時")
	}
}

func Test一次只做一件重工作(t *testing.T) {
	s, home := start(t)
	s.heavy.Lock()
	defer s.heavy.Unlock()
	if w := call(s, "POST", "/api/scan", map[string]string{"path": home}, nil); w.Code != 409 {
		t.Errorf("%d", w.Code)
	}
	if w := call(s, "POST", "/api/quit", map[string]string{}, nil); w.Code != 409 {
		t.Errorf("工作中不該結束：%d", w.Code)
	}
}

func Test取消後馬上開始不會被拒絕(t *testing.T) {
	s, home := start(t)
	s.heavy.Lock()
	time.AfterFunc(100*time.Millisecond, s.heavy.Unlock)
	if w := call(s, "POST", "/api/scan", map[string]string{"path": home}, nil); w.Code != 200 {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func Test縮圖(t *testing.T) {
	d := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 1000, 500))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(d, "a.png"), b.String())
	out, err := decodePicture(filepath.Join(d, "a.png"), thumbSide, maxDecode)
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || c.Width != thumbSide || c.Height != thumbSide/2 {
		t.Errorf("%+v %v", c, err)
	}
	put(t, filepath.Join(d, "bad.png"), "不是圖")
	if _, err := decodePicture(filepath.Join(d, "bad.png"), thumbSide, maxDecode); err == nil {
		t.Error("壞圖應該失敗")
	}
	if runtime.GOOS == "windows" {
		return // Quick Look 只有 Mac 有
	}
	tool := filepath.Join(d, "ql")
	put(t, tool, "#!/bin/sh\n# -t -s 240 -o DIR FILE\nprintf PNG > \"$5/x.png\"\n")
	if err := os.Chmod(tool, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := quickLook(context.Background(), tool, "x", 240); err != nil || string(got) != "PNG" {
		t.Errorf("%s %v", got, err)
	}
}

// watch 讀一次進度，回傳每個檔案去了哪一格。
func watch(t *testing.T, s *Server, job string, after int) (map[string]any, map[string]string) {
	t.Helper()
	m := decode(t, call(s, "GET", fmt.Sprintf("/api/progress?job=%s&after=%d", job, after), nil, nil))
	got := map[string]string{}
	if f, ok := m["flow"].([]any); ok {
		for _, x := range f {
			e := x.(map[string]any)
			got[e["n"].(string)] = e["d"].(string)
		}
	}
	return m, got
}

func Test畫面知道每個檔案去了哪(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "Downloads")
	for _, n := range []string{"a.txt", "b.txt", "c.txt", "照片 1.png", "照片 2.png"} {
		put(t, filepath.Join(d, n), n)
	}
	as := func(job string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("X-Baizi-Job", job) }
	}
	p := decode(t, call(s, "POST", "/api/plan", map[string]any{"path": d}, as("j1")))["plan"].(map[string]any)
	if m, got := watch(t, s, "別人", 0); m["phase"] != "" || len(got) != 0 {
		t.Errorf("別的分頁看到了不屬於它的進度：%v", m)
	}
	want := map[string]string{}
	var moves []map[string]any
	for _, x := range p["items"].([]any) {
		it := x.(map[string]any)
		want[it["name"].(string)] = it["drawer"].(string)
		moves = append(moves, map[string]any{"id": it["id"], "drawer": it["drawer"]})
	}
	m, got := watch(t, s, "j1", 0)
	if m["done"] != true || !reflect.DeepEqual(got, want) || m["kinds"].(map[string]any)["image"] != 2.0 {
		t.Errorf("提案：%v，應該是 %v", m, want)
	}
	if m, _ := watch(t, s, "j1", 0); m["phase"] != "" {
		t.Error("讀完最後一次應該放掉")
	}

	// 只回報真的搬了的檔案
	if err := os.Remove(filepath.Join(d, "b.txt")); err != nil {
		t.Fatal(err)
	}
	delete(want, "b.txt")
	r := decode(t, call(s, "POST", "/api/apply", map[string]any{"plan": p["id"], "moves": moves}, as("j2")))
	if _, got := watch(t, s, "j2", 0); r["moved"] != 4.0 || !reflect.DeepEqual(got, want) {
		t.Errorf("套用：%v，應該是 %v", got, want)
	}
	call(s, "POST", "/api/undo", map[string]any{"batch": r["batch"]}, as("j3"))
	if _, got := watch(t, s, "j3", 1); len(got) != 3 {
		t.Errorf("只該拿到第 1 筆之後的：%v", got)
	}
	call(s, "POST", "/api/undo", map[string]any{"batch": r["batch"]}, as("j4"))
	if _, got := watch(t, s, "j4", 0); len(got) != 0 {
		t.Errorf("沒有搬動就不該有動畫：%v", got)
	}
	for _, q := range []string{"-5", "99999999999999999999", "x", "999"} {
		if w := call(s, "GET", "/api/progress?job=&after="+q, nil, nil); w.Code != 200 {
			t.Errorf("after=%s：%d", q, w.Code)
		}
	}
}

func TestAI分到哪畫面就看到哪(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "d")
	for i := range 200 {
		put(t, filepath.Join(d, fmt.Sprintf("檔案 %03d.txt", i)), fmt.Sprint(i))
	}
	calls := 0
	hold := make(chan bool)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls++; calls == 2 {
			<-hold // 第二批還沒回來
		}
		var b struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&b)
		var q struct{ Files []struct{ ID int } }
		_ = json.Unmarshal([]byte(b.Messages[1].Content), &q)
		ids := []int{}
		for _, f := range q.Files {
			ids = append(ids, f.ID)
		}
		a, _ := json.Marshal(map[string]any{"drawers": []any{map[string]any{"name": "專案", "why": "同一類", "ids": ids}}, "stay": []int{}})
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(a)}}}})
	}))
	defer fake.Close()
	s.cfg.Provider = ai.Custom
	s.cfg.Profiles[ai.Custom] = ai.Profile{BaseURL: fake.URL + "/v1", Model: "m"}
	over := make(chan bool)
	go func() {
		defer close(over)
		call(s, "POST", "/api/plan", map[string]any{"path": d, "useAI": true}, func(r *http.Request) { r.Header.Set("X-Baizi-Job", "j") })
	}()
	seen := 0
	for end := time.Now().Add(5 * time.Second); seen == 0 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		m, got := watch(t, s, "j", 0)
		if seen = len(got); seen > 0 && (m["done"] == true || got["檔案 000.txt"] != "專案") {
			t.Errorf("第一批：%v", m)
		}
	}
	close(hold)
	<-over
	if seen == 0 || seen >= 200 {
		t.Errorf("第一批判斷完就該看得到，而且只有第一批：%d", seen)
	}
	if _, got := watch(t, s, "j", seen); len(got) != 200-seen {
		t.Errorf("後面還有 %d 個，應該是 %d", len(got), 200-seen)
	}
}

func Test記住要不要播動畫(t *testing.T) {
	s, _ := start(t)
	call(s, "POST", "/api/settings", map[string]any{"provider": "openai", "still": true}, nil)
	if !loadConfig(filepath.Join(s.opt.DataDir, "config.json")).Still || s.publicConfig()["still"] != true {
		t.Error("沒記住不播動畫")
	}
}

func Test不把檔案放進程式專案(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "d")
	put(t, filepath.Join(d, "Design/package.json"), "{}")
	put(t, filepath.Join(d, plan.Hold+"/go.mod"), "")
	for _, n := range []string{"a.psd", "b.psd", "c.psd"} {
		put(t, filepath.Join(d, n), n)
	}
	var out struct{ Plan plan.Plan }
	w := call(s, "POST", "/api/plan", map[string]any{"path": d}, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 || !slices.Equal(out.Plan.Shut, []string{"Design"}) {
		t.Fatalf("%v %s", err, w.Body)
	}
	// 畫面以外的要求硬要放也不行；待清理是自己開的，不受影響
	w = call(s, "POST", "/api/apply", map[string]any{"plan": out.Plan.ID, "moves": []map[string]any{{"id": 1, "drawer": "Design"}, {"id": 2, "drawer": plan.Hold}, {"id": 3, "drawer": "圖"}}}, nil)
	var res struct {
		Moved  int
		Failed []struct{ Name, Reason string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || res.Moved != 2 || len(res.Failed) != 1 || res.Failed[0].Name != "a.psd" || !strings.Contains(res.Failed[0].Reason, "程式專案") {
		t.Fatalf("%v %s", err, w.Body)
	}
	if _, err := os.Lstat(filepath.Join(d, "a.psd")); err != nil {
		t.Error(err)
	}
}

func Test看得到更早的紀錄(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "d")
	for i := range 32 {
		put(t, filepath.Join(d, "a.psd"), "x")
		p, err := plan.Sort(t.Context(), d, home)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.mov.Apply(p, []mover.Move{{ID: 1, Drawer: fmt.Sprint("格", i)}}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(q string) (ids []string, more bool) {
		var h struct {
			Batches []mover.Batch
			More    bool
		}
		if err := json.Unmarshal(call(s, "GET", "/api/history"+q, nil, nil).Body.Bytes(), &h); err != nil {
			t.Fatal(err)
		}
		for _, b := range h.Batches {
			ids = append(ids, b.ID)
		}
		return ids, h.More
	}
	first, more := get("")
	if len(first) != 30 || !more {
		t.Fatalf("%d %v", len(first), more)
	}
	rest, more := get("?before=" + first[29])
	if len(rest) != 2 || more || rest[0] >= first[29] {
		t.Fatalf("%v %v", rest, more)
	}
	if w := call(s, "POST", "/api/undo", map[string]any{"batch": rest[1]}, nil); w.Code != 200 {
		t.Error(w.Body)
	}
}
