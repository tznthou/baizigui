// Package guard 決定哪些資料夾不能整理。看得到，但不能動。
package guard

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"baizigui/internal/kind"
)

// 資料夾裡有這些名稱的檔案或子資料夾，就是程式專案。一律小寫，比對時不分大小寫。
var projectMarks = []string{
	".git", ".hg", ".svn", "package.json", "deno.json", "deno.jsonc", "go.mod", "cargo.toml",
	"pyproject.toml", "requirements.txt", "setup.py", "pipfile", "gemfile", "composer.json", "mix.exs", "pubspec.yaml",
	"pom.xml", "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts",
	"package.swift", "podfile", "cmakelists.txt", "makefile", "meson.build", "project.godot", "projectsettings",
}

// 名稱由使用者自己取的專案檔，只看副檔名：Xcode、Visual Studio、Unreal、RStudio。
var projectExts = []string{
	".xcodeproj", ".xcworkspace", ".sln", ".slnx", ".csproj", ".vbproj", ".fsproj", ".vcxproj", ".uproject", ".rproj",
}

// 一個資料夾可能有十萬個檔案，每個名稱都要比，所以先排好。
var marks, longestMark = func() (map[string]struct{}, int) {
	m, n := map[string]struct{}{}, 0
	for _, s := range projectMarks {
		m[s], n = struct{}{}, max(n, len(s))
	}
	return m, n
}()

func under(path, root string) bool {
	if strings.EqualFold(path, root) {
		return true
	}
	return len(path) > len(root) && strings.EqualFold(path[:len(root)], root) && os.IsPathSeparator(path[len(root)])
}

// IsProject 判斷資料夾本身是不是程式專案。
func IsProject(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		// 列不出內容，至少問得到固定名稱的那些在不在。
		return slices.ContainsFunc(projectMarks, func(m string) bool {
			_, err := os.Lstat(filepath.Join(dir, m))
			return err == nil
		})
	}
	defer f.Close()
	for {
		names, err := f.Readdirnames(1024)
		if slices.ContainsFunc(names, isMark) {
			return true
		}
		if err != nil {
			return false
		}
	}
}

func isMark(name string) bool {
	if len(name) <= longestMark {
		if _, ok := marks[strings.ToLower(name)]; ok {
			return true
		}
	}
	ext := filepath.Ext(name)
	return len(ext) > 3 && slices.ContainsFunc(projectExts, func(e string) bool { return strings.EqualFold(ext, e) })
}

// Closed 回傳這個資料夾不能拆開、也不能放東西進去的原因；可以就回傳空字串。
// 只看它自己，不看上層；整個位置能不能整理用 Reason。
func Closed(dir, home string) string {
	switch {
	case IsAppData(dir, home):
		return "App 存放資料的地方，拆開會壞"
	case IsProject(dir):
		return "程式專案，拆開會壞"
	case IsProgram(dir):
		return "程式的檔案，拆開會壞"
	}
	return ""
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
