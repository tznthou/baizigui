package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"baizigui/internal/plan"
)

// chooser 假裝是 AI：檔名有「發票」的收進發票，其他留著，並記下收到的內容。
func chooser(t *testing.T, s *Server, code int) *strings.Builder {
	t.Helper()
	got := &strings.Builder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got.Write(raw)
		if code != 200 {
			http.Error(w, "{}", code)
			return
		}
		var q struct{ Messages []struct{ Content string } }
		_ = json.Unmarshal(raw, &q)
		var in struct {
			Files []struct {
				ID   int
				Name string
			}
		}
		_ = json.Unmarshal([]byte(q.Messages[1].Content), &in)
		take, stay := []int{}, []int{}
		for _, f := range in.Files {
			if strings.Contains(f.Name, "發票") {
				take = append(take, f.ID)
			} else {
				stay = append(stay, f.ID)
			}
		}
		b, _ := json.Marshal(map[string]any{"drawers": []any{map[string]any{"name": "發票", "why": "發票", "ids": take}}, "stay": stay})
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(b)}, "finish_reason": "stop"}}})
	}))
	t.Cleanup(srv.Close)
	if w := call(s, "POST", "/api/settings", map[string]any{"provider": "custom", "baseURL": srv.URL, "model": "m"}, nil); w.Code != 200 {
		t.Fatal(w.Body)
	}
	return got
}

func Test跨資料夾彙整(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "客戶")
	for _, n := range []string{"2026/甲/發票 1.pdf", "2026/甲/合約.pdf", "2025/乙/發票 2.pdf", "沒勾/發票 3.pdf", "專案/go.mod", "專案/發票 4.pdf"} {
		put(t, filepath.Join(d, n), n)
	}
	got := chooser(t, s, 200)
	m := decode(t, call(s, "POST", "/api/folders", map[string]any{"path": d}, nil))
	if n := len(m["folders"].([]any)); n != 6 || m["max"].(float64) != plan.MaxItems {
		t.Fatalf("%d 列：%v", n, m)
	}
	picks := []plan.Pick{{Rel: "2026", Deep: true}, {Rel: "2025", Deep: true}, {Rel: "專案", Deep: true}}
	if w := call(s, "POST", "/api/plan", map[string]any{"path": d, "picks": picks, "want": "  "}, nil); w.Code != 400 || got.Len() > 0 {
		t.Errorf("沒寫想收什麼不該去問 AI：%d %s", w.Code, w.Body)
	}
	m = decode(t, call(s, "POST", "/api/plan", map[string]any{"path": d, "picks": picks, "want": "發票放一起", "preference": "不相干"}, nil))
	it := itemsOf(m)
	if len(it) != 3 || it["發票 1.pdf"]["drawer"] != "發票" || it["發票 2.pdf"]["drawer"] != "發票" || it["合約.pdf"]["drawer"] != "" {
		t.Errorf("提案不對：%v", it)
	}
	sent := got.String()
	if !strings.Contains(sent, "2026/甲") || !strings.Contains(sent, "發票放一起") {
		t.Errorf("AI 沒收到資料夾名稱或想收的東西：%s", sent)
	}
	for _, no := range []string{"沒勾", "專案", "不相干", home, filepath.Base(home), "客戶/"} {
		if strings.Contains(sent, no) {
			t.Errorf("不該送出 %q", no)
		}
	}
	if w := decode(t, call(s, "GET", "/api/state", nil, nil))["settings"].(map[string]any); w["want"] != "發票放一起" || w["preference"] != "" {
		t.Errorf("兩種說明要分開記：%v", w)
	}
	if w := call(s, "POST", "/api/plan", map[string]any{"path": d, "picks": []plan.Pick{{Rel: "../..", Deep: true}}, "want": "x"}, nil); w.Code != 400 {
		t.Errorf("走出範圍：%d %s", w.Code, w.Body)
	}
}

func Test彙整時AI失敗不會亂搬(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "客戶")
	put(t, filepath.Join(d, "甲/發票.pdf"), "x")
	chooser(t, s, 401)
	w := call(s, "POST", "/api/plan", map[string]any{"path": d, "picks": []plan.Pick{{Rel: "甲", Deep: true}}, "want": "發票"}, nil)
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "error") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func Test不能整理的地方也不能彙整(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "專案")
	put(t, filepath.Join(d, "go.mod"), "")
	put(t, filepath.Join(d, "a/b.txt"), "x")
	if w := call(s, "POST", "/api/folders", map[string]any{"path": d}, nil); w.Code != 403 {
		t.Errorf("%d", w.Code)
	}
	if w := call(s, "POST", "/api/plan", map[string]any{"path": d, "picks": []plan.Pick{{Rel: "a", Deep: true}}, "want": "x"}, nil); w.Code != 403 {
		t.Errorf("%d", w.Code)
	}
}
