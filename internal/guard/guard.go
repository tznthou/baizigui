// Package guard 決定哪些資料夾不能整理。看得到，但不能動。
package guard

import (
	"os"
	"path/filepath"
	"strings"

	"baizigui/internal/kind"
)

var systemRoots = []string{
	"/System", "/Library", "/Applications", "/usr", "/bin", "/sbin", "/etc", "/dev", "/proc", "/sys",
	"/private", "/var", "/opt", "/cores", "/boot", "/lib", "/lib64", "/Network",
}

var exactRoots = []string{"/", "/Users", "/home", "/Volumes"}

var projectMarks = []string{
	".git", ".hg", ".svn", "package.json", "go.mod", "Cargo.toml", "pyproject.toml", "requirements.txt",
	"Gemfile", "pom.xml", "build.gradle", "composer.json", "Package.swift", "CMakeLists.txt", "Makefile",
}

func under(path, root string) bool {
	if strings.EqualFold(path, root) {
		return true
	}
	return len(path) > len(root) && strings.EqualFold(path[:len(root)], root) && path[len(root)] == '/'
}

// IsProject 判斷資料夾本身是不是程式專案。
func IsProject(dir string) bool {
	for _, m := range projectMarks {
		if _, err := os.Lstat(filepath.Join(dir, m)); err == nil {
			return true
		}
	}
	return false
}

// Reason 回傳這個資料夾不能整理的原因；可以整理就回傳空字串。
// path 必須是已解析捷徑的絕對路徑。
func Reason(path, home string) string {
	path = filepath.Clean(path)
	for _, r := range exactRoots {
		if strings.EqualFold(path, r) {
			return "這是系統層的資料夾，只能看，不能整理。"
		}
	}
	for _, r := range systemRoots {
		if under(path, r) {
			return "這是系統資料夾，搬動檔案可能讓電腦或 App 壞掉。"
		}
	}
	if home != "" {
		for _, r := range []string{"Library", "Applications"} {
			if under(path, filepath.Join(home, r)) {
				return "這是 App 存放資料的地方，搬動檔案可能讓 App 壞掉。"
			}
		}
	}
	for _, part := range strings.Split(path, "/") {
		if strings.HasPrefix(part, ".") {
			return "這是隱藏資料夾，通常是程式在用的，不能整理。"
		}
		if kind.IsPackage(part) {
			return "這是 App 或專案的套件內部，不能整理。"
		}
	}
	for dir := path; dir != "/" && dir != "."; dir = filepath.Dir(dir) {
		if home != "" && strings.EqualFold(dir, home) {
			break // 家目錄放了 .git（dotfiles）不代表底下都是專案
		}
		if IsProject(dir) {
			return "這裡是程式專案，搬動檔案會讓它跑不起來。"
		}
	}
	return ""
}
