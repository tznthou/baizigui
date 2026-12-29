package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"baizigui/internal/ai"
)

const host = "127.0.0.1:4321"

func start(t *testing.T) (*Server, string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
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
	r.AddCookie(&http.Cookie{Name: "baizi_4321", Value: "tok"})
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
		"沒有通行碼":     {func(r *http.Request) { r.Header.Del("Cookie") }, 401},
		"錯的通行碼":     {func(r *http.Request) { r.Header.Set("Cookie", "baizi_4321=no") }, 401},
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
	noCookie := func(r *http.Request) { r.Header.Del("Cookie") }
	path := strings.TrimPrefix(s.EntryURL(), "http://"+host)
	w := call(s, "GET", path, nil, noCookie)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Set-Cookie"), "HttpOnly; SameSite=Strict") {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	if w := call(s, "GET", path, nil, noCookie); w.Code != 401 {
		t.Errorf("第二次：%d", w.Code)
	}
	s.EntryURL()
	for k := range s.codes {
		s.codes[k] = time.Now().Add(-time.Second)
		if w := call(s, "GET", "/?c="+k, nil, noCookie); w.Code != 401 {
			t.Errorf("過期的：%d", w.Code)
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
	put(t, filepath.Join(home, "Library/x.txt"), "1")
	put(t, filepath.Join(home, "code/go.mod"), "1")
	if err := os.Symlink(filepath.Join(home, "Library"), filepath.Join(home, "捷徑")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(home, "Library"), filepath.Join(home, "code"), filepath.Join(home, "捷徑"), "/", "/usr"} {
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
	if w := call(s, "GET", "/api/map?path="+home, nil, nil); w.Code != 409 {
		t.Errorf("還沒掃描：%d", w.Code)
	}
	call(s, "POST", "/api/scan", map[string]string{"path": filepath.Join(home, "a")}, nil)
	if m := decode(t, call(s, "GET", "/api/map?path="+filepath.Join(home, "a/b/c"), nil, nil)); m["loose"] != 1.0 {
		t.Errorf("省略過的資料夾應該重新掃：%v", m)
	}
	for _, p := range []string{home, filepath.Join(home, "z"), "/etc"} {
		if w := call(s, "GET", "/api/map?path="+p, nil, nil); w.Code != 400 {
			t.Errorf("%s：%d", p, w.Code)
		}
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
	if err != nil || fi.Mode().Perm() != 0o600 {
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

func Test縮圖(t *testing.T) {
	d := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 1000, 500))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(d, "a.png"), b.String())
	out, err := decodeThumb(filepath.Join(d, "a.png"))
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || c.Width != thumbSide || c.Height != thumbSide/2 {
		t.Errorf("%+v %v", c, err)
	}
	put(t, filepath.Join(d, "bad.png"), "不是圖")
	if _, err := decodeThumb(filepath.Join(d, "bad.png")); err == nil {
		t.Error("壞圖應該失敗")
	}
	tool := filepath.Join(d, "ql")
	put(t, tool, "#!/bin/sh\n# -t -s 240 -o DIR FILE\nprintf PNG > \"$5/x.png\"\n")
	if err := os.Chmod(tool, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := quickLook(context.Background(), tool, "x"); err != nil || string(got) != "PNG" {
		t.Errorf("%s %v", got, err)
	}
}
