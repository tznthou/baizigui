// Package peek 讀出檔案內容的一小部分，讓模型看得出它是什麼。
// 只讀不寫，也不把讀到的東西存下來。能不能交給模型、交給哪一個，由 server 決定。
package peek

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"baizigui/internal/fsx"
	"baizigui/internal/kind"
	"baizigui/internal/plan"
)

const (
	maxRunes = 1500             // 一個檔案最多給模型看多少字；開頭通常就夠判斷，也塞得進本機模型的上下文
	enough   = 12               // 少於這個字數就當作沒有文字，改看畫面
	maxPDF   = 32 << 20         // 再大的 PDF 要整份放進記憶體，不划算
	maxOld   = 4 << 20          // 舊格式的文件，找密碼時最多讀多少
	Side     = 640              // 給模型看的圖，長邊幾個像素
	patience = 10 * time.Second // 一個檔案最多花多久讀文字，免得卡在刻意做壞的檔案上
)

// Sample 是給模型看的內容。Text 和 Image 只會有一個。
type Sample struct {
	Text  string
	Image []byte
	Mime  string
}

// Shot 把檔案畫成一張圖。
type Shot func(ctx context.Context, path string) (img []byte, mime string, err error)

var (
	// ErrPrivate 表示檔案看起來放著密碼或金鑰，刻意不看。
	ErrPrivate = errors.New("看起來是密碼、金鑰或設定檔，不看內容")
	// ErrNothing 表示這種檔案沒有可以給模型看的內容。
	ErrNothing = errors.New("這種檔案看不了內容")
)

var (
	privateExt  = regexp.MustCompile(`(?i)\.(pem|p12|pfx|ppk|kdbx?|jks|keystore|cer|crt|csr|asc|gpg|ovpn|env|agilekeychain|1pux|opvault|json|ya?ml|toml|plist|xml|ini|conf|cfg)$`)
	privateName = regexp.MustCompile(`(?i)(密碼|金鑰|私鑰|助記詞|恢復碼|復原碼|備用碼|password|passwd|credential|secret|token|api.?key|private.?key|recovery.?(code|key)|seed.?phrase|backup.?code|^id_(rsa|dsa|ecdsa|ed25519))`)
	// 各家金鑰固定的開頭。最後兩個是登入憑證（JWT）和寫著密碼的連線網址。
	privateBody = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY|\b(sk-[A-Za-z0-9_-]{20,}|A[KS]IA[0-9A-Z]{16}|gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,}|xox[abprs]-[A-Za-z0-9-]{10,}` +
		`|AIza[A-Za-z0-9_-]{35}|GOCSPX-[A-Za-z0-9_-]{20,}|[rs]k_live_[A-Za-z0-9]{16,}|glpat-[A-Za-z0-9_-]{20,}|npm_[A-Za-z0-9]{36}|hf_[A-Za-z0-9]{30,}|SG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}|\d{8,10}:AA[A-Za-z0-9_-]{33}` +
		`|eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}|[a-z][a-z0-9+]{2,15}://[^\s/:@]{1,64}:[^\s/@]{1,128}@[^\s/])`)
)

// 內文寫著密碼的樣子。只要像就不看：少看一個檔案，頂多分得沒那麼準。
var secretText = []*regexp.Regexp{
	// 密碼：abc、password=abc、"pwd": "abc"
	regexp.MustCompile(`(?i)(密碼|密码|口令|金鑰|私鑰|助記詞|恢復碼|復原碼|備用碼|pass ?word|passwd|passcode|passphrase|\bpwd|(?-i:\bPIN) ?碼?|api[ _-]?key|(client|access|secret)[ _-]?(secret|key|token)|private[ _-]?key|recovery[ _-]?(code|key)s?|seed ?phrase)\s*(是|為|为|is)?\s*["'”」)）]?\s*[:：=＝]\s*\S`),
	// 密碼 abc123、Password is abc123
	regexp.MustCompile(`(?i)(密碼|密码)\s*(是|為|为)?\s*[!-~]{4,}`),
	regexp.MustCompile(`(?i)\b(password|passwd|passcode|pwd|(?-i:PIN))\s+(is\s+)?[!-~]*\d`),
	// 表格的欄位名稱，例如瀏覽器匯出的密碼清單
	regexp.MustCompile(`(?im)(^|[,;|\t])[ "]*(密碼|密码|password|passwd|pwd)[ "]*($|[,;|\t\r])`),
}

// secret 判斷內文看起來有沒有寫著密碼或金鑰。
func secret(text string) bool {
	return privateBody.MatchString(text) || slices.ContainsFunc(secretText, func(re *regexp.Regexp) bool { return re.MatchString(text) })
}

// Private 判斷檔名看起來是不是放著密碼或金鑰。設定檔常夾帶金鑰，也算在內。
func Private(name string) bool {
	return privateExt.MatchString(name) || privateName.MatchString(name)
}

var vague = regexp.MustCompile(`(?i)^(img|dsc|dscf|dscn|pxl|mvimg|vid|gopr|image|photo|picture|scan|scanned|untitled|unnamed|unknown|download|document|doc|file|new|screen ?shot|line_album|messenger|received|未命名|未知|掃描|下載|文件|新文件|新增|圖片|照片|相片|影像|螢幕截圖|螢幕快照|螢幕擷取畫面|擷取|截圖|屏幕截图|截图|截屏|檔案)?([ _.,()-]|\d|copy|副本|拷貝|上午|下午|am|pm|at|年|月|日)*$|^[0-9a-f-]{12,}$`)

// Vague 判斷檔名是不是看不出內容，例如 IMG_4210。這種檔案最需要看內容，所以排前面。
func Vague(name string) bool {
	return vague.MatchString(strings.TrimSuffix(name, filepath.Ext(name)))
}

// open 打開檔案，並確認打開的就是提案時的那一個：檢查完到打開之間可能被換掉。
func open(path string, it *plan.Item) (*os.File, os.FileInfo, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil || !it.Same(path, fi) {
		f.Close()
		return nil, nil, ErrNothing
	}
	return f, fi, nil
}

// Read 讀出檔案的一小部分。vision 是 false 時只看文字。
func Read(ctx context.Context, path string, it *plan.Item, vision bool, shot Shot) (Sample, error) {
	if Private(it.Name) {
		return Sample{}, ErrPrivate
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return Sample{}, err
	}
	// 只存在雲端的檔案一讀就會下載，反而吃掉空間。
	if !it.Same(path, fi) || fsx.Dataless(fi) {
		return Sample{}, ErrNothing
	}
	draw := func() (Sample, error) {
		if !vision {
			return Sample{}, ErrNothing
		}
		img, mime, err := shot(ctx, path)
		if ctx.Err() != nil {
			return Sample{}, ctx.Err()
		}
		if err != nil || len(img) == 0 {
			return Sample{}, ErrNothing
		}
		return Sample{Image: img, Mime: mime}, nil
	}
	ext := strings.ToLower(filepath.Ext(it.Name))
	k := kind.Of(it.Name)
	if k == kind.Image {
		return draw()
	}
	if k == kind.Media || k == kind.Archive {
		return Sample{}, ErrNothing
	}
	f, fi, err := open(path, it)
	if err != nil {
		return Sample{}, err
	}
	defer f.Close()
	head := make([]byte, 4096)
	n, _ := f.ReadAt(head, 0)
	if privateBody.Match(head[:n]) {
		return Sample{}, ErrPrivate
	}
	short, stop := context.WithTimeout(ctx, patience)
	defer stop()
	text := ""
	switch ext {
	case ".docx", ".pptx", ".xlsx", ".xlsm", ".odt", ".ods", ".odp", ".epub":
		text = office(short, f, fi.Size(), ext)
	case ".pages", ".numbers", ".key":
		if img := preview(f, fi.Size()); img != nil && vision {
			return Sample{Image: img, Mime: "image/jpeg"}, nil
		}
	case ".pdf":
		if fi.Size() <= maxPDF {
			b := make([]byte, fi.Size()) // 大小已經知道，一次要好，不要邊讀邊放大
			if _, err := io.ReadFull(f, b); err == nil {
				text = pdfText(short, b)
			}
		}
	case ".doc", ".xls", ".ppt", ".rtf":
		// 這幾種只交畫面，但畫面上一樣看得到密碼，所以先找過一遍。
		if b, err := io.ReadAll(io.LimitReader(f, maxOld)); err != nil || oldSecret(b, ext) {
			return Sample{}, ErrPrivate
		}
	case ".mobi", ".azw3":
	default:
		text = plain(f, k == kind.Other)
	}
	if ctx.Err() != nil {
		return Sample{}, ctx.Err()
	}
	raw := text
	text = tidy(text)
	if secret(raw) || secret(text) { // 整理過會少掉欄位之間的空白，所以兩種都看
		return Sample{}, ErrPrivate
	}
	if len([]rune(text)) >= enough {
		return Sample{Text: text}, nil
	}
	if k != kind.Document {
		return Sample{}, ErrNothing
	}
	return draw() // 掃描的 PDF、舊格式的文件沒有文字，只能看畫面
}
