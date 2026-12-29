package guard

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestReason(t *testing.T) {
	t.Setenv("SystemDrive", "C:")
	t.Setenv("ProgramFiles", `E:\Apps`)
	home := `C:\Users\me`
	for _, p := range []string{`C:\`, `c:\`, `C:\Users`, `C:\Windows`, `c:\WINDOWS\System32`, `C:\Program Files\x`, `D:\Program Files (x86)`, `C:\ProgramData\x`,
		`D:\$RECYCLE.BIN`, `D:\System Volume Information`, `E:\apps\x`, home + `\AppData`, home + `\appdata\Local\Temp`, home + `\.ssh`, home + `\Documents\.git\x`} {
		if Reason(p, home) == "" {
			t.Errorf("%s 應該不能整理", p)
		}
	}
	for _, p := range []string{home, home + `\Downloads`, home + `\OneDrive\桌面`, `D:\`, `D:\資料`, `C:\Users\me2\x`, `C:\WindowsOld`, `E:\Appstore`, `\\nas\share\照片`, home + `\v1.2 資料`} {
		if why := Reason(p, home); why != "" {
			t.Errorf("%s 應該可以整理：%s", p, why)
		}
	}
}

func TestReason程式(t *testing.T) {
	home := t.TempDir()
	for _, n := range []string{`遊戲\save\a.txt`, `遊戲\engine.dll`, `Downloads\散落.dll`, `Downloads\a.exe`} {
		p := filepath.Join(home, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if Reason(filepath.Join(home, `遊戲\save`), home) == "" {
		t.Error("程式資料夾深處應該不能整理")
	}
	if why := Reason(filepath.Join(home, "Downloads"), home); why != "" {
		t.Error(why)
	}
}

// 隨身碟最上層散著 DLL，不代表整顆都是一套程式。
func Test磁碟最上層不當成程式(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "a.dll"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	const drive = "Y:"
	if out, err := exec.Command("subst", drive, d).CombinedOutput(); err != nil {
		t.Skipf("做不出測試用的磁碟：%v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("subst", drive, "/D").Run() })
	if _, err := os.Lstat(drive + `\a.dll`); err != nil {
		t.Fatal(err)
	}
	if IsProgram(drive + `\`) {
		t.Error("整顆磁碟被當成程式")
	}
}
