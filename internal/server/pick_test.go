package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func Test選擇資料夾(t *testing.T) {
	s, home := start(t)
	want := filepath.Join(home, "工作", "報價 單")
	put(t, filepath.Join(want, "a.txt"), "a")
	var from, answer string
	var broken error
	s.ask = func(_ context.Context, start string) (string, error) { from = start; return answer, broken }
	pick := func(path string) map[string]any {
		w := call(s, "POST", "/api/pick", map[string]string{"Path": path}, nil)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		return decode(t, w)
	}

	answer = want
	if m := pick(filepath.Join(home, "工作")); m["path"] != want || m["error"] != nil {
		t.Error("選到的路徑", m)
	}
	if from != filepath.Join(home, "工作") {
		t.Error("要從正在看的資料夾開始選，實際是", from)
	}
	for _, p := range []string{"", filepath.Join(home, "已經刪掉")} {
		if pick(p); from != home {
			t.Errorf("沒有可用的位置（%q）就從家目錄開始，實際是 %s", p, from)
		}
	}
	answer = ""
	if m := pick(""); m["path"] != "" || m["error"] != nil {
		t.Error("按取消不算錯誤", m)
	}
	answer = filepath.Join(want, "a.txt")
	if m := pick(""); m["path"] != nil || !strings.Contains(m["error"].(string), "不是資料夾") {
		t.Error("不是資料夾要說明", m)
	}
	answer, broken = "", errors.New("exit status 1")
	if m := pick(""); m["path"] != nil || !strings.Contains(m["error"].(string), "打不開") || strings.Contains(m["error"].(string), "exit") {
		t.Error("打不開視窗要說明，也不能只丟出系統訊息", m)
	}
}

func Test選擇視窗一次只開一個(t *testing.T) {
	s, home := start(t)
	s.beat = 10 * time.Millisecond
	open, closed := make(chan bool), make(chan bool, 1)
	s.ask = func(ctx context.Context, _ string) (string, error) {
		open <- true
		<-ctx.Done()
		closed <- true
		return "", ctx.Err()
	}
	ctx, leave := context.WithCancel(t.Context())
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		first <- call(s, "POST", "/api/pick", map[string]string{}, func(r *http.Request) { *r = *r.WithContext(ctx) })
	}()
	<-open
	if w := call(s, "POST", "/api/pick", map[string]string{}, nil); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "已經開著") {
		t.Error("第二個視窗要擋下來", w.Code, w.Body)
	}
	if s.Idle() != 0 {
		t.Error("視窗開著的時候，程式不能自己結束")
	}
	put(t, filepath.Join(home, "d", "a.txt"), "a")
	if w := call(s, "POST", "/api/scan", map[string]string{"Path": filepath.Join(home, "d")}, nil); w.Code != 200 {
		t.Error("另一個分頁還是能看資料夾", w.Code, w.Body)
	}
	time.Sleep(60 * time.Millisecond)
	leave()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("畫面關掉，選擇視窗要跟著關")
	}
	if w := <-first; !strings.HasPrefix(w.Body.String(), "  ") || !w.Flushed {
		t.Errorf("等的時候要持續送東西，不然 Safari 會斷線：%q", w.Body)
	}
	s.ask = func(context.Context, string) (string, error) { return home, nil }
	if m := decode(t, call(s, "POST", "/api/pick", map[string]string{}, nil)); m["path"] != home {
		t.Error("關掉後可以再開", m)
	}
}

// 視窗消失後，開視窗的程式還要一下子才結束。重新整理後馬上再按，不能說視窗還開著。
func Test畫面關掉後馬上再選(t *testing.T) {
	s, home := start(t)
	open := make(chan bool)
	s.ask = func(ctx context.Context, _ string) (string, error) {
		open <- true
		<-ctx.Done()
		time.Sleep(300 * time.Millisecond)
		return "", ctx.Err()
	}
	ctx, leave := context.WithCancel(t.Context())
	first := make(chan bool)
	go func() {
		call(s, "POST", "/api/pick", map[string]string{}, func(r *http.Request) { *r = *r.WithContext(ctx) })
		close(first)
	}()
	<-open
	leave()
	next := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		next <- call(s, "POST", "/api/pick", map[string]string{"Path": home}, func(r *http.Request) { *r = *r.WithContext(t.Context()) })
	}()
	select {
	case w := <-next:
		t.Fatal("要等前一個收乾淨再開，不能拒絕", w.Code, w.Body)
	case <-first:
	}
	// 第二個開著、畫面也還在，這時才要拒絕
	select {
	case <-open:
	case <-time.After(5 * time.Second):
		t.Fatal("前一個結束後要接著開")
	}
	if w := call(s, "POST", "/api/pick", map[string]string{}, nil); w.Code != http.StatusConflict {
		t.Error("視窗還開著，要擋下來", w.Code, w.Body)
	}
}

func Test資料夾名稱結尾有空白(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不准名稱用空白結尾")
	}
	s, home := start(t)
	odd := filepath.Join(home, "照片 ")
	if err := os.Mkdir(odd, 0o755); err != nil {
		t.Fatal(err)
	}
	if p, err := s.resolve(odd); err != nil || p != odd {
		t.Errorf("%q %v", p, err)
	}
	put(t, filepath.Join(home, "文件", "a"), "a")
	if p, err := s.resolve("  " + filepath.Join(home, "文件") + " \n"); err != nil || p != filepath.Join(home, "文件") {
		t.Errorf("貼上時多帶的空白還是要去掉：%q %v", p, err)
	}
}
