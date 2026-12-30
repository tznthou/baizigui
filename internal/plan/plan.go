// Package plan 產生整理提案。這裡只讀不寫，真正搬檔案在 mover。
package plan

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"baizigui/internal/fsx"
	"baizigui/internal/guard"
	"baizigui/internal/kind"
)

// MaxItems 是一次提案最多處理的檔案數。
const MaxItems = 3000

// Hold 是清理提案用的抽屜。檔案先放這裡，要不要刪由使用者決定。
const Hold = "待清理"

// Item 是一個可以搬動的檔案，以及產生提案當下的身分。
type Item struct {
	ID      int       `json:"id"`
	Rel     string    `json:"rel"` // 相對於 Root
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Alloc   int64     `json:"alloc"`
	Mod     time.Time `json:"mod"`
	Kind    string    `json:"kind"`
	Drawer  string    `json:"drawer"` // 空字串表示留在原地
	Reason  string    `json:"reason"`
	Source  string    `json:"source"`            // rule 或 ai
	About   string    `json:"about,omitempty"`   // AI 看過內容後的一句話
	Suggest string    `json:"suggest,omitempty"` // AI 建議的新檔名，含副檔名；使用者採用才會改
	View    bool      `json:"view,omitempty"`    // 可以直接打開來看；其他的只顯示在哪裡
	Group   int       `json:"group,omitempty"`
	KeepRel string    `json:"keep,omitempty"` // 重複檔案中保留的那一份

	Dev, Ino uint64    `json:"-"`
	KeepSize int64     `json:"-"`
	KeepMod  time.Time `json:"-"`
}

// Plan 是一份提案。
type Plan struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"` // sort、gather 或 clean
	Root      string   `json:"root"`
	Items     []*Item  `json:"items"`
	Folders   []string `json:"folders"` // Root 底下既有的資料夾
	Truncated int      `json:"truncated"`
	Skipped   int      `json:"skipped"`
	Notes     []string `json:"notes"`

	Near []string `json:"-"`              // 彙整時，勾選範圍碰到的那幾個。AI 只會知道這些，不會知道沒勾的
	Shut []string `json:"shut,omitempty"` // Root 底下不能動的資料夾，也不能把檔案放進去
}

// Same 判斷 path 上的檔案是不是還是提案當下的那一個。
func (it *Item) Same(path string, fi os.FileInfo) bool {
	st := fsx.StatOf(path, fi)
	return fsx.Regular(path, fi) && fi.Size() == it.Size && fi.ModTime().Equal(it.Mod) && st.Dev == it.Dev && st.Ino == it.Ino
}

func newItem(id int, root, rel string, fi os.FileInfo) *Item {
	st := fsx.StatOf(filepath.Join(root, rel), fi)
	return &Item{
		ID: id, Rel: rel, Name: fi.Name(), Size: fi.Size(), Alloc: st.Alloc, Mod: fi.ModTime(),
		Kind: kind.Of(fi.Name()).String(), View: kind.Viewable(fi.Name()), Source: "rule", Dev: st.Dev, Ino: st.Ino,
	}
}

func hidden(name string) bool { return strings.HasPrefix(name, ".") || name == "Icon\r" }

// Refuse 把要放進不能動的資料夾的檔案改成留在原地。
func (p *Plan) Refuse(items []*Item) {
	for _, it := range items {
		if it.Drawer != "" && slices.ContainsFunc(p.Shut, func(s string) bool { return Fold(s) == Fold(it.Drawer) }) {
			it.Drawer, it.Reason = "", "「"+it.Drawer+"」不能放東西進去，先留在原地"
		}
	}
}

// Sort 為 root 直屬的散檔產生分抽屜提案。既有的子資料夾不會被動到。
func Sort(ctx context.Context, root, home string) (*Plan, error) {
	f, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	p := &Plan{Kind: "sort", Root: root, Items: []*Item{}, Folders: []string{}, Notes: []string{}}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ents, err := f.ReadDir(256)
		for _, e := range ents {
			name := e.Name()
			if hidden(name) {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				p.Skipped++
				continue
			}
			if fsx.Hidden(fi) {
				continue
			}
			if e.IsDir() {
				switch {
				case kind.IsPackage(name):
				case name != Hold && guard.Closed(filepath.Join(root, name), home) != "":
					p.Shut = append(p.Shut, name)
				default:
					p.Folders = append(p.Folders, name)
				}
				continue
			}
			if !fsx.Regular(filepath.Join(root, name), fi) || kind.Partial(name) || kind.Shortcut(name) || !utf8.ValidString(name) {
				p.Skipped++
				continue
			}
			if len(p.Items) >= MaxItems {
				p.Truncated++
				continue
			}
			p.Items = append(p.Items, newItem(0, root, name, fi))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(p.Folders)
	sort.Slice(p.Items, func(i, j int) bool { return p.Items[i].Name < p.Items[j].Name })
	for i, it := range p.Items {
		it.ID = i + 1
		d, why := kind.Suggest(it.Name)
		it.Drawer, it.Reason = alias(d, p.Folders), why
	}
	p.foldSingles()
	p.Refuse(p.Items)
	return p, nil
}

// 只有一個檔案就開新抽屜太浪費，先併到比較大的類別。
var parents = map[string]string{
	kind.DrawerSheet: kind.DrawerDoc, kind.DrawerSlide: kind.DrawerDoc, kind.DrawerBook: kind.DrawerDoc,
	kind.DrawerReceipt: kind.DrawerDoc, kind.DrawerContract: kind.DrawerDoc,
	kind.DrawerDesign: kind.DrawerImage, kind.DrawerShot: kind.DrawerImage,
}

// foldSingles 把落單的檔案併進上層類別；併完還是落單就留在原地。既有資料夾不受影響。
func (p *Plan) foldSingles() {
	count := func() map[string]int {
		m := map[string]int{}
		for _, it := range p.Items {
			m[it.Drawer]++
		}
		return m
	}
	lone := func(m map[string]int, d string) bool {
		return d != "" && m[d] == 1 && !slices.Contains(p.Folders, d)
	}
	m := count()
	for _, it := range p.Items {
		if up := parents[it.Drawer]; up != "" && lone(m, it.Drawer) {
			it.Drawer = alias(up, p.Folders)
		}
	}
	m = count()
	for _, it := range p.Items {
		if lone(m, it.Drawer) {
			it.Drawer, it.Reason = "", "同類的只有這一個，先留在原地"
		}
	}
}

var aliases = map[string][]string{
	kind.DrawerShot:      {"Screenshots", "Screenshot", "截圖"},
	kind.DrawerImage:     {"Images", "Pictures", "Photos", "照片", "圖檔"},
	kind.DrawerVideo:     {"Videos", "Movies"},
	kind.DrawerAudio:     {"Audio", "Music", "音樂"},
	kind.DrawerDoc:       {"Documents", "Docs"},
	kind.DrawerSheet:     {"Spreadsheets", "Excel"},
	kind.DrawerSlide:     {"Slides", "Presentations"},
	kind.DrawerInstaller: {"Installers", "安裝程式"},
	kind.DrawerArchive:   {"Archives", "Zip"},
	kind.DrawerReceipt:   {"Invoices", "Receipts", "發票", "收據"},
	kind.DrawerContract:  {"Contracts"},
	kind.DrawerCode:      {"Code"},
	kind.DrawerFont:      {"Fonts", "字體"},
	kind.DrawerDesign:    {"Design", "設計"},
	kind.DrawerBook:      {"Books", "eBooks"},
}

// alias 讓離線規則沿用使用者已經建好的同義資料夾，不另外開一個。
func alias(drawer string, folders []string) string {
	if drawer == "" {
		return ""
	}
	for _, want := range append([]string{drawer}, aliases[drawer]...) {
		for _, f := range folders {
			if Fold(f) == Fold(want) {
				return f
			}
		}
	}
	return drawer
}

// Fold 把名稱正規化成比對用的形式；macOS 的檔名不分大小寫，也不分組合字形式。
func Fold(s string) string { return strings.ToLower(norm.NFC.String(s)) }

// MatchFolder 若已有同名（不分大小寫）的資料夾，就回傳既有的寫法。
func MatchFolder(name string, folders []string) string {
	for _, f := range folders {
		if Fold(f) == Fold(name) {
			return f
		}
	}
	return name
}

// CleanDrawer 檢查並整理抽屜名稱。抽屜只能是一層資料夾，不能藉機跳到別處。
func CleanDrawer(name string) (string, error) {
	name, err := cleanName(name, "抽屜")
	if err != nil {
		return "", err
	}
	if len(name) > 120 {
		return "", errors.New("抽屜名稱太長了")
	}
	if kind.IsPackage(name) {
		return "", errors.New("抽屜名稱的結尾會讓 macOS 把它當成 App 或套件")
	}
	return name, nil
}

// CleanFile 檢查新檔名。副檔名一定要跟原本的一樣，改名才不會讓檔案打不開或變成別的東西。
func CleanFile(name, old string) (string, error) {
	name, err := cleanName(name, "檔案")
	if err != nil {
		return "", err
	}
	if len(name) > 240 { // 檔案系統多半最多 255，留一點給撞名時的編號
		return "", errors.New("檔案名稱太長了")
	}
	ext := filepath.Ext(old)
	if filepath.Ext(name) != ext {
		return "", errors.New("改名不能改副檔名")
	}
	if strings.TrimSpace(strings.TrimSuffix(name, ext)) == "" {
		return "", errors.New("檔案要有名稱")
	}
	return name, nil
}

func cleanName(name, what string) (string, error) {
	if !utf8.ValidString(name) {
		return "", errors.New(what + "名稱含有無法辨識的字元")
	}
	name = strings.TrimSpace(norm.NFC.String(name))
	if name == "" {
		return "", errors.New(what + "要有名稱")
	}
	if strings.HasPrefix(name, ".") {
		return "", errors.New(what + "名稱不能用句點開頭，否則會被隱藏起來")
	}
	if strings.HasPrefix(name, "~") {
		return "", errors.New(what + "名稱不能用 ~ 開頭，在終端機裡會被當成家目錄")
	}
	if strings.ContainsAny(name, "/\\:") {
		return "", errors.New(what + "名稱不能有斜線、反斜線或冒號")
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == 0x200B || r == 0xFEFF {
			return "", errors.New(what + "名稱含有看不見的控制字元")
		}
	}
	if runtime.GOOS == "windows" && !windowsName(name) {
		return "", errors.New(`Windows 不准這個名稱：不能有 < > " | ? *，結尾不能是句點，也不能是 CON、NUL 這類保留名稱`)
	}
	return name, nil
}

var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|conin\$|conout\$|(com|lpt)[0-9¹²³])[ ]*(\.|$)`)

// windowsName 檢查 Windows 收不收這個名稱。結尾的句點會被系統默默拿掉，資料夾就對不上紀錄。
func windowsName(name string) bool {
	return !strings.ContainsAny(name, `<>"|?*`) && !strings.HasSuffix(name, ".") && !reserved.MatchString(name)
}

// Rel 把路徑轉成相對於 root 的寫法。
func relTo(root, path string) string {
	r, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return r
}
