package guard

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

func Test認得各種專案(t *testing.T) {
	yes := []string{"App.xcodeproj/project.pbxproj", "方案.SLN", "Lib.csproj", "遊戲.uproject", "分析.Rproj", "build.gradle.kts", "setup.py", "Pipfile", "deno.json",
		"pubspec.yaml", "project.godot", "ProjectSettings/x.asset", "Cargo.toml", "Makefile", ".git/HEAD", "package.json", "Podfile"}
	no := []string{"簡報.key", "sln", "筆記.txt", "package.json.txt", "子資料夾/package.json", "專案.pdf"}
	for i, list := range [][]string{yes, no} {
		for _, n := range list {
			d := t.TempDir()
			for j := range 1500 { // 一次讀不完，標記可能在後面
				if j > 0 && n != "App.xcodeproj/project.pbxproj" && n != "筆記.txt" {
					break
				}
				if err := os.WriteFile(filepath.Join(d, "f"+strconv.Itoa(j)), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			p := filepath.Join(d, n)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if IsProject(d) != (i == 0) {
				t.Errorf("%s 應該是 %v", n, i == 0)
			}
		}
	}
	if IsProject(filepath.Join(t.TempDir(), "沒有")) {
		t.Error("不存在的資料夾不是專案")
	}
}

func Test不能拆的資料夾(t *testing.T) {
	home := t.TempDir()
	for _, n := range []string{"專案/go.mod", appData[0] + "/x/a.txt", "照片/a.jpg"} {
		p := filepath.Join(home, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for n, want := range map[string]string{"專案": "專案", appData[0]: "App", appData[0] + "/x": "App", "照片": "", "還沒有": ""} {
		if got := Closed(filepath.Join(home, n), home); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s：%q", n, got)
		}
	}
}
