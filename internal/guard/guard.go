// Package guard 決定哪些資料夾不能整理。看得到，但不能動。
package guard

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"baizigui/internal/kind"
)

var projectMarks = []string{
	".git", ".hg", ".svn", "package.json", "go.mod", "Cargo.toml", "pyproject.toml", "requirements.txt",
	"Gemfile", "pom.xml", "build.gradle", "composer.json", "Package.swift", "CMakeLists.txt", "Makefile",
}

func under(path, root string) bool {
	if strings.EqualFold(path, root) {
		return true
	}
	return len(path) > len(root) && strings.EqualFold(path[:len(root)], root) && os.IsPathSeparator(path[len(root)])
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

// IsAppData 判斷資料夾是不是家目錄裡 App 存放資料的地方，或在它裡面。
func IsAppData(path, home string) bool {
	return home != "" && slices.ContainsFunc(appData, func(r string) bool { return under(path, filepath.Join(home, r)) })
}

// hasProgram 判斷資料夾是不是免安裝的程式：有 DLL、有解除安裝程式，或執行檔旁邊的子資料夾裡有 DLL。
// 這種程式少一個檔案就會壞，例如把兩個程式各自帶的同一個 DLL 當成重複檔。
func hasProgram(dir string) bool {
	exe := false
	var subs []string
	dll := each(dir, func(e os.DirEntry) bool {
		name := strings.ToLower(e.Name())
		if e.IsDir() {
			subs = append(subs, e.Name())
			return false
		}
		ext := filepath.Ext(name)
		exe = exe || ext == ".exe"
		return ext == ".dll" || ext == ".exe" && strings.HasPrefix(name, "unins")
	})
	return dll || exe && slices.ContainsFunc(subs, func(s string) bool {
		return each(filepath.Join(dir, s), func(e os.DirEntry) bool {
			return !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".dll")
		})
	})
}

// each 分批看資料夾裡的項目，直到 hit 回傳 true。
func each(dir string, hit func(os.DirEntry) bool) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	for {
		ents, err := f.ReadDir(256)
		if slices.ContainsFunc(ents, hit) {
			return true
		}
		if err != nil {
			return false
		}
	}
}

// Reason 回傳這個資料夾不能整理的原因；可以整理就回傳空字串。
// path 必須是已解析捷徑的絕對路徑。
func Reason(path, home string) string {
	path = filepath.Clean(path)
	if isRoot(path) {
		return "這是系統層的資料夾，只能看，不能整理。"
	}
	if isSystem(path) {
		return "這是系統資料夾，搬動檔案可能讓電腦或 App 壞掉。"
	}
	if IsAppData(path, home) {
		return "這是 App 存放資料的地方，搬動檔案可能讓 App 壞掉。"
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if strings.HasPrefix(part, ".") {
			return "這是隱藏資料夾，通常是程式在用的，不能整理。"
		}
		if kind.IsPackage(part) {
			return "這是 App 或專案的套件內部，不能整理。"
		}
	}
	for dir := path; ; dir = filepath.Dir(dir) {
		if home != "" && strings.EqualFold(dir, home) || dir == filepath.Dir(dir) {
			return "" // 家目錄放了 .git（dotfiles）不代表底下都是專案
		}
		if IsProject(dir) {
			return "這裡是程式專案，搬動檔案會讓它跑不起來。"
		}
		if IsProgram(dir) {
			return "這裡放著程式的檔案，搬動會讓它跑不起來。"
		}
	}
}
