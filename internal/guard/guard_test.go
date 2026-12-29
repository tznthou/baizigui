package guard

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReason(t *testing.T) {
	home := "/Users/me"
	for _, p := range []string{"/", "/Users", "/System", "/system/Library", "/Library/Fonts", "/Applications", "/usr/local", "/private/etc", "/Volumes",
		home + "/Library", home + "/Library/Mail", home + "/Applications", home + "/.ssh", home + "/Documents/.git/x", home + "/X.app/Contents", home + "/P.photoslibrary"} {
		if Reason(p, home) == "" {
			t.Errorf("%s 應該不能整理", p)
		}
	}
	for _, p := range []string{home, home + "/Downloads", home + "/Documents/Library", "/Volumes/USB", "/Users/me2/x", "/Systematic", home + "/v1.2 資料"} {
		if why := Reason(p, home); why != "" {
			t.Errorf("%s 應該可以整理：%s", p, why)
		}
	}
}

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
