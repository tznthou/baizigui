// 把百子櫃、Go 和實際編進執行檔的套件授權寫成一個檔案，打包時附進下載檔。
// 用法：go run ./build/licenses <輸出檔>。有套件找不到授權檔就失敗，不會漏掉。
package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var isLicense = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|patents)([-._].*)?$`)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("用法：go run ./build/licenses <輸出檔>")
	}
	found, err := collect()
	if err != nil {
		log.Fatal(err)
	}
	if err := write(os.Args[1], found); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("授權聲明：Go 和 %d 個套件\n", len(found))
}

// collect 找出兩個平台會編進去的套件，回傳「名稱 版本」對應的授權檔。
// 從用到的資料夾一路往上找到套件最外層，子資料夾另外附的授權也會收到。
func collect() (map[string][]string, error) {
	found := map[string]map[string]bool{}
	for _, goos := range []string{"darwin", "windows"} {
		cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}\t{{$.Dir}}{{end}}{{end}}", ".")
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=amd64", "CGO_ENABLED=0")
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("go list（%s）：%w", goos, err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Split(strings.TrimSpace(line), "\t")
			if len(f) != 3 {
				continue
			}
			name, root, dir := f[0], f[1], f[2]
			if found[name] == nil {
				found[name] = map[string]bool{}
			}
			for ; ; dir = filepath.Dir(dir) {
				entries, err := os.ReadDir(dir)
				if err != nil {
					return nil, err
				}
				for _, e := range entries {
					if !e.IsDir() && isLicense.MatchString(e.Name()) && filepath.Ext(e.Name()) != ".go" {
						found[name][filepath.Join(dir, e.Name())] = true
					}
				}
				if dir == root || len(dir) <= len(root) {
					break
				}
			}
		}
	}
	res := map[string][]string{}
	for name, files := range found {
		if len(files) == 0 {
			return nil, fmt.Errorf("%s 找不到授權檔", name)
		}
		for p := range files {
			res[name] = append(res[name], p)
		}
		sort.Strings(res[name])
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("沒有找到任何套件，請在專案最外層執行")
	}
	return res, nil
}

func write(path string, found map[string][]string) error {
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return err
	}
	goroot := strings.TrimSpace(string(root))
	var b bytes.Buffer
	add := func(title string, files ...string) error {
		fmt.Fprintf(&b, "%s\n%s\n%s\n\n", strings.Repeat("=", 78), title, strings.Repeat("=", 78))
		for _, f := range files {
			text, err := os.ReadFile(f)
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, "%s\n\n", bytes.TrimSpace(bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n"))))
		}
		return nil
	}
	if err := add("Baizigui 百子櫃", "LICENSE"); err != nil {
		return err
	}
	b.WriteString("This app includes the following third-party software.\n百子櫃包含下列第三方軟體。\n\n")
	if err := add("Go standard library and runtime", filepath.Join(goroot, "LICENSE"), filepath.Join(goroot, "PATENTS")); err != nil {
		return err
	}
	names := make([]string, 0, len(found))
	for n := range found {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := add(n, found[n]...); err != nil {
			return err
		}
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}
