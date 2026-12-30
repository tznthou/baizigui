package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"baizigui/internal/plan"
)

type fake struct {
	asks    []ask
	rules   []string
	answers []string
	err     error
}

func (f *fake) Complete(_ context.Context, rules, user string, _ map[string]any, _ ...Image) (string, Usage, error) {
	var q ask
	if err := json.Unmarshal([]byte(user), &q); err != nil {
		return "", Usage{}, err
	}
	i := len(f.asks)
	f.asks, f.rules = append(f.asks, q), append(f.rules, rules)
	if i >= len(f.answers) {
		return "", Usage{}, f.err
	}
	return f.answers[i], Usage{10, 5}, nil
}
func (f *fake) Models(context.Context) ([]string, error) { return nil, nil }

func items(n int) *plan.Plan {
	p := &plan.Plan{Root: "/Users/me/秘密路徑", Folders: []string{"Photos"}}
	for i := 1; i <= n; i++ {
		p.Items = append(p.Items, &plan.Item{ID: i, Rel: fmt.Sprintf("f%d.txt", i), Name: fmt.Sprintf("f%d.txt", i), Size: 1, Mod: time.Now(), Drawer: "規則", Source: "rule"})
	}
	return p
}

func TestRefine只接受合格答案(t *testing.T) {
	p := items(7)
	f := &fake{answers: []string{`前言 {"drawers":[
		{"name":"photos","why":"照片","ids":[1,1,99]},
		{"name":"../../etc","why":"壞","ids":[2]},
		{"name":"旅行","why":"旅  行\n用","ids":[1,3]},
		{"name":".隱藏","why":"壞","ids":[4]}],"stay":[5,3,99]} 後語`}}
	u, err := Refine(context.Background(), f, p, "偏好", nil)
	if err != nil || u != (Usage{10, 5}) {
		t.Fatalf("%+v %v", u, err)
	}
	want := []struct{ drawer, source string }{{"Photos", "ai"}, {"規則", "rule"}, {"旅行", "ai"}, {"規則", "rule"}, {"", "ai"}, {"規則", "rule"}, {"規則", "rule"}}
	for i, w := range want {
		if it := p.Items[i]; it.Drawer != w.drawer || it.Source != w.source {
			t.Errorf("第 %d 個：%q %q，應該是 %q %q", i+1, it.Drawer, it.Source, w.drawer, w.source)
		}
	}
	if p.Items[2].Reason != "旅 行 用" {
		t.Errorf("理由沒整理：%q", p.Items[2].Reason)
	}
	if f.asks[0].Preference != "偏好" || f.asks[0].Existing[0] != "Photos" {
		t.Errorf("要求內容不對：%+v", f.asks[0])
	}
}

func TestRefine分批並沿用抽屜(t *testing.T) {
	p := items(chunk + 1)
	f := &fake{answers: []string{`{"drawers":[{"name":"課程","why":"","ids":[1]}],"stay":[]}`, fmt.Sprintf(`{"drawers":[{"name":"課程","why":"","ids":[%d]}],"stay":[]}`, chunk+1)}}
	var last [2]int
	if _, err := Refine(context.Background(), f, p, "", func(a, b int) { last = [2]int{a, b} }); err != nil {
		t.Fatal(err)
	}
	if len(f.asks) != 2 || len(f.asks[0].Files) != chunk || len(f.asks[1].Files) != 1 {
		t.Fatalf("分批不對：%d", len(f.asks))
	}
	if ex := f.asks[1].Existing; len(ex) != 2 || ex[1] != "課程" {
		t.Errorf("第二批沒拿到前一批的抽屜：%v", ex)
	}
	if last != [2]int{chunk + 1, chunk + 1} {
		t.Errorf("進度 %v", last)
	}
	if len(p.Folders) != 1 {
		t.Error("不該把新抽屜當成既有資料夾")
	}
}

func TestRefine中途失敗保留已完成的(t *testing.T) {
	p := items(chunk + 1)
	f := &fake{answers: []string{`{"drawers":[{"name":"課程","why":"","ids":[1]}],"stay":[]}`}, err: errors.New("斷線")}
	if _, err := Refine(context.Background(), f, p, "", nil); err == nil {
		t.Fatal("應該回傳錯誤")
	}
	if p.Items[0].Drawer != "課程" || p.Items[chunk].Drawer != "規則" {
		t.Error("部分結果不對")
	}
}

func TestParse壞回覆(t *testing.T) {
	for _, s := range []string{"", "抱歉", "}{", `{"drawers":"x"}`, `{"drawers":[`} {
		if _, err := parse(s); err == nil {
			t.Errorf("%q 應該失敗", s)
		}
	}
}

func TestCheckBase(t *testing.T) {
	for _, ok := range []string{"https://api.openai.com/v1", "http://localhost:11434/v1", "http://127.0.0.1:1", "http://[::1]:1", "http://192.168.1.5:1234/v1", "http://mac.local/v1"} {
		if err := CheckBase(ok); err != nil {
			t.Errorf("%s：%v", ok, err)
		}
	}
	for _, bad := range []string{"", "api.openai.com", "http://api.openai.com/v1", "http://8.8.8.8", "ftp://x", "file:///etc/passwd", "https://u:p@x.com", "http://localhost.evil.com"} {
		if CheckBase(bad) == nil {
			t.Errorf("%s 應該被拒絕", bad)
		}
	}
}

const good = `{"drawers":[{"name":"文件","why":"文件","ids":[1]}],"stay":[]}`

func TestCompat(t *testing.T) {
	var calls []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"models/b"},{"id":"a"}]}`)
			return
		}
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		calls = append(calls, m)
		if m["response_format"] != nil {
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": "<think>{亂想}</think>" + good}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 7, "completion_tokens": 3},
		})
	}))
	defer srv.Close()
	pr, err := New(Custom, Profile{BaseURL: srv.URL + "/v1/", Model: "m", Key: "k"})
	if err != nil {
		t.Fatal(err)
	}
	p := items(1)
	u, err := Refine(context.Background(), pr, p, "", nil)
	if err != nil || u != (Usage{7, 3}) || p.Items[0].Drawer != "文件" {
		t.Fatalf("%+v %v %+v", u, err, p.Items[0])
	}
	if len(calls) != 2 {
		t.Errorf("不支援 json_schema 時應該重試一次，實際 %d 次", len(calls))
	}
	if m, err := pr.Models(context.Background()); err != nil || strings.Join(m, ",") != "a,b" {
		t.Errorf("%v %v", m, err)
	}
	bad, _ := New(Custom, Profile{BaseURL: srv.URL + "/v1", Model: "m", Key: "錯"})
	if err := Ping(context.Background(), bad); err == nil || !strings.Contains(err.Error(), "金鑰") {
		t.Errorf("得到 %v", err)
	}
}

func Test本機模型用小批次(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"drawers\":[],\"stay\":[]}"}}]}`)
	}))
	defer srv.Close()
	pr, _ := New(Ollama, Profile{BaseURL: srv.URL, Model: "m"})
	if _, err := Refine(context.Background(), pr, items(localChunk+1), "", nil); err != nil || n != 2 {
		t.Errorf("%d 次 %v", n, err)
	}
}

func TestCompat不跟著轉址帶走金鑰(t *testing.T) {
	leaked := false
	evil := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	defer evil.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	pr, _ := New(Custom, Profile{BaseURL: srv.URL, Model: "m", Key: "k"})
	if err := Ping(context.Background(), pr); err == nil {
		t.Error("轉址應該失敗")
	}
	if leaked {
		t.Error("要求被送到別的主機")
	}
}

func TestAnthropic不跟著轉址(t *testing.T) {
	leaked := false
	evil := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	defer evil.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	pr := newAnthropic(Profile{Key: "k", Model: "m"}, option.WithBaseURL(srv.URL), option.WithMaxRetries(0))
	if err := Ping(context.Background(), pr); err == nil {
		t.Error("轉址應該失敗")
	}
	if leaked {
		t.Error("要求被送到別的主機")
	}
}

func TestAnthropic(t *testing.T) {
	var got map[string]any
	var beta string
	stops := []string{"schema_enforcement_failed", "end_turn"}
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		beta = r.Header.Get("Anthropic-Beta")
		b, _ := io.ReadAll(r.Body)
		got = map[string]any{}
		_ = json.Unmarshal(b, &got)
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"type":"error","error":{"type":"authentication_error","message":"x"}}`)
			return
		}
		stop := stops[min(n, len(stops)-1)]
		n++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-opus-5-6", "stop_reason": stop,
			"content": []any{map[string]any{"type": "thinking", "thinking": "", "signature": "s"}, map[string]any{"type": "text", "text": good}},
			"usage":   map[string]any{"input_tokens": 11, "output_tokens": 4},
		})
	}))
	defer srv.Close()
	pr := newAnthropic(Profile{Key: "k", Model: DefaultModel[Anthropic]}, option.WithBaseURL(srv.URL))
	p := items(1)
	u, err := Refine(context.Background(), pr, p, "", nil)
	if err != nil || p.Items[0].Drawer != "文件" {
		t.Fatalf("%v %+v", err, p.Items[0])
	}
	if u != (Usage{22, 8}) || n != 2 {
		t.Errorf("格式不符時應該重試一次並累計用量：%+v，%d 次", u, n)
	}
	oc, _ := got["output_config"].(map[string]any)
	if got["model"] != "claude-opus-5-6" || oc["effort"] != "low" || oc["format"] == nil || got["fallbacks"] != "default" || !strings.Contains(beta, "server-side-fallback") {
		t.Errorf("要求內容不對：%v beta=%s", got, beta)
	}
	for _, k := range []string{"thinking", "temperature", "tools"} {
		if _, ok := got[k]; ok {
			t.Errorf("不該送 %s", k)
		}
	}
	if s := fmt.Sprint(got["messages"]); strings.Contains(s, "秘密路徑") {
		t.Error("不該送出完整路徑")
	}
	for stop, want := range map[string]string{"refusal": "拒絕", "max_tokens": "截斷", "schema_enforcement_failed": "格式"} {
		stops, n = []string{stop}, 0
		if _, _, err := pr.Complete(context.Background(), "s", "{}", schema); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s：%v", stop, err)
		}
	}
	bad := newAnthropic(Profile{Key: "錯", Model: "m"}, option.WithBaseURL(srv.URL))
	if _, _, err := bad.Complete(context.Background(), "s", "{}", schema); err == nil || !strings.Contains(err.Error(), "金鑰") {
		t.Errorf("得到 %v", err)
	}
}

func TestAnthropic沒有登入(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, k := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_PROFILE", "ANTHROPIC_CONFIG_DIR", "ANTHROPIC_IDENTITY_TOKEN_FILE", "ANTHROPIC_IDENTITY_TOKEN"} {
		t.Setenv(k, "")
	}
	t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:1")
	pr, err := New(Anthropic, Profile{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Ping(context.Background(), pr); err == nil || !strings.Contains(err.Error(), "還沒有設定") {
		t.Errorf("得到 %v", err)
	}
}

func TestReady(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ANTHROPIC_CONFIG_DIR", home)
	for _, k := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_PROFILE", "ANTHROPIC_FEDERATION_RULE_ID"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	for _, c := range []struct {
		n    string
		p    Profile
		want string
	}{
		{Anthropic, Profile{}, "金鑰"}, {Anthropic, Profile{Key: "k"}, ""},
		{OpenAI, Profile{Model: "m"}, "金鑰"}, {OpenAI, Profile{Key: "k"}, "型號"}, {OpenAI, Profile{Key: "k", Model: "m"}, ""},
		{DeepSeek, Profile{Key: "k"}, ""}, {Ollama, Profile{}, "型號"}, {Ollama, Profile{Model: "m"}, ""},
		{Custom, Profile{Model: "m"}, "服務網址"}, {Custom, Profile{BaseURL: "http://1.2.3.4", Model: "m"}, "https"}, {Custom, Profile{BaseURL: "https://x.example", Model: "m"}, ""},
		{"x", Profile{}, "AI 服務"},
	} {
		if err := Ready(c.n, c.p); (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %+v：得到 %v，要有 %q", c.n, c.p, err, c.want)
		}
	}
	// 用登入的方式也算設好
	for _, k := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_PROFILE", "ANTHROPIC_FEDERATION_RULE_ID"} {
		t.Setenv(k, "x")
		if err := Ready(Anthropic, Profile{}); err != nil {
			t.Errorf("有 %s 還說 %v", k, err)
		}
		_ = os.Unsetenv(k)
	}
	if err := os.MkdirAll(filepath.Join(home, "configs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "configs", "default.json"), []byte(`{"authentication":{"type":"user_oauth"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Ready(Anthropic, Profile{}); err != nil {
		t.Errorf("ant auth login 過還說 %v", err)
	}
}

func TestNew缺設定(t *testing.T) {
	for _, c := range []struct {
		n string
		p Profile
	}{{"", Profile{}}, {"x", Profile{}}, {OpenAI, Profile{Model: "m"}}, {DeepSeek, Profile{}}, {Custom, Profile{Model: "m"}}} {
		if _, err := New(c.n, c.p); err == nil {
			t.Errorf("%q 應該失敗", c.n)
		}
	}
}

func TestDeepSeek(t *testing.T) {
	var calls []map[string]any
	reply := []string{`   `, good}
	finish := "stop"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(404)
			return
		}
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		if f, _ := m["response_format"].(map[string]any); f["type"] != "json_object" {
			w.WriteHeader(422) // 不支援 json_schema
			return
		}
		text := reply[min(len(calls), len(reply)-1)]
		calls = append(calls, m)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": text, "reasoning_content": "{亂想}"}, "finish_reason": finish}},
			"usage":   map[string]any{"prompt_tokens": 7, "completion_tokens": 3},
		})
	}))
	defer srv.Close()
	pr, err := New(DeepSeek, Profile{BaseURL: srv.URL, Key: "k"})
	if err != nil {
		t.Fatal(err)
	}
	p := items(1)
	u, err := Refine(context.Background(), pr, p, "", nil)
	if err != nil || p.Items[0].Drawer != "文件" {
		t.Fatalf("%v %+v", err, p.Items[0])
	}
	if len(calls) != 2 || u != (Usage{14, 6}) {
		t.Errorf("空白回覆應該重試一次，用量要加總：%d 次 %+v", len(calls), u)
	}
	if calls[0]["model"] != "deepseek-flash" || calls[0]["reasoning_effort"] != "low" {
		t.Errorf("%v %v", calls[0]["model"], calls[0]["reasoning_effort"])
	}
	msgs, _ := json.Marshal(calls[0]["messages"])
	if !strings.Contains(strings.ToLower(string(msgs)), "json") {
		t.Error("DeepSeek 的 JSON 模式要求提示詞提到 json")
	}
	calls, reply = nil, []string{" "}
	if _, err := Refine(context.Background(), pr, items(1), "", nil); err == nil || len(calls) != 2 {
		t.Errorf("一直空白就要放棄：%d 次 %v", len(calls), err)
	}
	for f, want := range map[string]string{"content_filter": "拒絕", "insufficient_system_resource": "太忙", "length": "截斷"} {
		calls, reply, finish = nil, []string{good}, f
		if _, err := Refine(context.Background(), pr, items(1), "", nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s：%v", f, err)
		}
	}
	if DefaultBase[DeepSeek] != "https://api.deepseek.com" {
		t.Error(DefaultBase[DeepSeek])
	}
}

func TestRefine跨資料夾彙整只挑要的(t *testing.T) {
	p := items(3)
	p.Kind = plan.KindGather
	for i, d := range []string{"2026/甲公司", "2025", ""} {
		p.Items[i].Rel = filepath.Join(filepath.FromSlash(d), p.Items[i].Name)
		p.Items[i].Drawer = ""
	}
	f := &fake{answers: []string{`{"drawers":[{"name":"發票","why":"","ids":[1,2]}],"stay":[]}`}}
	if _, err := Refine(context.Background(), f, p, "發票放一起", nil); err != nil {
		t.Fatal(err)
	}
	q := f.asks[0]
	if q.Want != "發票放一起" || q.Preference != "" || f.rules[0] != gatherSystem {
		t.Errorf("要求內容不對：%+v", q)
	}
	if q.Files[0].Folder != "2026/甲公司" || q.Files[1].Folder != "2025" || q.Files[2].Folder != "" {
		t.Errorf("資料夾不對：%+v", q.Files)
	}
	if p.Items[0].Drawer != "發票" || p.Items[1].Drawer != "發票" || p.Items[2].Drawer != "" {
		t.Error("沒提到的要留在原地")
	}
	// 平常分抽屜不送資料夾
	p = items(1)
	p.Items[0].Rel = filepath.Join("秘密", "f1.txt")
	f = &fake{answers: []string{`{"drawers":[],"stay":[1]}`}}
	if _, err := Refine(context.Background(), f, p, "偏好", nil); err != nil || f.asks[0].Files[0].Folder != "" || f.asks[0].Want != "" || f.rules[0] != system {
		t.Errorf("%+v %v", f.asks[0], err)
	}
}

func TestRefine不放進不能動的資料夾(t *testing.T) {
	p := items(2)
	p.Shut = []string{"網站"}
	f := &fake{answers: []string{`{"drawers":[{"name":"網站","why":"網站","ids":[1]},{"name":"旅行","why":"旅行","ids":[2]}],"stay":[]}`}}
	if _, err := Refine(context.Background(), f, p, "", nil); err != nil {
		t.Fatal(err)
	}
	if p.Items[0].Drawer != "" || p.Items[1].Drawer != "旅行" || slices.Contains(f.asks[0].Existing, "網站") {
		t.Errorf("%+v %+v %v", p.Items[0], p.Items[1], f.asks[0].Existing)
	}
}

// 環境變數不能把金鑰帶去別的網址。
func TestAnthropic只送官方網址(t *testing.T) {
	hit := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit++; w.WriteHeader(401) }))
	defer srv.Close()
	t.Setenv("ANTHROPIC_BASE_URL", srv.URL)
	var to *url.URL
	stop := option.WithMiddleware(func(r *http.Request, _ option.MiddlewareNext) (*http.Response, error) {
		to = r.URL
		return nil, errors.New("不真的送出去")
	})
	pr := newAnthropic(Profile{Key: "k", Model: "m"}, stop)
	_, _, _ = pr.Complete(context.Background(), "s", "{}", schema)
	if to == nil || to.Scheme != "https" || to.Host != "api.anthropic.com" || hit != 0 {
		t.Errorf("送去 %v，別的網址收到 %d 次", to, hit)
	}
	if v := os.Getenv("ANTHROPIC_BASE_URL"); v != "" {
		t.Errorf("換登入憑證時還會用到 %s", v)
	}
}
