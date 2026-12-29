package guard

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// 不管在哪一顆磁碟，這些最上層的資料夾都屬於系統或已安裝的程式。
var systemNames = []string{
	"Windows", "Windows.old", "Program Files", "Program Files (x86)", "ProgramData", "$Recycle.Bin", "System Volume Information",
	"Recovery", "Boot", "EFI", "PerfLogs", "MSOCache", "$WinREAgent", "$SysReset", "$Windows.~BT", "$Windows.~WS", "Config.Msi", "WindowsApps", "XboxGames",
}

var systemEnv = []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "ProgramData"}

var appData = []string{"AppData"}

// 這些資料夾散落幾個 DLL 是下載來的，不代表整個資料夾是一套程式。
var looseDirs = []string{"Downloads", "Desktop", "Documents", "下載", "桌面", "文件"}

func isRoot(path string) bool {
	sys := os.Getenv("SystemDrive")
	if sys == "" {
		sys = "C:"
	}
	return strings.EqualFold(path, sys+`\`) || strings.EqualFold(path, sys+`\Users`)
}

func isSystem(path string) bool {
	top, _, _ := strings.Cut(strings.TrimPrefix(path[len(filepath.VolumeName(path)):], `\`), `\`)
	if slices.ContainsFunc(systemNames, func(n string) bool { return strings.EqualFold(top, n) }) {
		return true
	}
	return slices.ContainsFunc(systemEnv, func(k string) bool {
		r := os.Getenv(k)
		return r != "" && under(path, filepath.Clean(r))
	})
}

// IsProgram 判斷資料夾是不是免安裝的程式。
func IsProgram(dir string) bool {
	if dir == filepath.Dir(dir) || slices.ContainsFunc(looseDirs, func(n string) bool { return strings.EqualFold(filepath.Base(dir), n) }) {
		return false
	}
	return hasProgram(dir)
}
