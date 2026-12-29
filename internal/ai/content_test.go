package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

type eye struct {
	reply  string
	err    error
	user   string
	images []Image
}

func (e *eye) Complete(_ context.Context, _, user string, _ map[string]any, images ...Image) (string, Usage, error) {
	e.user, e.images = user, images
	return e.reply, Usage{3, 4}, e.err
}
func (e *eye) Models(context.Context) ([]string, error) { return nil, nil }

func Test看內容只收合格的回覆(t *testing.T) {
	e := &eye{reply: `好的 {"files":[
		{"id":2,"about":"全聯的\n電子發票","name":"2026-12-03 全聯發票"},
		{"id":2,"about":"第二次","name":"第二次"},
		{"id":1,"about":"官網會議紀錄","name":"官網/改版會議.TXT"},
		{"id":99,"about":"沒這個","name":"x"},
		{"id":3,"about":"","name":"  "}]}`}
	got, u, err := Read(context.Background(), e, []Look{
		{ID: 1, Name: "未命名.txt", Text: "官網改版"},
		{ID: 2, Name: "IMG_1.png", Image: &Image{"image/png", []byte("圖")}},
		{ID: 3, Name: "a.md", Text: "x"},
	})
	if err != nil || u != (Usage{3, 4}) || len(got) != 2 {
		t.Fatalf("%+v %+v %v", got, u, err)
	}
	if got[1] != (Seen{"官網會議紀錄", "官網-改版會議.txt"}) || got[2] != (Seen{"全聯的 電子發票", "2026-12-03 全聯發票.png"}) {
		t.Errorf("%+v", got)
	}
	var q struct{ Files []readFile }
	if json.Unmarshal([]byte(e.user), &q) != nil || q.Files[0].Text != "官網改版" || q.Files[0].Image || !q.Files[1].Image || len(e.images) != 1 {
		t.Errorf("送出的內容不對：%s %d", e.user, len(e.images))
	}
	for _, bad := range []string{"看不懂", "{壞掉}"} {
		if _, _, err := Read(context.Background(), &eye{reply: bad}, nil); err == nil {
			t.Errorf("%q 應該是錯誤", bad)
		}
	}
}

func Test建議檔名(t *testing.T) {
	pic := &Image{}
	for _, c := range []struct {
		raw, about string
		look       Look
		want       string
	}{
		{"京都金閣寺", "", Look{Name: "IMG_1.JPG", Image: pic}, "京都金閣寺.JPG"},
		{"京都金閣寺.jpg", "", Look{Name: "IMG_1.JPG", Image: pic}, "京都金閣寺.JPG"},
		{"v1.2 規格書", "", Look{Name: "a.pdf"}, "v1.2 規格書.pdf"},
		{"版本 1.2", "", Look{Name: "無副檔名"}, ""}, // 會變成有副檔名
		{"..", "", Look{Name: "a.pdf"}, ""},
		{"", "發票", Look{Name: "a.pdf"}, ""}, // 模型覺得原本的就好
		{`報告"最終"?`, "", Look{Name: "a.pdf"}, "報告最終.pdf"},
		{"../../etc/報告", "", Look{Name: "a.pdf"}, "etc-報告.pdf"},
		{"報告\u202Egpj", "", Look{Name: "a.pdf"}, "報告gpj.pdf"},
		{strings.Repeat("長", 90), "", Look{Name: "a.pdf"}, strings.Repeat("長", 40) + ".pdf"},
		// 只有日期就用摘要補上
		{"2026-12-03", "全聯電子發票。", Look{Name: "IMG_1.png", Image: pic}, "2026-12-03 全聯電子發票.png"},
		{"2026-12-03", "", Look{Name: "IMG_1.png", Image: pic}, ""},
		// 文字檔裡沒有的日期是編的
		{"2026-11-03 待辦事項", "", Look{Name: "a.md", Text: "官網改版待辦 3 11"}, "待辦事項.md"},
		{"2026-11-03 待辦事項", "", Look{Name: "a.md", Text: "2026 年 11 月 3 日"}, "2026-11-03 待辦事項.md"},
		{"2026-11-03 繳費單", "", Look{Name: "a.md", Text: "民國 115 年 11 月 03 日"}, "2026-11-03 繳費單.md"},
		{"2026-11-03 繳費單", "", Look{Name: "20261103.md", Text: "繳費"}, "2026-11-03 繳費單.md"},
		{"2026-11 繳費單", "", Look{Name: "a.md", Text: "2025 11"}, "繳費單.md"},
		// 不比原本的清楚
		{"電費帳單", "", Look{Name: "電費帳單 2026-11.txt"}, ""},
		{"電費 帳單 2026.11", "", Look{Name: "電費帳單 2026-11.txt", Text: "2026 11"}, ""},
	} {
		if got := suggest(c.raw, c.about, c.look); got != c.want {
			t.Errorf("%q（原本 %s）：%q，應該是 %q", c.raw, c.look.Name, got, c.want)
		}
	}
}

func Test圖片照各家的格式送出(t *testing.T) {
	var body map[string]any
	code := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(b, &body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if strings.Contains(r.URL.Path, "messages") {
			_, _ = io.WriteString(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"{\"files\":[]}"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"files\":[]}"}}]}`)
	}))
	defer srv.Close()
	look := []Look{{ID: 1, Name: "a.png", Image: &Image{"image/png", []byte("PNG")}}}
	data := base64.StdEncoding.EncodeToString([]byte("PNG"))

	local := newCompat(Profile{BaseURL: srv.URL, Model: "m"}, Ollama)
	if _, _, err := Read(context.Background(), local, look); err != nil {
		t.Fatal(err)
	}
	parts := body["messages"].([]any)[1].(map[string]any)["content"].([]any)
	if parts[0].(map[string]any)["image_url"].(map[string]any)["url"] != "data:image/png;base64,"+data || parts[1].(map[string]any)["type"] != "text" {
		t.Errorf("%v", parts)
	}
	if body["reasoning_effort"] != "none" {
		t.Error("本機模型要關掉長考")
	}
	if ReadBatch(local) != 1 || ReadBatch(newCompat(Profile{}, OpenAI)) != 8 {
		t.Error("本機模型一次看一個，雲端一次看八個")
	}

	claude := newAnthropic(Profile{Key: "k", Model: "claude-opus-5-6"}, option.WithBaseURL(srv.URL))
	if _, _, err := Read(context.Background(), claude, look); err != nil {
		t.Fatal(err)
	}
	src := body["messages"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)["source"].(map[string]any)
	if src["data"] != data || src["media_type"] != "image/png" || src["type"] != "base64" {
		t.Errorf("%v", src)
	}

	code = 400
	if _, _, err := Read(context.Background(), local, look); !errors.Is(err, ErrNoVision) {
		t.Errorf("不收圖片：%v", err)
	}
	if _, _, err := Read(context.Background(), local, []Look{{ID: 1, Name: "a.txt", Text: "x"}}); err == nil || errors.Is(err, ErrNoVision) {
		t.Errorf("沒有圖片時不能怪圖片：%v", err)
	}
	code = 401
	if _, _, err := Read(context.Background(), local, look); err == nil || errors.Is(err, ErrNoVision) {
		t.Errorf("金鑰錯不能怪圖片：%v", err)
	}
}

func Test只有真的在本機的型號才能看內容(t *testing.T) {
	show, code := "", 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		if r.URL.Path != "/api/show" || in.Model == "" {
			t.Errorf("只該問型號資訊：%s %q", r.URL.Path, in.Model)
		}
		w.WriteHeader(code)
		_, _ = io.WriteString(w, show)
	}))
	defer srv.Close()
	ask := func(base, model string) (bool, error) {
		pr, v, err := LocalEyes(context.Background(), Profile{BaseURL: base, Model: model})
		if (pr == nil) != (err != nil) {
			t.Errorf("有錯就不能給模型：%v %v", pr, err)
		}
		return v, err
	}
	show = `{"capabilities":["completion","vision"]}`
	if v, err := ask(srv.URL+"/v1", " qwen3-vl:4b "); err != nil || !v {
		t.Errorf("%v %v", v, err)
	}
	show = `{"capabilities":["completion"]}`
	if v, err := ask(srv.URL+"/v1/", "qwen3:4b"); err != nil || v {
		t.Errorf("%v %v", v, err)
	}
	for _, m := range []string{"gemma4:cloud", "qwen3-coder:480b-cloud", "X:CLOUD", ""} {
		if _, err := ask(srv.URL+"/v1", m); err == nil {
			t.Errorf("%q 應該擋下", m)
		}
	}
	for _, s := range []string{`{"remote_host":"https://ollama.com"}`, `{"remote_model":"gemma4:31b"}`} {
		show = s
		if _, err := ask(srv.URL+"/v1", "我的別名"); err == nil || !strings.Contains(err.Error(), "雲端") {
			t.Errorf("%s 應該擋下：%v", s, err)
		}
	}
	show, code = `{}`, 404
	if _, err := ask(srv.URL+"/v1", "nope"); err == nil || !strings.Contains(err.Error(), "ollama pull nope") {
		t.Error(err)
	}
	code = 500
	if _, err := ask(srv.URL+"/v1", "x"); err == nil {
		t.Error("問不到就不能當作本機")
	}
	srv.Close()
	if _, err := ask(srv.URL+"/v1", "x"); err == nil || !strings.Contains(err.Error(), "打開") {
		t.Error(err)
	}
	for _, far := range []string{"https://ollama.example.com/v1", "http://192.168.1.9:11434/v1", "http://nas.local:11434/v1", "http://127.0.0.1.evil.com/v1", "http://localhost.evil.com/v1"} {
		if _, err := ask(far, "x"); err == nil || !strings.Contains(err.Error(), "不是這台電腦") {
			t.Errorf("%s：%v", far, err)
		}
	}
	for _, near := range []string{"http://localhost:1/v1", "http://127.0.0.1:1", "http://[::1]:1/v1"} {
		if !Here(near) {
			t.Errorf("%s 是這台電腦", near)
		}
	}
}

func Test分抽屜時帶上摘要(t *testing.T) {
	p := items(aboutChunk + 1)
	p.Items[0].About = "全聯發票"
	n := []int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Messages []struct{ Content string } }
		_ = json.NewDecoder(r.Body).Decode(&b)
		var q ask
		_ = json.Unmarshal([]byte(b.Messages[1].Content), &q)
		if len(n) == 0 && q.Files[0].About != "全聯發票" {
			t.Errorf("%+v", q.Files[0])
		}
		n = append(n, len(q.Files))
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"drawers\":[],\"stay\":[]}"}}]}`)
	}))
	defer srv.Close()
	if _, err := Refine(context.Background(), newCompat(Profile{BaseURL: srv.URL, Model: "m"}, Ollama), p, "", nil); err != nil {
		t.Fatal(err)
	}
	if len(n) != 2 || n[0] != aboutChunk {
		t.Errorf("本機模型帶摘要時要分小批：%v", n)
	}
}
