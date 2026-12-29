package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"
)

// 使用者可能把選擇視窗開著很久。Safari 等 60 秒沒收到東西就會斷線，所以隔一陣子送一個空白。
const pickBeat = 15 * time.Second

// pick 打開系統的選擇視窗，等使用者選好。開頭先送出去了，所以失敗也是 200，原因寫在 error。
func (s *Server) pick(w http.ResponseWriter, r *http.Request) {
	var in struct{ Path string }
	if !read(w, r, &in) {
		return
	}
	if !s.picking.TryLock() {
		fail(w, http.StatusConflict, "選擇資料夾的視窗已經開著了，先在那裡選好或取消")
		return
	}
	defer s.picking.Unlock()
	start, err := s.resolve(in.Path)
	if err != nil {
		start = s.opt.Home
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	out := http.NewResponseController(w)
	_ = out.Flush()
	done := make(chan map[string]string, 1)
	go func() { done <- s.choose(r, start) }()
	t := time.NewTicker(s.beat)
	defer t.Stop()
	for {
		select {
		case a := <-done: // 畫面關掉或按取消時，視窗會跟著關，也走這裡
			_ = json.NewEncoder(w).Encode(a)
			return
		case <-t.C:
			_, _ = w.Write([]byte(" "))
			_ = out.Flush()
		}
	}
}

func (s *Server) choose(r *http.Request, start string) map[string]string {
	p, err := s.ask(r.Context(), start)
	if err != nil {
		if r.Context().Err() == nil {
			fmt.Fprintln(os.Stderr, "選擇資料夾的視窗：", err) // 寫進 service.log
		}
		return map[string]string{"error": "打不開選擇資料夾的視窗。可以從左邊挑，或在上面貼上路徑。"}
	}
	if p == "" {
		return map[string]string{"path": ""}
	}
	if p, err = s.resolve(p); err != nil {
		return map[string]string{"error": explain(err)}
	}
	return map[string]string{"path": p}
}
