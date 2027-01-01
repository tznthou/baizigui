package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"baizigui/internal/ai"
	"baizigui/internal/kind"
	"baizigui/internal/peek"
	"baizigui/internal/plan"
)

const (
	maxPeek  = 300  // 一次最多看幾個檔案的內容；本機模型看一個要好幾秒。畫面估費用也用它
	maxSeen  = 5000 // 最多記住幾個看過的檔案
	maxFails = 3    // 連續失敗幾次就不再試
)

// seenKey 認出同一個檔案、同一個型號。檔案改過或換了型號就重新看。
type seenKey struct {
	dev, ino uint64
	size     int64
	mod      time.Time
	model    string
}

// eyes 決定檔案內容可以交給誰看。預設只給這台電腦上的 Ollama；
// 要傳到別的地方，得是使用者在設定裡替「目前這個服務」同意過的。
func (s *Server) eyes(ctx context.Context, cfg Config) (pr ai.Provider, vision bool, model string, err error) {
	if cfg.PeekTo != "" {
		if cfg.PeekTo != cfg.Provider {
			return nil, false, "", errors.New("換了 AI 服務，要在設定裡重新選擇內容給誰看")
		}
		prof := cfg.Profiles[cfg.Provider]
		pr, err = ai.New(cfg.Provider, prof)
		return pr, true, cfg.Provider + "\n" + prof.BaseURL + "\n" + prof.Model, err
	}
	prof := cfg.Profiles[ai.Ollama]
	prof.Model = cfg.PeekModel
	pr, vision, err = ai.LocalEyes(ctx, prof)
	return pr, vision, ai.Ollama + "\n" + prof.BaseURL + "\n" + prof.Model, err
}

// look 看檔案內容，把摘要和建議檔名記在提案上。看不了的檔案維持只看檔名。
// 中途停下來時，看過的部分會留著。呼叫時要拿著 heavy。
func (s *Server) look(ctx context.Context, pg *progress, p *plan.Plan, pr ai.Provider, vision bool, model string) (notes []string, used ai.Usage, err error) {
	defer debug.FreeOSMemory()
	var list []*plan.Item
	private := 0
	for _, it := range p.Items {
		switch k := kind.Of(it.Name); {
		case peek.Private(it.Name):
			private++
		case k == kind.Media || k == kind.Archive || k == kind.Image && !vision:
		default:
			list = append(list, it)
		}
	}
	// 檔名看不出內容的先看，看到上限或使用者喊停時才划算。
	sort.SliceStable(list, func(i, j int) bool { return peek.Vague(list[i].Name) && !peek.Vague(list[j].Name) })
	if n := len(list) - maxPeek; n > 0 {
		notes = append(notes, fmt.Sprintf("內容一次最多看 %d 個，另外 %d 個只看檔名。", maxPeek, n))
		list = list[:maxPeek]
	}
	pg.total.Store(int64(len(list)))
	pg.reading.Store(true)
	defer pg.reading.Store(false)

	if len(s.seen) > maxSeen {
		s.seen = map[seenKey]ai.Seen{}
	}
	key := func(it *plan.Item) seenKey { return seenKey{it.Dev, it.Ino, it.Size, it.Mod, model} }
	saw, fails := 0, 0
	note := func(it *plan.Item, x ai.Seen) {
		it.About = x.About
		if n, err := plan.CleanFile(x.Name, it.Name); err == nil && plan.Fold(n) != plan.Fold(it.Name) {
			it.Suggest = n
		}
		saw++
	}
	shot := func(ctx context.Context, path string) ([]byte, string, error) {
		return picture(ctx, path, peek.Side, maxPeekDecode)
	}
	step := ai.ReadBatch(pr)
	var looks []ai.Look
	items := map[int]*plan.Item{}
	ask := func() error {
		if len(looks) == 0 {
			return nil
		}
		batch := looks
		looks = nil
		got, u, err := ai.Read(ctx, pr, batch)
		used.In += u.In
		used.Out += u.Out
		if errors.Is(err, ai.ErrNoVision) && vision {
			vision = false
			notes = append(notes, "這個型號看不懂圖片，圖片只看檔名。")
			var rest []ai.Look
			for _, l := range batch {
				if l.Image == nil {
					rest = append(rest, l)
				}
			}
			if len(rest) == 0 {
				return nil
			}
			got, u, err = ai.Read(ctx, pr, rest)
			used.In += u.In
			used.Out += u.Out
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if fails++; fails >= maxFails {
				return err
			}
			return nil
		}
		fails = 0
		for id, x := range got {
			it := items[id]
			note(it, x)
			if it.Ino != 0 { // 認不出身分的就不記，免得張冠李戴
				s.seen[key(it)] = x
			}
		}
		return nil
	}
	for i, it := range list {
		if err = ctx.Err(); err != nil {
			break
		}
		pg.now.Store(&it.Name)
		if x, ok := s.seen[key(it)]; ok && it.Ino != 0 {
			note(it, x)
		} else {
			sample, e := peek.Read(ctx, filepath.Join(p.Root, it.Rel), it, vision, shot)
			switch {
			case errors.Is(e, peek.ErrPrivate):
				private++
			case e == nil:
				l := ai.Look{ID: it.ID, Name: it.Name, Text: sample.Text}
				if sample.Image != nil {
					l.Image = &ai.Image{Mime: sample.Mime, Data: sample.Image}
				}
				looks, items[it.ID] = append(looks, l), it
			}
		}
		if len(looks) >= step || i == len(list)-1 {
			if err = ask(); err != nil {
				break
			}
		}
		if len(looks) == 0 { // 一次問好幾個時，問完才算看過
			pg.done.Store(int64(i + 1))
		}
	}
	if private > 0 {
		notes = append(notes, fmt.Sprintf("有 %d 個看起來是密碼、金鑰或設定檔，沒有看內容。", private))
	}
	sum := fmt.Sprintf("看了 %d 個檔案的內容。", saw)
	if saw < len(p.Items) {
		sum = fmt.Sprintf("看了 %d 個檔案的內容，其他只看檔名。", saw)
	}
	notes = append([]string{sum}, notes...)
	return notes, used, err
}

// enough 讓使用者不必等全部看完：停止看內容，用已經看過的繼續分。
func (s *Server) enough(w http.ResponseWriter, r *http.Request) {
	var in struct{ Job string }
	if !read(w, r, &in) {
		return
	}
	if p := s.prog.Load(); p != nil && p.job == in.Job {
		if stop := p.stop.Load(); stop != nil {
			(*stop)()
		}
	}
	reply(w, map[string]bool{"ok": true})
}

// testEyes 確認本機型號能不能看內容。
func (s *Server) testEyes(w http.ResponseWriter, r *http.Request) {
	var in struct{ Model string }
	if !read(w, r, &in) {
		return
	}
	s.mu.Lock()
	prof := s.cfg.Profiles[ai.Ollama]
	s.mu.Unlock()
	prof.Model = strings.TrimSpace(in.Model)
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	_, vision, err := ai.LocalEyes(ctx, prof)
	if err != nil {
		fail(w, http.StatusBadGateway, explain(err))
		return
	}
	reply(w, map[string]bool{"vision": vision})
}
