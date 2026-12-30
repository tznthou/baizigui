package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"baizigui/internal/ai"
)

func mess(t *testing.T, home string) string {
	t.Helper()
	root := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a.pdf", "b.pdf", "c.pdf", "d.png", "e.png"} {
		if err := os.WriteFile(filepath.Join(root, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func planID(t *testing.T, m map[string]any) string {
	t.Helper()
	p, ok := m["plan"].(map[string]any)
	if !ok {
		t.Fatalf("沒有提案：%v", m)
	}
	return p["id"].(string)
}

func TestDraft接得回來(t *testing.T) {
	s, home := start(t)
	root := mess(t, home)
	if m := decode(t, call(s, "GET", "/api/draft", nil, nil)); len(m) != 0 {
		t.Fatalf("還沒分過就有提案：%v", m)
	}
	id := planID(t, decode(t, call(s, "POST", "/api/plan", map[string]any{"path": root}, nil)))
	save := func(id string, seq float64, v string) int {
		return call(s, "POST", "/api/draft", map[string]any{"plan": id, "seq": seq, "edit": map[string]any{"v": v}}, nil).Code
	}
	got := func() any {
		m := decode(t, call(s, "GET", "/api/draft", nil, nil))
		if planID(t, m) != id {
			t.Fatalf("拿到別份提案")
		}
		e, _ := m["edit"].(map[string]any)
		return e["v"]
	}
	if v := got(); v != nil {
		t.Errorf("還沒調整就有 %v", v)
	}
	if c := save(id, 2, "新"); c != 200 || got() != "新" {
		t.Errorf("存不起來：%d %v", c, got())
	}
	if c := save(id, 1, "舊"); c != 200 || got() != "新" { // 重新整理的瞬間，舊的可能比較晚到
		t.Errorf("晚到的舊調整蓋掉新的：%d %v", c, got())
	}
	for _, bad := range []string{"", "不存在"} {
		if c := save(bad, 9, "壞"); c != http.StatusConflict || got() != "新" {
			t.Errorf("%q 應該過期，得到 %d %v", bad, c, got())
		}
	}
	// 太大的不收，原本的還在
	if c := save(id, 9, strings.Repeat("x", 3<<20)); c != http.StatusBadRequest || got() != "新" {
		t.Errorf("太大的得到 %d", c)
	}

	// 新的一份取代舊的，調整不會沿用
	old := id
	id = planID(t, decode(t, call(s, "POST", "/api/clean", map[string]any{"path": root}, nil)))
	if got() != nil || save(old, 99, "舊分頁") != http.StatusConflict || got() != nil {
		t.Error("舊提案的調整跑到新的上面")
	}
	if w := call(s, "POST", "/api/draft", map[string]any{"plan": old, "drop": true}, nil); w.Code != http.StatusConflict || planID(t, decode(t, call(s, "GET", "/api/draft", nil, nil))) != id {
		t.Error("舊分頁把新的提案丟掉了")
	}
	if w := call(s, "POST", "/api/draft", map[string]any{"plan": id, "drop": true}, nil); w.Code != 200 {
		t.Errorf("丟不掉：%d", w.Code)
	}
	if m := decode(t, call(s, "GET", "/api/draft", nil, nil)); len(m) != 0 {
		t.Errorf("丟掉後還在：%v", m)
	}
	if w := call(s, "POST", "/api/apply", map[string]any{"plan": id, "moves": []any{}}, nil); w.Code != http.StatusConflict {
		t.Errorf("丟掉的提案還能搬：%d", w.Code)
	}
}

func TestDraft搬完就沒了(t *testing.T) {
	s, home := start(t)
	root := mess(t, home)
	id := planID(t, decode(t, call(s, "POST", "/api/plan", map[string]any{"path": root}, nil)))
	if w := call(s, "POST", "/api/apply", map[string]any{"plan": id, "moves": []map[string]any{{"id": 1, "drawer": "文件"}}}, nil); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if m := decode(t, call(s, "GET", "/api/draft", nil, nil)); len(m) != 0 {
		t.Errorf("搬完還有提案：%v", m)
	}
}

func TestDraft要通行碼(t *testing.T) {
	s, home := start(t)
	call(s, "POST", "/api/plan", map[string]any{"path": mess(t, home)}, nil)
	for _, m := range []string{"GET", "POST"} {
		if w := call(s, m, "/api/draft", map[string]any{}, func(r *http.Request) { r.Header.Del("X-Baizi-Token") }); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "a.pdf") {
			t.Errorf("%s 沒有通行碼得到 %d", m, w.Code)
		}
		if w := call(s, m, "/api/draft", map[string]any{}, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }); w.Code != http.StatusForbidden {
			t.Errorf("%s 別的網站得到 %d", m, w.Code)
		}
	}
}

func TestDraft同時存取(t *testing.T) {
	s, home := start(t)
	root := mess(t, home)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 15 {
				if i == 0 {
					call(s, "POST", "/api/plan", map[string]any{"path": root}, nil)
					continue
				}
				var m struct {
					Plan struct{ ID string }
					Edit struct{ Of string }
				}
				if err := json.Unmarshal(call(s, "GET", "/api/draft", nil, nil).Body.Bytes(), &m); err != nil {
					t.Error(err)
				}
				if m.Edit.Of != "" && m.Edit.Of != m.Plan.ID {
					t.Errorf("提案 %s 配到 %s 的調整", m.Plan.ID, m.Edit.Of)
				}
				call(s, "POST", "/api/draft", map[string]any{"plan": m.Plan.ID, "seq": j, "edit": map[string]any{"of": m.Plan.ID}}, nil)
			}
		}()
	}
	wg.Wait()
}

func Test說清楚是誰分的(t *testing.T) {
	s, home := start(t)
	root := mess(t, home)
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"drawers\":[{\"name\":\"報告\",\"why\":\"x\",\"ids\":[1,2]}],\"stay\":[]}"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	need := func(n string) any {
		m := decode(t, call(s, "GET", "/api/state", nil, nil))
		return m["settings"].(map[string]any)["profiles"].(map[string]any)[n].(map[string]any)["need"]
	}
	if v := need(ai.OpenAI); v != "還沒有填 API 金鑰" {
		t.Errorf("沒設定時得到 %v", v)
	}
	if w := call(s, "POST", "/api/settings", map[string]any{"provider": ai.OpenAI, "baseURL": srv.URL, "model": "m", "key": "k"}, nil); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if v := need(ai.OpenAI); v != "" {
		t.Errorf("設好了還說 %v", v)
	}
	run := func(useAI bool) map[string]any {
		return decode(t, call(s, "POST", "/api/plan", map[string]any{"path": root, "useAI": useAI}, nil))
	}
	if m := run(true); m["by"] != "OpenAI" || m["aiError"] != nil {
		t.Errorf("AI 分的得到 %v、%v", m["by"], m["aiError"])
	}
	if m := run(false); m["by"] != nil {
		t.Errorf("沒請 AI 卻說是 %v 分的", m["by"])
	}
	fail = true
	run(true)
	// 失敗的原因也要跟著提案留下來，重新整理後才不會變成像 AI 分的
	if m := decode(t, call(s, "GET", "/api/draft", nil, nil)); !strings.Contains(m["aiError"].(string), "金鑰") {
		t.Errorf("得到 %v", m["aiError"])
	}
}
