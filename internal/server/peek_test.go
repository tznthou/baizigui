package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"baizigui/internal/ai"
)

// brain 假裝是 AI 服務，記下收到的每一個要求。
type brain struct {
	*httptest.Server
	mu     sync.Mutex
	show   string
	reads  []string // 看內容時收到的檔名
	sorts  int
	all    strings.Builder
	images int
	noEyes bool
	broken bool
	hold   chan struct{} // 有值時，第二個檔案開始會卡住
}

func newBrain(t *testing.T, show string) *brain {
	b := &brain{show: show}
	b.Server = httptest.NewServer(b)
	t.Cleanup(b.Close)
	return b
}

func (b *brain) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	b.mu.Lock()
	b.all.Write(raw)
	b.mu.Unlock()
	if r.URL.Path == "/api/show" {
		_, _ = io.WriteString(w, b.show)
		return
	}
	var q struct {
		Messages []struct{ Content any }
	}
	_ = json.Unmarshal(raw, &q)
	user, image := "", false
	switch c := q.Messages[1].Content.(type) {
	case string:
		user = c
	case []any:
		image = true
		user = c[len(c)-1].(map[string]any)["text"].(string)
	}
	var in struct {
		Files []struct {
			ID   int
			Name string
		}
	}
	_ = json.Unmarshal([]byte(user), &in)
	out := map[string]any{}
	if strings.Contains(q.Messages[0].Content.(string), "好找的檔名") {
		b.mu.Lock()
		n := len(b.reads)
		for _, f := range in.Files {
			b.reads = append(b.reads, f.Name)
		}
		if image {
			b.images++
		}
		b.mu.Unlock()
		if b.hold != nil && n > 0 {
			select {
			case <-b.hold:
			case <-r.Context().Done():
				return
			}
		}
		if b.broken || image && b.noEyes || strings.Contains(in.Files[0].Name, "壞") {
			w.WriteHeader(400)
			return
		}
		var files []map[string]any
		for _, f := range in.Files {
			files = append(files, map[string]any{"id": f.ID, "about": "看過" + f.Name, "name": "新名字" + strings.TrimSuffix(f.Name, filepath.Ext(f.Name))})
		}
		out["files"] = files
	} else {
		b.mu.Lock()
		b.sorts++
		b.mu.Unlock()
		var ids []int
		for _, f := range in.Files {
			ids = append(ids, f.ID)
		}
		out["drawers"], out["stay"] = []any{map[string]any{"name": "AI分的", "why": "", "ids": ids}}, []int{}
	}
	text, _ := json.Marshal(out)
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(text)}}}, "usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 1}})
}

const seeing = `{"capabilities":["completion","vision"]}`

func pngOf(t *testing.T) string {
	m := image.NewRGBA(image.Rect(0, 0, 900, 40))
	for x := range 900 {
		m.Set(x, 5, color.White)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func planWith(t *testing.T, s *Server, dir string) map[string]any {
	t.Helper()
	w := call(s, "POST", "/api/plan", map[string]any{"path": dir, "useAI": true, "peek": true}, func(r *http.Request) { r.Header.Set("X-Baizi-Job", "j") })
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return decode(t, w)
}

func itemsOf(m map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, x := range m["plan"].(map[string]any)["items"].([]any) {
		it := x.(map[string]any)
		out[it["name"].(string)] = it
	}
	return out
}

func notesOf(m map[string]any) string {
	return fmt.Sprint(m["plan"].(map[string]any)["notes"])
}

func Test看內容只交給本機(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "d")
	put(t, filepath.Join(d, "會議.txt"), "這是機密內容：官網改版會議紀錄")
	put(t, filepath.Join(d, "IMG_1.png"), pngOf(t))
	put(t, filepath.Join(d, "密碼.txt"), "絕對不能外流的密碼內容")
	put(t, filepath.Join(d, "a.zip"), "壓縮檔")
	cloud, local := newBrain(t, ""), newBrain(t, seeing)
	s.cfg.Provider = ai.Custom
	s.cfg.Profiles[ai.Custom] = ai.Profile{BaseURL: cloud.URL, Model: "c"}
	s.cfg.Profiles[ai.Ollama] = ai.Profile{BaseURL: local.URL + "/v1", Model: "別的"}
	s.cfg.PeekModel = "qwen3-vl:4b"

	m := planWith(t, s, d)
	if cloud.all.Len() != 0 {
		t.Errorf("雲端不該收到任何東西，連摘要也不行：%s", cloud.all.String())
	}
	if strings.Join(local.reads, " ") != "IMG_1.png 會議.txt" || local.images != 1 || local.sorts != 1 {
		t.Errorf("看不出內容的先看，每個一次：%v 圖 %d 分 %d", local.reads, local.images, local.sorts)
	}
	if strings.Contains(local.all.String(), "絕對不能外流") {
		t.Error("密碼檔連本機也不看")
	}
	it := itemsOf(m)
	if it["會議.txt"]["about"] != "看過會議.txt" || it["會議.txt"]["suggest"] != "新名字會議.txt" || it["會議.txt"]["drawer"] != "AI分的" {
		t.Errorf("%v", it["會議.txt"])
	}
	if it["密碼.txt"]["about"] != nil || it["密碼.txt"]["suggest"] != nil {
		t.Errorf("%v", it["密碼.txt"])
	}
	if n := notesOf(m); !strings.Contains(n, "看了 2 個") || !strings.Contains(n, "有 1 個看起來是密碼") || m["peekError"] != nil {
		t.Errorf("%s %v", n, m["peekError"])
	}
	if m["usage"].(map[string]any)["in"] != 30.0 {
		t.Errorf("用量要把看內容的也算進去：%v", m["usage"])
	}
	if m["by"] != "Ollama" {
		t.Errorf("內容給本機看，也是本機分的，要說是誰分的：%v", m["by"])
	}
	if !s.cfg.Peek {
		t.Error("要記住這次有看內容")
	}

	// 再分一次，看過的不用重看；改過的才重看。
	later := time.Now().Add(time.Hour)
	put(t, filepath.Join(d, "會議.txt"), "換成了完全不同的內容，要重新看過")
	_ = os.Chtimes(filepath.Join(d, "會議.txt"), later, later)
	m = planWith(t, s, d)
	if len(local.reads) != 3 || local.reads[2] != "會議.txt" || itemsOf(m)["IMG_1.png"]["about"] != "看過IMG_1.png" {
		t.Errorf("%v %v", local.reads, itemsOf(m)["IMG_1.png"])
	}

	// 採用建議、搬進去、復原
	it = itemsOf(m)
	p := m["plan"].(map[string]any)
	r := decode(t, call(s, "POST", "/api/apply", map[string]any{"plan": p["id"], "moves": []map[string]any{
		{"id": it["IMG_1.png"]["id"], "drawer": "圖", "name": it["IMG_1.png"]["suggest"]},
		{"id": it["會議.txt"]["id"], "drawer": "", "name": "官網會議.txt"}}}, nil))
	if r["renamed"] != 2.0 || r["stayed"] != 1.0 || r["drawers"] != 1.0 {
		t.Fatalf("%v", r)
	}
	for _, f := range []string{"圖/新名字IMG_1.png", "官網會議.txt"} {
		if _, err := os.Stat(filepath.Join(d, f)); err != nil {
			t.Error(err)
		}
	}
	decode(t, call(s, "POST", "/api/undo", map[string]any{"batch": r["batch"]}, nil))
	if _, err := os.Stat(filepath.Join(d, "IMG_1.png")); err != nil {
		t.Error(err)
	}
}

func Test本機看不了就只看檔名(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "d")
	put(t, filepath.Join(d, "a.txt"), "這是機密內容，不能送到雲端")
	put(t, filepath.Join(d, "b.txt"), "這是機密內容，不能送到雲端")
	cloud := newBrain(t, "")
	s.cfg.Provider = ai.Custom
	s.cfg.Profiles[ai.Custom] = ai.Profile{BaseURL: cloud.URL, Model: "c"}
	for name, set := range map[string]func(){
		"沒選型號":   func() { s.cfg.PeekModel = "" },
		"雲端型號":   func() { s.cfg.PeekModel = "gemma4:cloud" },
		"遠端轉接":   func() { s.cfg.PeekModel = "x" },
		"同意的是別家": func() { s.cfg.PeekTo = ai.OpenAI },
	} {
		remote := newBrain(t, `{"remote_host":"https://ollama.com"}`)
		s.cfg.Profiles[ai.Ollama] = ai.Profile{BaseURL: remote.URL}
		s.cfg.PeekTo = ""
		set()
		m := planWith(t, s, d)
		if m["peekError"] == nil || itemsOf(m)["a.txt"]["drawer"] != "AI分的" {
			t.Errorf("%s：%v", name, m)
		}
		if strings.Contains(cloud.all.String()+remote.all.String(), "機密") {
			t.Errorf("%s：內容外流了", name)
		}
	}
}

func Test同意後才傳給雲端(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "d")
	put(t, filepath.Join(d, "a.txt"), "這份可以給雲端看，已經同意了")
	put(t, filepath.Join(d, "b.png"), pngOf(t))
	cloud := newBrain(t, "")
	set := func(body map[string]any) {
		body["baseURL"], body["model"] = cloud.URL, "c"
		if w := call(s, "POST", "/api/settings", body, nil); w.Code != 200 {
			t.Fatal(w.Body)
		}
	}
	set(map[string]any{"provider": "custom", "peekOut": true})
	if s.cfg.PeekTo != ai.Custom {
		t.Fatal(s.cfg.PeekTo)
	}
	cloud.noEyes = true
	m := planWith(t, s, d)
	it := itemsOf(m)
	if it["a.txt"]["about"] != "看過a.txt" || it["b.png"]["about"] != nil || !strings.Contains(notesOf(m), "看不懂圖片") || m["peekError"] != nil {
		t.Errorf("型號不收圖片時，文字還是要看：%v %v", it, notesOf(m))
	}
	set(map[string]any{"provider": "custom"})
	if s.cfg.PeekTo != "" {
		t.Error("取消同意沒有生效")
	}
}

func Test看到一半喊停(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "d")
	for i := range 5 {
		put(t, filepath.Join(d, fmt.Sprintf("筆記%c.txt", 'a'+i)), fmt.Sprintf("第 %d 份筆記，內容各不相同", i))
	}
	local := newBrain(t, seeing)
	local.hold = make(chan struct{})
	s.cfg.Profiles[ai.Ollama] = ai.Profile{BaseURL: local.URL}
	s.cfg.PeekModel = "m"
	got := make(chan map[string]any)
	go func() { got <- planWith(t, s, d) }()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		p := decode(t, call(s, "GET", "/api/progress?job=j", nil, nil))
		if p["phase"] == "read" && p["a"] == 1.0 && p["b"] == 5.0 && p["now"] == "筆記b.txt" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("沒看到進度：%v", p)
		}
	}
	call(s, "POST", "/api/enough", map[string]string{"job": "別人的"}, nil)
	select {
	case <-got:
		t.Fatal("別的分頁不能叫停")
	case <-time.After(50 * time.Millisecond):
	}
	call(s, "POST", "/api/enough", map[string]string{"job": "j"}, nil)
	select {
	case m := <-got:
		it := itemsOf(m)
		if it["筆記a.txt"]["about"] == nil || it["筆記b.txt"]["about"] != nil || it["筆記e.txt"]["drawer"] != "AI分的" || m["peekError"] != nil {
			t.Errorf("%v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("沒有停下來")
	}
}

func Test連續失敗就不再試(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "d")
	for i := range 9 {
		put(t, filepath.Join(d, fmt.Sprintf("筆記%c.txt", 'a'+i)), fmt.Sprintf("第 %d 份筆記，內容各不相同", i))
	}
	local := newBrain(t, seeing)
	local.broken = true
	s.cfg.Profiles[ai.Ollama] = ai.Profile{BaseURL: local.URL}
	s.cfg.PeekModel = "m"
	m := planWith(t, s, d)
	if m["peekError"] == nil || itemsOf(m)["筆記a.txt"]["drawer"] != "AI分的" {
		t.Errorf("%v", m)
	}
	seen := map[string]bool{}
	for _, r := range local.reads {
		seen[r] = true
	}
	if len(seen) != maxFails {
		t.Errorf("試了 %d 個", len(seen))
	}
}

func Test零星失敗不會停(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "d")
	for _, n := range []string{"1壞", "2壞", "3好", "4壞", "5好"} { // 失敗三次，但沒有連續
		put(t, filepath.Join(d, n+".txt"), n+"：這份筆記的內容要夠長才會看")
	}
	local := newBrain(t, seeing)
	s.cfg.Profiles[ai.Ollama] = ai.Profile{BaseURL: local.URL}
	s.cfg.PeekModel = "m"
	m := planWith(t, s, d)
	if m["peekError"] != nil || !strings.Contains(notesOf(m), "看了 2 個檔案的內容，其他只看檔名") {
		t.Errorf("%v %s", m["peekError"], notesOf(m))
	}
}

func Test內容最多看三百個(t *testing.T) {
	s, home := start(t)
	d := filepath.Join(home, "d")
	for i := range maxPeek + 5 {
		put(t, filepath.Join(d, fmt.Sprintf("筆記第%d份.txt", i)), "內容都差不多的一份筆記檔案")
	}
	put(t, filepath.Join(d, "未命名.txt"), "排在最後面但是檔名看不出內容")
	local := newBrain(t, seeing)
	s.cfg.Profiles[ai.Ollama] = ai.Profile{BaseURL: local.URL}
	s.cfg.PeekModel = "m"
	m := planWith(t, s, d)
	if len(local.reads) != maxPeek || local.reads[0] != "未命名.txt" || !strings.Contains(notesOf(m), "另外 6 個") {
		t.Errorf("%d %v %s", len(local.reads), local.reads[0], notesOf(m))
	}
}

func Test檢查看內容的型號(t *testing.T) {
	s, _ := start(t)
	local := newBrain(t, `{"capabilities":["completion"]}`)
	s.cfg.Profiles[ai.Ollama] = ai.Profile{BaseURL: local.URL}
	if m := decode(t, call(s, "POST", "/api/eyes", map[string]string{"model": "x"}, nil)); m["vision"] != false {
		t.Errorf("%v", m)
	}
	if w := call(s, "POST", "/api/eyes", map[string]string{"model": "x:cloud"}, nil); w.Code != 502 {
		t.Errorf("%d", w.Code)
	}
}

func Test縮小時取平均(t *testing.T) {
	m := image.NewNRGBA(image.Rect(0, 0, 640, 640))
	for y := range 640 {
		for x := range 640 {
			if y < 320 {
				m.Set(x, y, color.NRGBA{A: uint8(x % 2 * 255)}) // 黑白相間的直線，透明的當白底
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "a.png")
	put(t, path, b.String())
	out, err := decodePicture(path, 160, maxDecode)
	if err != nil {
		t.Fatal(err)
	}
	small, _, err := image.Decode(bytes.NewReader(out))
	if err != nil || small.Bounds().Dx() != 160 {
		t.Fatal(err)
	}
	if g := color.GrayModel.Convert(small.At(80, 30)).(color.Gray).Y; g < 110 || g > 145 {
		t.Errorf("細線要變成灰色：%d", g)
	}
	if g := color.GrayModel.Convert(small.At(80, 130)).(color.Gray).Y; g < 250 {
		t.Errorf("透明的要變成白色：%d", g)
	}
}
