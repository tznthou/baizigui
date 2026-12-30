// Package server 是只給本機使用的 HTTP 介面。
package server

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"baizigui/internal/ai"
	"baizigui/internal/fsx"
	"baizigui/internal/guard"
	"baizigui/internal/kind"
	"baizigui/internal/mover"
	"baizigui/internal/picker"
	"baizigui/internal/plan"
	"baizigui/internal/scan"
)

//go:embed web
var webFS embed.FS

// Options 是啟動設定。
type Options struct {
	DataDir string
	Home    string
	Port    int
	Token   string
	Version string
	Quit    func()
}

// Server 保存目前掃描結果和提案。一次只服務一個人，所以只留最近的一份。
type Server struct {
	opt  Options
	host string
	mov  *mover.Mover
	mux  *http.ServeMux

	mu    sync.Mutex
	cfg   Config
	shots []*shot // 看過的資料夾，見 shelf.go
	sweep *time.Timer
	plans map[string]*plan.Plan
	draft draft
	codes map[string]time.Time
	seen  map[seenKey]ai.Seen // 看過的內容，只放記憶體，不寫進磁碟；拿著 heavy 才能用

	picking sync.Mutex                   // 選擇視窗一次只開一個
	picker  atomic.Pointer[http.Request] // 正在等選擇視窗的那個畫面
	ask     func(ctx context.Context, start string) (string, error)
	beat    time.Duration

	asking sync.Mutex // 問有沒有新版，一次只問一個；asked 也由它保護
	asked  bool
	latest func(ctx context.Context, url string) (string, error)
	launch func(path string) error // 用預設的程式打開檔案
	reveal func(path string) error // 在 Finder 或檔案總管裡選取

	heavy   sync.Mutex // 掃描、提案、搬動一次只做一件
	thumbs  chan struct{}
	prog    atomic.Pointer[progress]
	viewers atomic.Int32
	active  atomic.Int32
	last    atomic.Int64
}

const patience = 2 * time.Second

type progress struct {
	phase       string
	read        func() (done, total int64)
	flow        flow
	done, total atomic.Int64
	reading     atomic.Bool // 正在看內容
	now         atomic.Pointer[string]
	stop        atomic.Pointer[context.CancelFunc] // 不用看完了
	job         string                             // 畫面自己取的編號，兩個分頁才不會看到對方的進度
	over        atomic.Bool                        // 做完了，留著讓畫面讀最後一次
}

// New 建立伺服器。
func New(opt Options) (*Server, error) {
	m, err := mover.New(filepath.Join(opt.DataDir, "history"))
	if err != nil {
		return nil, err
	}
	m.Closed = func(dir string) string {
		if filepath.Base(dir) == plan.Hold { // 自己開的，裡面放什麼都不代表它是程式
			return ""
		}
		return guard.Closed(dir, opt.Home)
	}
	s := &Server{
		opt:    opt,
		host:   fmt.Sprintf("127.0.0.1:%d", opt.Port),
		mov:    m,
		cfg:    loadConfig(filepath.Join(opt.DataDir, "config.json")),
		plans:  map[string]*plan.Plan{},
		codes:  map[string]time.Time{},
		seen:   map[seenKey]ai.Seen{},
		thumbs: make(chan struct{}, 2),
		ask:    picker.Pick,
		beat:   pickBeat,
		latest: askLatest,
		launch: launch,
		reveal: show,
	}
	s.last.Store(time.Now().UnixNano())
	s.routes()
	return s, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// NewToken 產生這次執行專用的通行碼。
func NewToken() string { return randomHex(32) }

func (s *Server) routes() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.index)
	mux.HandleFunc("GET /app.js", s.asset("app.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /flow.js", s.asset("flow.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /setup.js", s.asset("setup.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /app.css", s.asset("app.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) { reply(w, map[string]bool{"ok": true}) })
	mux.HandleFunc("POST /api/launch", s.newEntry)
	mux.HandleFunc("POST /api/enter", s.enter)
	mux.HandleFunc("GET /api/alive", s.alive)
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("GET /api/progress", s.progress)
	mux.HandleFunc("POST /api/scan", s.scan)
	mux.HandleFunc("GET /api/find", s.find)
	mux.HandleFunc("GET /api/map", s.viewMap)
	mux.HandleFunc("POST /api/folders", s.folders)
	mux.HandleFunc("POST /api/pick", s.pick)
	mux.HandleFunc("POST /api/plan", s.makePlan)
	mux.HandleFunc("POST /api/clean", s.makeClean)
	mux.HandleFunc("GET /api/draft", s.readDraft)
	mux.HandleFunc("POST /api/draft", s.saveDraft)
	mux.HandleFunc("POST /api/apply", s.apply)
	mux.HandleFunc("POST /api/undo", s.undo)
	mux.HandleFunc("GET /api/history", s.history)
	mux.HandleFunc("GET /api/thumb", s.thumb)
	mux.HandleFunc("POST /api/reveal", s.showPath)
	mux.HandleFunc("POST /api/open", s.open)
	mux.HandleFunc("POST /api/update", s.update)
	mux.HandleFunc("POST /api/settings", s.settings)
	mux.HandleFunc("POST /api/models", s.models)
	mux.HandleFunc("POST /api/test", s.testAI)
	mux.HandleFunc("POST /api/enough", s.enough)
	mux.HandleFunc("POST /api/eyes", s.testEyes)
	mux.HandleFunc("POST /api/quit", s.quit)
	s.mux = mux
}

// ServeHTTP 先擋掉不是自己畫面發出的要求，再分派。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src blob: data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")

	if r.Host != s.host { // 擋 DNS rebinding
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != "http://"+s.host {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// 畫面本身沒有任何個人資料，不用通行碼；資料都在 /api/ 後面。
	switch r.URL.Path {
	case "/", "/app.js", "/flow.js", "/setup.js", "/app.css", "/api/enter":
		s.mux.ServeHTTP(w, r)
		return
	}
	if !s.authed(r) {
		fail(w, http.StatusUnauthorized, "請從百子櫃 App 重新開啟。")
		return
	}
	s.last.Store(time.Now().UnixNano())
	s.active.Add(1)
	defer func() {
		s.active.Add(-1)
		s.last.Store(time.Now().UnixNano())
	}()
	s.mux.ServeHTTP(w, r)
}

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// authed 只認標頭裡的通行碼。不用 cookie：cookie 不分連接埠，
// 使用者打開同一台電腦上別的網站（127.0.0.1 的其他連接埠）時，瀏覽器會把它一起送過去。
func (s *Server) authed(r *http.Request) bool {
	return same(r.Header.Get("X-Baizi-Token"), s.opt.Token)
}

// newEntry 換一張只能用一次、60 秒內有效的入場券，長期通行碼就不必出現在網址裡。
func (s *Server) newEntry(w http.ResponseWriter, r *http.Request) {
	reply(w, map[string]string{"url": s.EntryURL()})
}

// EntryURL 產生一次性的開啟網址。
func (s *Server) EntryURL() string {
	code := randomHex(16)
	s.mu.Lock()
	now := time.Now()
	for k, t := range s.codes {
		if now.After(t) {
			delete(s.codes, k)
		}
	}
	s.codes[code] = now.Add(time.Minute)
	s.mu.Unlock()
	return "http://" + s.host + "/#c=" + code // 放在 # 後面，瀏覽器不會把它送出去或寫進 Referer
}

// enter 用入場券換通行碼。
func (s *Server) enter(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code string }
	if !read(w, r, &in) {
		return
	}
	s.mu.Lock()
	exp, ok := s.codes[in.Code]
	delete(s.codes, in.Code)
	s.mu.Unlock()
	if !ok || time.Now().After(exp) {
		fail(w, http.StatusUnauthorized, "這個連結已經用過或過期了，請從百子櫃 App 重新開啟。")
		return
	}
	reply(w, map[string]string{"token": s.opt.Token})
}

// Idle 回傳沒有人在看、也沒有工作在跑的時間。
func (s *Server) Idle() time.Duration {
	if s.viewers.Load() > 0 || s.active.Load() > 0 {
		return 0
	}
	return time.Since(time.Unix(0, s.last.Load()))
}

// 瀏覽器對同一個主機最多開 6 條連線，所有分頁共用。長連線太多，其他操作就全部卡住。
const maxAlive = 2

// alive 是一條長連線，讓伺服器知道畫面還開著；畫面關掉一陣子後程式就自己結束。
func (s *Server) alive(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no stream", http.StatusInternalServerError)
		return
	}
	defer s.viewers.Add(-1)
	if s.viewers.Add(1) > maxAlive {
		w.WriteHeader(http.StatusNoContent) // 畫面會過一陣子再來問，這樣也算還開著
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "ok")
	fl.Flush()
	t := time.NewTicker(25 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
			if _, err := fmt.Fprintln(w, "ok"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	s.asset("index.html", "text/html; charset=utf-8")(w, r)
}

func (s *Server) asset(name, ctype string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := webFS.ReadFile("web/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", ctype)
		_, _ = w.Write(b)
	}
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func read(w http.ResponseWriter, r *http.Request, v any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		fail(w, http.StatusUnsupportedMediaType, "要求的格式不對")
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "要求的格式不對")
		return false
	}
	return true
}

func explain(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "已取消"
	case errors.Is(err, context.DeadlineExceeded):
		return "等太久了，請再試一次"
	case errors.Is(err, fs.ErrPermission):
		return denied
	case errors.Is(err, fs.ErrNotExist):
		return "找不到這個資料夾"
	}
	return err.Error()
}

type place struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	var places []place
	for _, p := range usual(s.opt.Home) {
		// 只看存不存在，不讀內容，免得一開啟就跳出一排權限詢問。
		if fi, err := os.Lstat(p.Path); err == nil && fi.IsDir() {
			places = append(places, p)
		}
	}
	s.mu.Lock()
	cfg := s.publicConfig()
	s.mu.Unlock()
	reply(w, map[string]any{"places": places, "home": s.opt.Home, "settings": cfg, "version": s.opt.Version, "os": runtime.GOOS, "sep": string(filepath.Separator)})
}

func (s *Server) publicConfig() map[string]any {
	profiles := map[string]any{}
	for _, n := range ai.Names {
		p := s.cfg.Profiles[n]
		base, model := p.BaseURL, p.Model
		if base == "" {
			base = ai.DefaultBase[n]
		}
		if model == "" {
			model = ai.DefaultModel[n]
		}
		need := "" // 還缺什麼，畫面要在動手前就說
		if err := ai.Ready(n, p); err != nil {
			need = err.Error()
		}
		profiles[n] = map[string]any{"baseURL": base, "model": model, "hasKey": p.Key != "", "need": need}
	}
	return map[string]any{"useAI": s.cfg.UseAI, "still": s.cfg.Still, "provider": s.cfg.Provider, "preference": s.cfg.Preference, "want": s.cfg.Want, "profiles": profiles,
		"peek": s.cfg.Peek, "peekModel": s.cfg.PeekModel, "peekTo": s.cfg.PeekTo, "noNews": s.cfg.NoNews}
}

// begin 開始一件重工作。剛按取消時，上一件可能還在收尾，所以先等一下再說不行。
func (s *Server) begin(w http.ResponseWriter, r *http.Request, p *progress) bool {
	for end := time.Now().Add(patience); !s.heavy.TryLock(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			fail(w, http.StatusConflict, "上一件工作還沒做完")
			return false
		}
	}
	p.job = r.Header.Get("X-Baizi-Job")
	s.prog.Store(p)
	return true
}

func (s *Server) end() {
	if p := s.prog.Load(); p != nil {
		p.over.Store(true)
	}
	s.heavy.Unlock()
}

func (s *Server) progress(w http.ResponseWriter, r *http.Request) {
	p := s.prog.Load()
	if p == nil || p.job != r.URL.Query().Get("job") {
		reply(w, map[string]any{"phase": ""})
		return
	}
	done := p.over.Load() // 先看做完了沒，再讀內容，才不會漏掉最後幾筆
	a, b := p.read()
	after, _ := strconv.Atoi(r.URL.Query().Get("after"))
	kinds, events := p.flow.since(after)
	phase, now := p.phase, ""
	if p.reading.Load() {
		phase = "read"
		if n := p.now.Load(); n != nil {
			now = *n
		}
	}
	reply(w, map[string]any{"phase": phase, "a": a, "b": b, "now": now, "kinds": kinds, "flow": events, "done": done})
	if done {
		s.prog.CompareAndSwap(p, nil) // 最後一次也讀完了，放掉
	}
}

// resolve 把使用者給的路徑變成真正的絕對路徑。
func (s *Server) resolve(raw string) (string, error) {
	// 打字和貼上時常多帶空白，但資料夾名稱自己也可能用空白結尾，真的有這個資料夾就照原樣。
	if _, err := os.Lstat(raw); err != nil || !filepath.IsAbs(raw) {
		raw = tidyPath(strings.TrimSpace(raw))
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, "~"+string(filepath.Separator)) {
		raw = filepath.Join(s.opt.Home, strings.TrimPrefix(raw, "~"))
	}
	if !filepath.IsAbs(raw) {
		return "", errors.New("請輸入完整路徑，例如 " + filepath.Join(s.opt.Home, "Downloads"))
	}
	p, err := fsx.Resolve(raw)
	if err != nil {
		return "", err
	}
	if !utf8.ValidString(p) {
		return "", errors.New("這個資料夾的名稱不是 UTF-8，沒辦法記錄復原位置，所以不處理")
	}
	fi, err := os.Stat(p)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", errors.New("這是檔案，不是資料夾")
	}
	return p, nil
}

func (s *Server) scan(w http.ResponseWriter, r *http.Request) {
	var in struct{ Path string }
	if !read(w, r, &in) {
		return
	}
	root, err := s.resolve(in.Path)
	if err != nil {
		fail(w, http.StatusBadRequest, explain(err))
		return
	}
	pr := &scan.Progress{}
	if !s.begin(w, r, &progress{phase: "scan", read: func() (int64, int64) { return pr.Files.Load(), pr.Bytes.Load() }}) {
		return
	}
	defer s.end()
	guarded := make(chan string, 1) // 檔案很多時這要把資料夾讀一遍，和掃描一起做才不會多等
	go func() { guarded <- guard.Reason(root, s.opt.Home) }()
	t, err := scan.Run(r.Context(), root, pr)
	if err != nil {
		fail(w, http.StatusBadRequest, explain(err))
		return
	}
	why := <-guarded
	s.remember(root, t.Pack(), why)
	s.tidy()
	reply(w, s.describe(root, t, why))
}

func (s *Server) viewMap(w http.ResponseWriter, r *http.Request) {
	path, err := s.resolve(r.URL.Query().Get("path"))
	if err != nil {
		fail(w, http.StatusBadRequest, explain(err))
		return
	}
	d, at, known := s.recall(path)
	if r.URL.Query().Has("cached") { // 只問記不記得，不記得就讓畫面自己決定要不要掃
		if d == nil {
			reply(w, map[string]any{})
			return
		}
		m := s.describe(path, d, s.whyNot(path))
		m["stale"] = time.Since(at) > freshFor
		reply(w, m)
		return
	}
	if !known {
		s.mu.Lock()
		none := len(s.shots) == 0
		s.mu.Unlock()
		if none {
			fail(w, http.StatusConflict, "還沒有掃描")
			return
		}
		fail(w, http.StatusBadRequest, "這個位置不在看過的範圍裡")
		return
	}
	if d == nil {
		if d, err = scan.Run(r.Context(), path, nil); err != nil {
			fail(w, http.StatusBadRequest, explain(err))
			return
		}
	}
	reply(w, s.describe(path, d, guard.Reason(path, s.opt.Home)))
}

type tile struct {
	Name  string `json:"name"`
	Path  string `json:"path,omitempty"`
	Size  int64  `json:"size"`
	Kind  string `json:"kind"`
	Dir   bool   `json:"dir,omitempty"`
	Files int64  `json:"files,omitempty"`
	Pkg   bool   `json:"pkg,omitempty"`
	Lock  bool   `json:"lock,omitempty"`
	Rest  bool   `json:"rest,omitempty"`
}

const maxTiles = 60

func (s *Server) describe(path string, d *scan.Dir, why string) map[string]any {
	tiles := []tile{}
	for _, c := range d.Dirs {
		tiles = append(tiles, tile{Name: c.Name, Path: filepath.Join(path, c.Name), Size: c.Size, Kind: c.Main().String(), Dir: true, Files: c.Files, Pkg: c.Opaque, Lock: c.Denied})
	}
	for _, f := range d.Top {
		tiles = append(tiles, tile{Name: f.Name, Path: filepath.Join(path, f.Name), Size: f.Size, Kind: f.Kind.String()})
	}
	sortTiles(tiles)
	restN, rest := d.RestN, d.Rest
	if len(tiles) > maxTiles {
		for _, t := range tiles[maxTiles:] {
			rest += t.Size
			if t.Dir {
				restN += max(t.Files, 1)
			} else {
				restN++
			}
		}
		tiles = tiles[:maxTiles]
	}
	if restN > 0 {
		tiles = append(tiles, tile{Name: fmt.Sprintf("其餘 %d 個檔案", restN), Size: rest, Kind: kind.Other.String(), Rest: true, Files: restN})
	}
	kinds := map[string]int64{}
	for i, v := range d.Kinds {
		kinds[kind.Kind(i).String()] = v
	}
	loose := int64(len(d.Top)) + d.RestN
	return map[string]any{
		"path": path, "size": d.Size, "files": d.Files, "loose": loose, "tiles": tiles, "kinds": kinds,
		"guard": why,
	}
}

func sortTiles(t []tile) {
	sort.SliceStable(t, func(i, j int) bool { return t[i].Size > t[j].Size })
}

func (s *Server) target(w http.ResponseWriter, raw string) (string, bool) {
	p, err := s.resolve(raw)
	if err != nil {
		fail(w, http.StatusBadRequest, explain(err))
		return "", false
	}
	if why := guard.Reason(p, s.opt.Home); why != "" {
		fail(w, http.StatusForbidden, why)
		return "", false
	}
	return p, true
}

// folders 列出可以一起彙整的子資料夾，讓使用者自己勾。
func (s *Server) folders(w http.ResponseWriter, r *http.Request) {
	var in struct{ Path string }
	if !read(w, r, &in) {
		return
	}
	root, ok := s.target(w, in.Path)
	if !ok {
		return
	}
	pr := &plan.Progress{}
	if !s.begin(w, r, &progress{phase: "scan", read: func() (int64, int64) { return pr.Files.Load(), pr.Bytes.Load() }}) {
		return
	}
	defer s.end()
	rows, more, err := plan.Folders(r.Context(), root, s.opt.Home, pr)
	if err != nil {
		fail(w, http.StatusBadRequest, explain(err))
		return
	}
	if rows == nil {
		rows = []plan.Folder{}
	}
	s.tidy()
	reply(w, map[string]any{"path": root, "folders": rows, "more": more, "max": plan.MaxItems})
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if rs := []rune(s); len(rs) > 1000 {
		return string(rs[:1000])
	}
	return s
}

func (s *Server) makePlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path       string
		UseAI      bool
		Peek       bool
		Preference string
		Want       string      // 跨資料夾彙整時，想把什麼收在一起
		Picks      []plan.Pick // 有勾資料夾就是跨資料夾彙整
	}
	if !read(w, r, &in) {
		return
	}
	in.Preference, in.Want = clip(in.Preference), clip(in.Want)
	gather := len(in.Picks) > 0
	if gather && in.Want == "" {
		fail(w, http.StatusBadRequest, "先寫想把什麼收在一起，AI 才知道要挑哪些檔案。")
		return
	}
	root, ok := s.target(w, in.Path)
	if !ok {
		return
	}
	pg := &progress{phase: "plan"}
	pg.read = func() (int64, int64) { return pg.done.Load(), pg.total.Load() }
	if !s.begin(w, r, pg) {
		return
	}
	defer s.end()
	var p *plan.Plan
	var err error
	if gather {
		p, err = plan.Gather(r.Context(), root, s.opt.Home, in.Picks)
	} else {
		p, err = plan.Sort(r.Context(), root, s.opt.Home)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, explain(err))
		return
	}
	out := map[string]any{"plan": p}
	pg.flow.pileItems(p.Items)
	told := 0 // 已經告訴畫面的檔案數
	if (in.UseAI || gather) && len(p.Items) > 0 {
		pref := in.Preference
		s.mu.Lock()
		if s.cfg.Peek = in.Peek; gather {
			pref, s.cfg.Want = in.Want, in.Want
		} else {
			s.cfg.Preference = in.Preference
		}
		_ = saveConfig(filepath.Join(s.opt.DataDir, "config.json"), s.cfg)
		cfg := s.cfg
		cfg.Profiles = maps.Clone(cfg.Profiles)
		s.mu.Unlock()
		var pr ai.Provider
		var u ai.Usage
		by := cfg.Provider
		if in.Peek {
			// 看過內容的摘要會跟著問題送出，所以接下來分抽屜也交給同一個模型，不能換回別的服務。
			eyes, vision, model, err := s.eyes(r.Context(), cfg)
			if err == nil {
				by = cmp.Or(cfg.PeekTo, ai.Ollama)
				ctx, stop := context.WithCancel(r.Context())
				pg.stop.Store(&stop)
				pr = eyes
				var notes []string
				notes, u, err = s.look(ctx, pg, p, pr, vision, model)
				p.Notes = append(p.Notes, notes...)
				stop()
				if errors.Is(err, context.Canceled) {
					err = nil // 使用者說夠了；整個取消的話下面會處理
				}
			}
			if err != nil {
				out["peekError"] = explain(err)
			}
			pg.done.Store(0)
			pg.total.Store(0)
		}
		if pr == nil {
			pr, err = ai.New(cfg.Provider, cfg.Profiles[cfg.Provider])
		}
		if err == nil && r.Context().Err() == nil {
			var more ai.Usage
			more, err = ai.Refine(r.Context(), pr, p, pref, func(a, b int) {
				pg.done.Store(int64(a))
				pg.total.Store(int64(b))
				if !gather { // 彙整還要挑掉重複的，等收尾完再播
					pg.flow.addItems(p.Items[told:a])
					told = a
				}
			})
			u.In += more.In
			u.Out += more.Out
		}
		if r.Context().Err() != nil {
			fail(w, http.StatusBadRequest, "已取消")
			return
		}
		out["usage"], out["by"] = u, ai.Titles[by]                                         // 畫面要說清楚是誰分的
		out["who"], out["model"] = by, cmp.Or(cfg.Profiles[by].Model, ai.DefaultModel[by]) // 換算花了多少錢
		if err != nil {
			out["aiError"] = explain(err)
		}
		if gather {
			// 彙整沒有內建規則可以退：AI 一個都沒挑到就失敗的話，直接說原因
			if err != nil && !slices.ContainsFunc(p.Items, func(it *plan.Item) bool { return it.Source == "ai" }) {
				fail(w, http.StatusBadGateway, explain(err))
				return
			}
			if err := p.Settle(r.Context()); err != nil {
				fail(w, http.StatusBadRequest, explain(err))
				return
			}
		}
	}
	pg.flow.addItems(p.Items[told:])
	s.keep(p, out)
	reply(w, out)
}

func (s *Server) makeClean(w http.ResponseWriter, r *http.Request) {
	var in struct{ Path string }
	if !read(w, r, &in) {
		return
	}
	root, ok := s.target(w, in.Path)
	if !ok {
		return
	}
	pr := &plan.Progress{}
	pg := &progress{phase: "clean", read: func() (int64, int64) { return pr.Files.Load(), pr.Bytes.Load() }}
	if !s.begin(w, r, pg) {
		return
	}
	defer s.end()
	p, err := plan.Clean(r.Context(), root, s.opt.Home, time.Now(), pr)
	if err != nil {
		fail(w, http.StatusBadRequest, explain(err))
		return
	}
	pg.flow.pileItems(p.Items)
	pg.flow.addItems(p.Items)
	out := map[string]any{"plan": p}
	s.keep(p, out)
	debug.FreeOSMemory()
	reply(w, out)
}

func (s *Server) apply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Plan  string
		Moves []mover.Move
	}
	if !read(w, r, &in) {
		return
	}
	pg := &progress{phase: "apply", read: func() (int64, int64) { return 0, 0 }}
	if !s.begin(w, r, pg) {
		return
	}
	defer s.end()
	s.mu.Lock()
	p := s.plans[in.Plan]
	s.mu.Unlock()
	if p == nil {
		fail(w, http.StatusConflict, "這份提案已經過期，請重新產生")
		return
	}
	if why := guard.Reason(p.Root, s.opt.Home); why != "" {
		fail(w, http.StatusForbidden, why)
		return
	}
	pg.flow.pile(pileOf(p, in.Moves))
	defer s.forget()
	res, err := s.mov.ApplyWatch(p, in.Moves, pg.flow.moved)
	if res != nil {
		s.mu.Lock()
		s.drop(in.Plan) // 同一份提案不能套用兩次
		s.mu.Unlock()
	}
	if err != nil {
		msg := explain(err)
		if res != nil && res.Moved > 0 {
			msg += fmt.Sprintf("（已搬 %d 個，可以在紀錄裡復原）", res.Moved)
		}
		fail(w, http.StatusBadRequest, msg)
		return
	}
	reply(w, res)
}

func (s *Server) undo(w http.ResponseWriter, r *http.Request) {
	var in struct{ Batch string }
	if !read(w, r, &in) {
		return
	}
	pg := &progress{phase: "undo", read: func() (int64, int64) { return 0, 0 }}
	if !s.begin(w, r, pg) {
		return
	}
	defer s.end()
	defer s.forget()
	res, err := s.mov.UndoWatch(in.Batch, pg.flow.moved)
	if err != nil {
		fail(w, http.StatusBadRequest, explain(err))
		return
	}
	reply(w, res)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	h, more, err := s.mov.History(30, r.URL.Query().Get("before"))
	if err != nil {
		fail(w, http.StatusInternalServerError, explain(err))
		return
	}
	reply(w, map[string]any{"batches": h, "more": more})
}

func (s *Server) item(id, item string) (*plan.Plan, *plan.Item) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.plans[id]
	if p == nil {
		return nil, nil
	}
	for _, it := range p.Items {
		if strconv.Itoa(it.ID) == item {
			return p, it
		}
	}
	return nil, nil
}

func (s *Server) thumb(w http.ResponseWriter, r *http.Request) {
	p, it := s.item(r.URL.Query().Get("plan"), r.URL.Query().Get("id"))
	if it == nil {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(p.Root, it.Rel)
	fi, err := os.Lstat(path)
	if err != nil || !it.Same(path, fi) || fsx.Dataless(fi) {
		http.NotFound(w, r)
		return
	}
	select {
	case s.thumbs <- struct{}{}:
		defer func() { <-s.thumbs }()
	case <-r.Context().Done():
		return
	}
	b, ctype, err := thumbnail(r.Context(), path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "private, max-age=600")
	_, _ = w.Write(b)
}

func (s *Server) showPath(w http.ResponseWriter, r *http.Request) {
	var in struct{ Path string }
	if !read(w, r, &in) {
		return
	}
	if !filepath.IsAbs(in.Path) {
		fail(w, http.StatusBadRequest, "路徑不對")
		return
	}
	if _, err := os.Lstat(in.Path); err != nil {
		fail(w, http.StatusBadRequest, "檔案已經不在這裡了")
		return
	}
	if err := s.reveal(in.Path); err != nil {
		fail(w, http.StatusInternalServerError, "沒辦法在檔案管理員裡顯示這個檔案")
		return
	}
	reply(w, map[string]bool{"ok": true})
}

// open 讓使用者搬之前先看看是什麼檔案。只認提案裡的編號，不收路徑。
// 一般的文件、圖片和影音用預設的程式打開；其他的只顯示在哪裡，才不會按一下就執行到下載來的程式。
func (s *Server) open(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Plan string
		ID   int
	}
	if !read(w, r, &in) {
		return
	}
	p, it := s.item(in.Plan, strconv.Itoa(in.ID))
	if it == nil {
		fail(w, http.StatusConflict, "這份提案已經過期，請重新產生")
		return
	}
	path := filepath.Join(p.Root, it.Rel)
	// 提案之後可能被換成捷徑，那就不是使用者看到的那個檔案了
	if fi, err := os.Lstat(path); err != nil || !fsx.Regular(path, fi) {
		fail(w, http.StatusBadRequest, "檔案已經不在這裡了")
		return
	}
	do, bad := s.launch, "打不開這個檔案，可能沒有能開它的程式"
	if !it.View {
		do, bad = s.reveal, "沒辦法在檔案管理員裡顯示這個檔案"
	}
	if err := do(path); err != nil {
		fail(w, http.StatusInternalServerError, bad)
		return
	}
	reply(w, map[string]bool{"ok": true})
}

type settingsIn struct {
	UseAI    bool
	Still    bool
	Provider string
	BaseURL  string
	Model    string
	Key      string
	ClearKey bool

	PeekOut   bool // 把內容傳給上面選的服務
	PeekModel string

	NoNews bool

	Others []settingsIn // 同一次打開設定時，也改過的其他服務
}

// merged 套用輸入值。換了服務網址卻沒給新金鑰時，舊金鑰會作廢，不會被送到新的網址。
func (s *Server) merged(in settingsIn) (ai.Profile, error) {
	if !slices.Contains(ai.Names, in.Provider) {
		return ai.Profile{}, errors.New("不支援這個 AI 服務")
	}
	old := s.cfg.Profiles[in.Provider]
	p := ai.Profile{BaseURL: strings.TrimSpace(in.BaseURL), Model: strings.TrimSpace(in.Model), Key: strings.TrimSpace(in.Key)}
	if in.Provider == ai.Anthropic {
		p.BaseURL = ""
	} else {
		if p.BaseURL == "" {
			p.BaseURL = ai.DefaultBase[in.Provider]
		}
		if err := ai.CheckBase(p.BaseURL); err != nil {
			return ai.Profile{}, err
		}
	}
	if p.Key == "" && !in.ClearKey && p.BaseURL == old.BaseURL {
		p.Key = old.Key
	}
	return p, nil
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	var in settingsIn
	if !read(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.merged(in)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	others := map[string]ai.Profile{} // 全部檢查過才存，不會只存一半
	for _, o := range in.Others {
		q, err := s.merged(o)
		if err != nil {
			fail(w, http.StatusBadRequest, cmp.Or(ai.Titles[o.Provider], "其他服務")+"："+err.Error())
			return
		}
		others[o.Provider] = q
	}
	maps.Copy(s.cfg.Profiles, others)
	s.cfg.UseAI, s.cfg.Still, s.cfg.Provider, s.cfg.NoNews = in.UseAI, in.Still, in.Provider, in.NoNews
	s.cfg.Profiles[in.Provider] = p
	s.cfg.PeekModel, s.cfg.PeekTo = strings.TrimSpace(in.PeekModel), ""
	if in.PeekOut {
		s.cfg.PeekTo = in.Provider // 只算同意這一個；換服務要重新同意
	}
	if err := saveConfig(filepath.Join(s.opt.DataDir, "config.json"), s.cfg); err != nil {
		fail(w, http.StatusInternalServerError, "設定存不起來："+err.Error())
		return
	}
	reply(w, s.publicConfig())
}

func (s *Server) trial(w http.ResponseWriter, r *http.Request) (ai.Provider, bool) {
	var in settingsIn
	if !read(w, r, &in) {
		return nil, false
	}
	s.mu.Lock()
	p, err := s.merged(in)
	s.mu.Unlock()
	if err == nil {
		var pr ai.Provider
		if pr, err = ai.New(in.Provider, p); err == nil {
			return pr, true
		}
	}
	fail(w, http.StatusBadRequest, err.Error())
	return nil, false
}

func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	pr, ok := s.trial(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	m, err := pr.Models(ctx)
	if err != nil {
		fail(w, http.StatusBadGateway, explain(err))
		return
	}
	reply(w, m)
}

func (s *Server) testAI(w http.ResponseWriter, r *http.Request) {
	pr, ok := s.trial(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	if err := ai.Ping(ctx, pr); err != nil {
		fail(w, http.StatusBadGateway, explain(err))
		return
	}
	reply(w, map[string]bool{"ok": true})
}

func (s *Server) quit(w http.ResponseWriter, r *http.Request) {
	if !s.heavy.TryLock() {
		fail(w, http.StatusConflict, "還有工作在進行，做完再結束")
		return
	}
	s.heavy.Unlock()
	reply(w, map[string]bool{"ok": true})
	if s.opt.Quit != nil {
		go s.opt.Quit()
	}
}

func (s *Server) find(w http.ResponseWriter, r *http.Request) {
	path, err := s.resolve(r.URL.Query().Get("path"))
	if err != nil {
		fail(w, http.StatusBadRequest, explain(err))
		return
	}
	hits, n, seen := scan.Find(r.Context(), path, r.URL.Query().Get("q"))
	out := []map[string]any{}
	for _, h := range hits {
		out = append(out, map[string]any{"rel": h.Rel, "path": filepath.Join(path, h.Rel), "dir": h.Dir, "pkg": h.Dir && kind.IsPackage(h.Rel), "size": h.Size, "kind": kind.Of(h.Rel).String(), "view": !h.Dir && kind.Viewable(h.Rel)})
	}
	s.tidy()
	reply(w, map[string]any{"hits": out, "total": n, "seen": seen})
}
