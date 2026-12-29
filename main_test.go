package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// 上次沒有正常結束時，run.json 記的連接埠可能已經換成別的程式。
func Test不打開別人給的網址(t *testing.T) {
	answer := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, answer) }))
	defer s.Close()
	port := s.Listener.Addr().(*net.TCPAddr).Port
	d := t.TempDir()
	b, _ := json.Marshal(runInfo{Port: port, Token: "x"})
	if err := os.WriteFile(filepath.Join(d, "run.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	mine := fmt.Sprintf("http://127.0.0.1:%d/#c=abc", port)
	for a, want := range map[string]string{
		`{"url":"http://evil.example/"}`: "",
		`{"url":"file:///etc/passwd"}`:   "",
		`{}`:                             "",
		`{"url":"` + mine + `"}`:         mine,
	} {
		answer = a
		if got, _ := entry(d); got != want {
			t.Errorf("%s：得到 %q", a, got)
		}
	}
}
