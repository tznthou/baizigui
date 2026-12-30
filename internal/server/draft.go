package server

import (
	"encoding/json"
	"maps"
	"net/http"

	"baizigui/internal/plan"
)

// draft 是最近的一份提案，加上使用者在畫面上調整過的地方。
// 重新整理或關掉分頁再打開時，靠它接回去。只放記憶體，搬完、丟掉或產生新的一份就沒了。
type draft struct {
	id   string
	out  map[string]any  // 產生提案時回給畫面的內容
	seq  float64         // 這份調整是什麼時候送的；重新整理的瞬間，舊的可能比新的晚到
	edit json.RawMessage // 畫面自己記的調整，這裡不解讀；真的要搬時 apply 會重新檢查每一筆
}

// keep 留下新的提案，取代上一份。
func (s *Server) keep(p *plan.Plan, out map[string]any) {
	p.ID = randomHex(8)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plans = map[string]*plan.Plan{p.ID: p} // 只留最新的一份
	s.draft = draft{id: p.ID, out: out}
}

// drop 放掉一份提案。呼叫時要拿著 mu。
func (s *Server) drop(id string) {
	delete(s.plans, id)
	if s.draft.id == id {
		s.draft = draft{}
	}
}

func (s *Server) readDraft(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	s.mu.Lock()
	maps.Copy(out, s.draft.out)
	if s.draft.edit != nil {
		out["edit"] = s.draft.edit
	}
	s.mu.Unlock()
	reply(w, out)
}

func (s *Server) saveDraft(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Plan string
		Seq  float64
		Edit json.RawMessage
		Drop bool // 使用者說不要這份了
	}
	if !read(w, r, &in) {
		return
	}
	s.mu.Lock()
	ok := in.Plan != "" && s.draft.id == in.Plan
	switch {
	case ok && in.Drop:
		s.drop(in.Plan)
	case ok && in.Seq >= s.draft.seq:
		s.draft.seq, s.draft.edit = in.Seq, in.Edit
	}
	s.mu.Unlock()
	if !ok {
		fail(w, http.StatusConflict, "這份提案已經過期，請重新產生")
		return
	}
	reply(w, map[string]bool{"ok": true})
}
