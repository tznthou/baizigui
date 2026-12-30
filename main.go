// 百子櫃：看得到空間、分得好抽屜的資料夾整理工具。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"baizigui/internal/fsx"
	"baizigui/internal/picker"
	"baizigui/internal/server"
)

var version = "0.7.0"

type runInfo struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

func main() {
	serve := flag.Bool("serve", false, "只啟動背景服務（App 內部使用）")
	noOpen := flag.Bool("no-open", false, "不要自動開瀏覽器，只印出網址")
	idle := flag.Duration("idle", 90*time.Second, "畫面關閉多久後自動結束")
	pick := flag.String("pick", "", "從這個位置開始選資料夾，印出選到的路徑（App 內部使用）")
	latest := flag.Bool("latest", false, "問 GitHub 最新的版號並印出來（App 內部使用）")
	showVersion := flag.Bool("version", false, "顯示版本")
	flag.Parse()
	if *showVersion {
		fmt.Println("百子櫃", version)
		return
	}
	if *latest {
		v, err := server.AskLatest()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(v)
		return
	}
	if *pick != "" {
		p, err := picker.Show(*pick)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(p)
		return
	}
	dir, err := dataDir()
	if err == nil {
		if *serve {
			err = runServer(dir, *idle)
		} else {
			err = launch(dir, *noOpen, *idle)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "百子櫃沒能啟動：", err)
		if !*serve {
			alert(err)
		}
		os.Exit(1)
	}
}

func dataDir() (string, error) {
	if d := os.Getenv("BAIZIGUI_DATA"); d != "" {
		d, err := filepath.Abs(d)
		if err != nil {
			return "", err
		}
		return d, os.MkdirAll(d, 0o700)
	}
	base, err := dataBase()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, "Baizigui")
	return d, os.MkdirAll(d, 0o700)
}

// launch 找到正在跑的服務就直接用，沒有才開一個新的，然後打開畫面並結束自己。
func launch(dir string, noOpen bool, idle time.Duration) error {
	url, err := entry(dir)
	if err != nil {
		self, err := os.Executable()
		if err != nil {
			return err
		}
		logf, err := os.OpenFile(filepath.Join(dir, "service.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer logf.Close()
		cmd := exec.Command(self, "-serve", "-idle", idle.String())
		cmd.Stdout, cmd.Stderr = logf, logf
		// 背景服務不能留在使用者的資料夾裡執行，否則那個資料夾在 Windows 上刪不掉，隨身碟也退不出來。
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "BAIZIGUI_DATA="+dir)
		cmd.SysProcAttr = detached()
		if err := cmd.Start(); err != nil {
			return err
		}
		_ = cmd.Process.Release()
		for i := 0; i < 200; i++ {
			time.Sleep(50 * time.Millisecond)
			if url, err = entry(dir); err == nil {
				break
			}
		}
		if url == "" {
			return errors.New("背景服務沒有回應，細節在 " + logf.Name())
		}
	}
	if noOpen {
		fmt.Println(url)
		return nil
	}
	return openURL(url)
}

// entry 向正在跑的服務要一個一次性的開啟網址。
func entry(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return "", err
	}
	var ri runInfo
	if err := json.Unmarshal(b, &ri); err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api/launch", ri.Port), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Baizi-Token", ri.Token)
	c := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("服務不認得這個通行碼")
	}
	var out struct{ URL string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out); err != nil {
		return "", err
	}
	// 上次若沒有正常結束，這個連接埠現在可能是別的程式在用，不能它給什麼網址就開什麼。
	if !strings.HasPrefix(out.URL, fmt.Sprintf("http://127.0.0.1:%d/#c=", ri.Port)) {
		return "", errors.New("這不是百子櫃的服務")
	}
	return out.URL, nil
}

func runServer(dir string, idle time.Duration) error {
	debug.SetGCPercent(40) // 寧可多回收幾次，也不要多占記憶體
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	// 連點兩下 App 可能同時開兩個服務，拿不到鎖的那個讓位。
	// 但上一個服務也可能正在收尾，所以先等一下，等到了就接手。
	for i := 0; ; i++ {
		if tryLock(lock) == nil {
			break
		}
		if _, err := entry(dir); err == nil || i >= 80 {
			return errors.New("已經有一個百子櫃在執行")
		}
		time.Sleep(100 * time.Millisecond)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if h, err := fsx.Resolve(home); err == nil {
		home = h
	}
	ri := runInfo{Port: ln.Addr().(*net.TCPAddr).Port, Token: server.NewToken(), PID: os.Getpid()}
	var once sync.Once
	quit := make(chan struct{})
	app, err := server.New(server.Options{
		DataDir: dir, Home: home, Port: ri.Port, Token: ri.Token, Version: version,
		Quit: func() { once.Do(func() { close(quit) }) },
	})
	if err != nil {
		return err
	}
	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := &http.Server{Handler: app, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second,
		BaseContext: func(net.Listener) context.Context { return base }}
	shutdown := func() error { cancel(); return shutdown(srv) }
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	run := filepath.Join(dir, "run.json")
	b, err := json.Marshal(ri)
	if err != nil {
		return err
	}
	if err := server.WriteFileAtomic(run, b); err != nil {
		return err
	}
	defer os.Remove(run)

	tick := time.NewTicker(min(idle/4+time.Millisecond, 10*time.Second))
	defer tick.Stop()
	freed := false
	for {
		select {
		case err := <-serveErr:
			return err
		case <-ctx.Done():
			return shutdown()
		case <-quit:
			return shutdown()
		case <-tick.C:
			d := app.Idle()
			if d >= idle {
				return shutdown()
			}
			if d > 15*time.Second && !freed {
				debug.FreeOSMemory()
			}
			freed = d > 15*time.Second
		}
	}
}

// shutdown 等進行中的搬動做完再結束。掃描、AI 和長連線在這之前已經取消，不會拖時間。
func shutdown(srv *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		return srv.Close()
	}
	return nil
}
