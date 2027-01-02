// Package kind 用檔名與副檔名判斷檔案種類，並給出離線規則的抽屜建議。
package kind

import (
	"path/filepath"
	"regexp"
	"strings"
)

// Kind 是視覺化用的六大類。
type Kind uint8

const (
	Image Kind = iota
	Media
	Document
	Archive
	Code
	Other
	N
)

var names = [N]string{"image", "media", "document", "archive", "code", "other"}

func (k Kind) String() string { return names[k] }

type entry struct {
	kind   Kind
	drawer string
}

// 抽屜名稱。
const (
	DrawerShot      = "螢幕截圖"
	DrawerImage     = "圖片"
	DrawerDesign    = "設計稿"
	DrawerVideo     = "影片"
	DrawerAudio     = "音訊"
	DrawerDoc       = "文件"
	DrawerSheet     = "試算表"
	DrawerSlide     = "簡報"
	DrawerBook      = "電子書"
	DrawerArchive   = "壓縮檔"
	DrawerInstaller = "安裝檔"
	DrawerCode      = "程式碼"
	DrawerFont      = "字型"
	DrawerReceipt   = "發票收據"
	DrawerContract  = "合約"
)

var byExt = map[string]entry{}

func add(k Kind, drawer, exts string) {
	for _, e := range strings.Fields(exts) {
		byExt["."+e] = entry{k, drawer}
	}
}

func init() {
	add(Image, DrawerImage, "jpg jpeg png gif heic heif webp bmp tif tiff avif svg ico raw cr2 cr3 nef arw dng raf orf")
	add(Image, DrawerDesign, "psd psb ai eps sketch fig xd indd afdesign afphoto afpub procreate xcf blend c4d")
	add(Media, DrawerVideo, "mp4 mov m4v mkv avi webm wmv flv mpg mpeg 3gp mts m2ts")
	add(Media, DrawerAudio, "mp3 m4a wav aac flac aiff aif ogg opus wma caf mid midi")
	add(Document, DrawerDoc, "pdf doc docx pages txt rtf md odt tex")
	add(Document, DrawerSheet, "xls xlsx xlsm numbers csv tsv ods")
	add(Document, DrawerSlide, "ppt pptx key odp")
	add(Document, DrawerBook, "epub mobi azw3")
	add(Archive, DrawerArchive, "zip rar 7z tar gz tgz bz2 xz zst")
	add(Archive, DrawerInstaller, "dmg pkg mpkg iso exe msi msix msixbundle appx appxbundle")
	add(Code, DrawerCode, "go py js mjs ts tsx jsx java kt swift c h cpp hpp cc cs rb rs php sh zsh sql html css scss vue json yaml yml toml xml ipynb lua dart r plist")
	add(Other, DrawerFont, "ttf otf ttc woff woff2")
}

// 這些是資料夾，但對使用者來說是一個檔案，不能走進去拆。
var packageExts = map[string]bool{}

func init() {
	for _, e := range strings.Fields("app bundle framework plugin kext photoslibrary musiclibrary tvlibrary aplibrary imovielibrary fcpbundle logicx band pages numbers key rtfd xcodeproj xcworkspace playground sketch lproj pkg mpkg scptd workflow prefpane qlgenerator saver component vst vst3 sparsebundle dsym xcarchive theater") {
		packageExts["."+e] = true
	}
}

// IsPackage 判斷資料夾名稱是不是 macOS 套件。
func IsPackage(dirName string) bool {
	return packageExts[strings.ToLower(filepath.Ext(dirName))]
}

// Of 回傳檔案種類。
func Of(name string) Kind {
	if e, ok := byExt[strings.ToLower(filepath.Ext(name))]; ok {
		return e.kind
	}
	return Other
}

// 打開來只會看到內容的檔案。能執行程式或可能帶巨集的（安裝檔、指令稿、網頁、svg、xlsm、舊版的 doc、xls、ppt）都不列。
var viewable = map[string]bool{}

func init() {
	for _, e := range strings.Fields(`jpg jpeg png gif heic heif webp bmp tif tiff
		mp4 mov m4v mkv avi webm wmv mpg mpeg 3gp mp3 m4a wav aac flac aiff aif ogg opus wma
		pdf docx pages txt rtf md odt xlsx numbers csv tsv ods pptx key odp epub`) {
		viewable["."+e] = true
	}
}

// Viewable 判斷能不能從百子櫃直接打開。沒列到的一律當作不行。
func Viewable(name string) bool { return viewable[strings.ToLower(filepath.Ext(name))] }

// Partial 判斷是不是還沒下載完的檔案。
func Partial(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".crdownload", ".download", ".part", ".partial", ".opdownload", ".tmp", ".aria2", ".icloud":
		return true
	}
	return false
}

// Shortcut 判斷是不是 Windows 的捷徑檔。它們放在哪裡是使用者排好的，不拿來分。
func Shortcut(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".lnk", ".url", ".appref-ms":
		return true
	}
	return false
}

// Installer 判斷是不是裝完就用不到的安裝檔。
func Installer(name string) bool {
	return byExt[strings.ToLower(filepath.Ext(name))].drawer == DrawerInstaller
}

var (
	// 「螢幕擷取畫面」是 Windows 中文版的預設檔名，「擷取」是舊版剪取工具的。後者太短，要整個檔名都是它才算。
	reShot     = regexp.MustCompile(`(?i)(螢幕截圖|螢幕快照|螢幕擷取畫面|截圖|截图|截屏|屏幕快照|^擷取[ \d()]*\.[a-z]+$|^screen ?shot|^cleanshot|^simulator screen)`)
	reReceipt  = regexp.MustCompile(`(?i)(發票|收據|繳費|帳單|(^|[^a-z])(invoice|receipt|bill)([^a-z]|$))`)
	reContract = regexp.MustCompile(`(?i)(合約|契約|協議書|(^|[^a-z])(contract|agreement|nda)([^a-z]|$))`)
)

// Suggest 用離線規則建議抽屜。認不出來時抽屜為空字串，表示留在原地。
func Suggest(name string) (drawer, reason string) {
	ext := strings.ToLower(filepath.Ext(name))
	e, known := byExt[ext]
	if known && e.drawer == DrawerImage || known && e.drawer == DrawerVideo {
		if reShot.MatchString(name) {
			return DrawerShot, "檔名是截圖的格式"
		}
	}
	if known && (e.kind == Document || e.drawer == DrawerImage) {
		if reReceipt.MatchString(name) {
			return DrawerReceipt, "檔名提到發票、收據或帳單"
		}
		if reContract.MatchString(name) {
			return DrawerContract, "檔名提到合約或協議"
		}
	}
	if known {
		return e.drawer, strings.ToUpper(strings.TrimPrefix(ext, ".")) + " 檔"
	}
	return "", "規則認不出這種檔案"
}
