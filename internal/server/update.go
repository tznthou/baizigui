package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	releases  = "https://github.com/tznthou/baizigui/releases/"
	askEvery  = 24 * time.Hour
	askWithin = 8 * time.Second
)

// GitHub 把 latest 轉到最新一版的頁面，網址結尾就是版號。只收這個樣子的網址，其他一律當作沒問到。
var (
	reTag     = regexp.MustCompile(`^` + regexp.QuoteMeta(releases) + `tag/v(\d{1,4}\.\d{1,4}\.\d{1,4})$`)
	reVersion = regexp.MustCompile(`^\d{1,4}\.\d{1,4}\.\d{1,4}$`)
)

// askApart 再開一個自己去問，問完就結束。加密連線會讓系統載入好幾 MB 的東西，留在背景服務裡就還不回去了。
func askApart(ctx context.Context) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, askWithin+2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self, "-latest")
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(out))
	if !reVersion.MatchString(v) {
		return "", errors.New("看不懂回覆")
	}
	return v, nil
}

// AskLatest 問 GitHub 最新的版號。
func AskLatest() (string, error) { return askLatest(context.Background(), releases+"latest") }

// askLatest 問最新的版號。只看轉到哪裡，不跟過去、不下載，也不送出這台電腦的任何資料。
func askLatest(ctx context.Context, url string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, askWithin)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return "", err
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	m := reTag.FindStringSubmatch(resp.Header.Get("Location"))
	if m == nil {
		return "", errors.New("看不懂回覆")
	}
	return m[1], nil
}

// newer 比較 a 是不是比 b 新。看不懂的版號不算新。
func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	if len(x) != 3 || len(y) != 3 {
		return false
	}
	for i := range x {
		m, err1 := strconv.Atoi(x[i])
		n, err2 := strconv.Atoi(y[i])
		if err1 != nil || err2 != nil {
			return false
		}
		if m != n {
			return m > n
		}
	}
	return false
}

// update 回答有沒有新版。畫面打開時自動來問，一天最多真的連出去一次，也可以在設定裡關掉；
// 使用者自己按「看看有沒有新版」（now）時一定會去問。
func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Now  bool
		Skip string // 這一版不用再提醒
	}
	if !read(w, r, &in) {
		return
	}
	s.asking.Lock() // 兩個分頁同時打開，也只問一次
	defer s.asking.Unlock()
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()
	since := time.Since(cfg.AskedAt)
	if in.Now || !cfg.NoNews && in.Skip == "" && !s.asked && (since < 0 || since >= askEvery) {
		s.asked = true // 沒連上也不一直重試，下次打開再問
		v, err := s.latest(r.Context())
		if err != nil {
			if in.Now {
				fail(w, http.StatusBadGateway, "現在問不到有沒有新版，請檢查網路，或直接到下載頁看。")
				return
			}
		} else {
			cfg.Latest, cfg.AskedAt = v, time.Now()
		}
	}
	if in.Skip != "" && in.Skip == cfg.Latest {
		cfg.Skip = in.Skip
	}
	s.mu.Lock()
	if s.cfg.Latest != cfg.Latest || s.cfg.Skip != cfg.Skip || !s.cfg.AskedAt.Equal(cfg.AskedAt) {
		s.cfg.Latest, s.cfg.Skip, s.cfg.AskedAt = cfg.Latest, cfg.Skip, cfg.AskedAt
		_ = saveConfig(filepath.Join(s.opt.DataDir, "config.json"), s.cfg) // 存不起來只是下次再問一次
	}
	s.mu.Unlock()
	fresh := newer(cfg.Latest, s.opt.Version)
	reply(w, map[string]any{"latest": cfg.Latest, "newer": fresh, "tell": fresh && !cfg.NoNews && cfg.Skip != cfg.Latest})
}
