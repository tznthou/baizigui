package server

import (
	"net/http"
	"os"
	"path/filepath"
	"unicode/utf8"

	"baizigui/internal/fsx"
	"baizigui/internal/kind"
	"baizigui/internal/scan"
)

// found 是一次找檔名的結果。打開檔案時只收編號，路徑從這裡查，別的程式就不能借它打開任意檔案。
// 只放記憶體，不寫進磁碟。
type found struct {
	id, root string
	rels     []string
}

const (
	findKeep  = 4 // 分頁開好幾個，或畫面還停在上一次的結果時，也打得開
	findQuery = 200
)

// find 在一個資料夾和底下找名稱相符的檔案和資料夾。只看名稱，不看內容，也不會送給 AI。
func (s *Server) find(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	if utf8.RuneCountInString(q) > findQuery {
		fail(w, http.StatusBadRequest, "打的字太長了，少打幾個字試試")
		return
	}
	root, err := s.resolve(r.URL.Query().Get("path"))
	if err != nil {
		fail(w, http.StatusBadRequest, explain(err))
		return
	}
	// 好幾個分頁同時找時排隊，記憶體才不會跟著疊上去
	select {
	case s.seeking <- struct{}{}:
		defer func() { <-s.seeking }()
	case <-r.Context().Done():
		return
	}
	res, err := scan.Find(r.Context(), root, q)
	defer s.tidy()
	if err != nil {
		fail(w, http.StatusBadRequest, explain(err))
		return
	}
	f := found{id: randomHex(8), root: root}
	hits := make([]map[string]any, len(res.Hits))
	for i, h := range res.Hits {
		f.rels = append(f.rels, h.Rel)
		hits[i] = map[string]any{"id": i, "rel": h.Rel, "dir": h.Dir, "pkg": h.Dir && kind.IsPackage(h.Rel), "size": h.Size, "kind": kind.Of(h.Rel).String(), "view": !h.Dir && kind.Viewable(h.Rel)}
	}
	if len(hits) > 0 {
		s.mu.Lock()
		s.finds = append(s.finds, f)
		if n := len(s.finds) - findKeep; n > 0 {
			s.finds = append([]found(nil), s.finds[n:]...)
		}
		s.mu.Unlock()
	}
	reply(w, map[string]any{"id": f.id, "hits": hits, "total": res.Total, "denied": res.Denied})
}

// openFound 打開搜尋結果裡的一個檔案。
func (s *Server) openFound(w http.ResponseWriter, id string, n int) {
	path := ""
	s.mu.Lock()
	for _, f := range s.finds {
		if f.id == id && n >= 0 && n < len(f.rels) {
			path = filepath.Join(f.root, f.rels[n])
		}
	}
	s.mu.Unlock()
	if path == "" {
		fail(w, http.StatusConflict, "這份搜尋結果已經過期，請再找一次")
		return
	}
	// 找到之後，檔案或路上的資料夾可能被換成捷徑，那就不是使用者看到的那個檔案了
	fi, err := os.Lstat(path)
	if dir, e := fsx.Resolve(filepath.Dir(path)); err != nil || e != nil || dir != filepath.Dir(path) {
		fail(w, http.StatusBadRequest, "檔案已經不在這裡了")
		return
	}
	s.present(w, path, kind.Viewable(path) && fsx.Regular(path, fi))
}
