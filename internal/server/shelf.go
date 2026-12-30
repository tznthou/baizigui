package server

import (
	"path/filepath"
	"runtime/debug"
	"slices"
	"time"

	"baizigui/internal/guard"
	"baizigui/internal/scan"
)

// 記住最近看過的資料夾，切回去時先拿來顯示，畫面同時在背景重掃。
// 只放記憶體，不寫進磁碟。最近用的那份一定留著，其他的加起來不超過上限。
const (
	shelfBytes = 2 << 20
	shelfCount = 12
	freshFor   = 2 * time.Second // 剛掃完的不必馬上再掃一次
)

type shot struct {
	root     string
	tree     scan.Pack
	why      string // 掃描當時不能整理的原因，只用來顯示；真的要整理時會重新判斷
	at, used time.Time
}

// remember 收下剛掃好的結果，超過上限就丟掉最久沒用的。
func (s *Server) remember(root string, t scan.Pack, why string) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shots = slices.DeleteFunc(s.shots, func(x *shot) bool { return x.root == root })
	s.shots = slices.Insert(s.shots, 0, &shot{root, t, why, now, now}) // 時間一樣時，新的排前面
	slices.SortStableFunc(s.shots, func(a, b *shot) int { return b.used.Compare(a.used) })
	var sum int64
	for i, x := range s.shots {
		if i == 0 {
			continue
		}
		if sum += x.tree.Size(); sum > shelfBytes || i >= shelfCount {
			clear(s.shots[i:])
			s.shots = s.shots[:i]
			break
		}
	}
}

// recall 找出這個位置最新的結果。看過上層的話，也能從上層的結果裡找。
// known 表示這個位置在看過的範圍裡，只是細節省略了。
func (s *Server) recall(path string) (d *scan.Dir, at time.Time, known bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var hit *shot
	for _, x := range s.shots {
		rel, err := filepath.Rel(x.root, path)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		known = true
		if f := x.tree.Find(rel); f != nil && !f.Opaque && !f.Denied && (hit == nil || x.at.After(hit.at)) {
			d, hit = f, x
		}
	}
	if hit == nil {
		return nil, time.Time{}, known
	}
	hit.used = time.Now()
	return d, hit.at, true
}

// whyNot 回傳這個位置不能整理的原因，掃過的就用當時的答案：檔案很多時，重新判斷要把整個資料夾讀一遍。
func (s *Server) whyNot(path string) string {
	s.mu.Lock()
	for _, x := range s.shots {
		if x.root == path {
			defer s.mu.Unlock()
			return x.why
		}
	}
	s.mu.Unlock()
	return guard.Reason(path, s.opt.Home)
}

// forget 在搬過檔案之後呼叫：記住的大小和數量都不準了。
func (s *Server) forget() {
	s.mu.Lock()
	s.shots = nil
	s.mu.Unlock()
}

// tidy 過一下再把用完的記憶體還給系統，不讓使用者等。
func (s *Server) tidy() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sweep == nil {
		s.sweep = time.AfterFunc(time.Second/2, debug.FreeOSMemory)
		return
	}
	s.sweep.Reset(time.Second / 2)
}
