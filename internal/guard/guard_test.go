package guard

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReason專案(t *testing.T) {
	// macOS 的暫存目錄在 /var 底下，本來就會被擋，所以改放在使用者目錄。
	base, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.MkdirTemp(base, "baizigui-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	deep := filepath.Join(home, "code/app/src/lib")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "code/app/package.json"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if Reason(deep, home) == "" {
		t.Error("專案深處應該不能整理")
	}
	if Reason(filepath.Join(home, "code"), home) != "" {
		t.Error("放專案的資料夾本身可以整理；家目錄的 .git 不算")
	}
}

func Test認出程式資料夾(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"dll/a.DLL", "unins/unins000.exe", "deep/run.exe", "deep/bin/x.dll", "外層/bin/x.dll", "安裝檔/setup.exe", "安裝檔/舊的/b.exe", "文字/dll.txt", "資料夾名/x.dll/a.txt"} {
		p := filepath.Join(d, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for n, want := range map[string]bool{"dll": true, "unins": true, "deep": true, "外層": false, "安裝檔": false, "文字": false, "資料夾名": false, "沒有": false} {
		if hasProgram(filepath.Join(d, n)) != want {
			t.Errorf("%s 應該是 %v", n, want)
		}
	}
}
