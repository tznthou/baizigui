package peek

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"image"
	"io"
	"math"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	uni "golang.org/x/text/encoding/unicode"
)

// plain 讀純文字的開頭。strict 時（認不出的副檔名）只收確定是 UTF-8 文字的。
func plain(r io.Reader, strict bool) string {
	b := make([]byte, maxRunes*4+4)
	n, _ := io.ReadFull(r, b)
	b = b[:n]
	switch {
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}), bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		s, err := uni.UTF16(uni.LittleEndian, uni.UseBOM).NewDecoder().Bytes(b[:n&^1])
		if err != nil {
			return ""
		}
		return string(s)
	case bytes.IndexByte(b, 0) >= 0:
		return ""
	}
	b = bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF"))
	if s, ok := utf8Head(b); ok {
		return s
	}
	if strict {
		return ""
	}
	// 台灣的舊檔案多半是 Big5，其次才是 GBK。解不乾淨的就不要。
	for _, e := range []func([]byte) ([]byte, error){traditionalchinese.Big5.NewDecoder().Bytes, simplifiedchinese.GBK.NewDecoder().Bytes} {
		if s, err := e(b); err == nil {
			t := strings.TrimSuffix(string(s), "\uFFFD") // 最後一個字可能只讀到一半
			if !strings.ContainsRune(t, '\uFFFD') {
				return t
			}
		}
	}
	return ""
}

// utf8Head 去掉尾巴可能被切斷的字，再確認整段是 UTF-8。
func utf8Head(b []byte) (string, bool) {
	for i := 0; i < utf8.UTFMax && len(b) > 0; i++ {
		if utf8.Valid(b) {
			return string(b), true
		}
		b = b[:len(b)-1]
	}
	return "", false
}

// tidy 收掉多餘的空白和控制字元，並截到上限。中文字之間的空白是排版留下的，拿掉。
func tidy(s string) string {
	out := make([]rune, 0, maxRunes)
	gap, line := false, false
	for _, r := range s {
		if unicode.IsSpace(r) {
			gap = true
			line = line || r == '\n' || r == '\r'
			continue
		}
		if !unicode.IsPrint(r) || r == utf8.RuneError {
			continue
		}
		if gap && len(out) > 0 {
			if line {
				out = append(out, '\n')
			} else if !unicode.Is(unicode.Han, out[len(out)-1]) || !unicode.Is(unicode.Han, r) {
				out = append(out, ' ')
			}
		}
		gap, line = false, false
		out = append(out, r)
		if len(out) >= maxRunes {
			break
		}
	}
	return string(out)
}

const (
	maxXML  = 4 << 20   // 解壓縮後最多讀多少，免得碰到壓縮炸彈
	maxZip  = 256 << 20 // 再大的文件不看
	maxList = 4 << 20   // 壓縮檔的目錄最多讀多少；正常的文件只有幾 KB，刻意做的可以有上百萬筆
)

// meter 數著讀了多少，超過就當作讀不到。
type meter struct {
	io.ReaderAt
	left int64
}

func (m *meter) ReadAt(p []byte, off int64) (int, error) {
	if m.left -= int64(len(p)); m.left < 0 {
		return 0, errors.New("讀太多了")
	}
	return m.ReaderAt.ReadAt(p, off)
}

// unzip 打開壓縮檔。整份目錄會放進記憶體，所以目錄太大的不收，回傳 nil。
func unzip(r io.ReaderAt, size int64) *zip.Reader {
	if size > maxZip {
		return nil
	}
	m := &meter{r, maxList}
	z, err := zip.NewReader(m, size)
	if err != nil {
		return nil
	}
	m.left = math.MaxInt64 // 內容另外有上限
	return z
}

var (
	rtfCode = regexp.MustCompile(`\\u(-?\d{1,5}) ?(?:\\'[0-9a-fA-F]{2}|\?)?|((?:\\'[0-9a-fA-F]{2}[@-\[\]-z|~]?)+)|\\[a-z]+-?\d* ?|[{}\r\n]`)
	rtfHex  = regexp.MustCompile(`\\'([0-9a-fA-F]{2})`)
)

// rtfText 去掉 RTF 的排版指令，中文字碼換回文字。不求完整，用來找有沒有寫密碼。
func rtfText(b []byte) string {
	return rtfCode.ReplaceAllStringFunc(string(b), func(s string) string {
		switch {
		case strings.HasPrefix(s, `\u`) && len(s) > 2 && (s[2] == '-' || s[2] >= '0' && s[2] <= '9'):
			n, _ := strconv.Atoi(number.FindString(s))
			if s[2] == '-' {
				n = 65536 - n
			}
			return string(rune(n))
		case strings.HasPrefix(s, `\'`):
			raw := rtfHex.ReplaceAllStringFunc(s, func(h string) string {
				n, _ := strconv.ParseUint(h[2:], 16, 8)
				return string([]byte{byte(n)})
			})
			t, _ := traditionalchinese.Big5.NewDecoder().String(raw)
			return t
		case strings.HasPrefix(s, `\par`), strings.HasPrefix(s, `\line`), strings.HasPrefix(s, `\cell`), strings.HasPrefix(s, `\tab`):
			return "\n"
		}
		return ""
	})
}

// oldSecret 判斷舊格式的文件裡有沒有寫著密碼。舊 Office 檔的文字是單位元組或 UTF-16，散在檔案各處，
// 而且不一定從偶數位置開始，所以每種都試一次。
func oldSecret(b []byte, ext string) bool {
	if ext == ".rtf" {
		return secret(rtfText(b))
	}
	// 圖片之類的內容當成文字看，會湊出零星的「pwd」，所以太短的片段不算。
	runs := slices.DeleteFunc(strings.Split(printable(string(b)), "\n"), func(s string) bool { return len(s) < 6 })
	if secret(strings.Join(runs, "\n")) {
		return true
	}
	for i := range min(2, len(b)) {
		u := make([]rune, 0, len(b)/2)
		for k := i; k+1 < len(b); k += 2 {
			u = append(u, rune(b[k])|rune(b[k+1])<<8)
		}
		if secret(printable(string(u))) {
			return true
		}
	}
	return false
}

// printable 把看不懂的字元換成換行，不相干的片段才不會接在一起。
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r == utf8.RuneError || r == 0x100 || !unicode.IsPrint(r) { // 0x100 是 xls 夾在每格文字前面的記號
			return '\n'
		}
		return r
	}, s)
}

var number = regexp.MustCompile(`\d+`)

// office 讀出 Office、OpenDocument 和 EPUB 裡的文字。它們都是包著 XML 的壓縮檔。
func office(ctx context.Context, r io.ReaderAt, size int64, ext string) string {
	z := unzip(r, size)
	if z == nil {
		return ""
	}
	var parts []*zip.File
	want := map[string]bool{"t": true}
	for _, f := range z.File {
		ok := false
		switch ext {
		case ".docx":
			ok = f.Name == "word/document.xml"
		case ".pptx":
			ok = path.Dir(f.Name) == "ppt/slides" && path.Ext(f.Name) == ".xml"
		case ".xlsx", ".xlsm":
			ok = f.Name == "xl/sharedStrings.xml"
		case ".epub":
			ok = path.Ext(f.Name) == ".opf"
			want = map[string]bool{"title": true, "creator": true, "description": true, "subject": true}
		default:
			ok = f.Name == "content.xml"
			want = nil
		}
		if ok {
			parts = append(parts, f)
		}
	}
	// slide10 要排在 slide2 後面
	sort.SliceStable(parts, func(i, j int) bool { return numberIn(parts[i].Name) < numberIn(parts[j].Name) })
	var b strings.Builder
	for _, f := range parts {
		if b.Len() > maxRunes*4 || ctx.Err() != nil {
			break
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		xmlText(ctx, io.LimitReader(rc, maxXML), want, &b)
		rc.Close()
		b.WriteByte('\n')
	}
	return b.String()
}

func numberIn(s string) int {
	n, _ := strconv.Atoi(number.FindString(path.Base(s)))
	return n
}

// xmlText 收集 want 這些標籤裡的文字；want 是 nil 就全部都要。
func xmlText(ctx context.Context, r io.Reader, want map[string]bool, b *strings.Builder) {
	d := xml.NewDecoder(r)
	d.Strict = false
	in := 0
	for i := 0; b.Len() <= maxRunes*4; i++ {
		if i%1000 == 0 && ctx.Err() != nil {
			return
		}
		t, err := d.Token()
		if err != nil {
			return
		}
		switch t := t.(type) {
		case xml.StartElement:
			if want[t.Name.Local] {
				in++
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "p", "h", "si", "title", "creator", "description", "subject", "table-cell":
				b.WriteByte('\n')
			}
			if want[t.Name.Local] && in > 0 {
				in--
			}
		case xml.CharData:
			if want == nil || in > 0 {
				b.Write(t)
			}
		}
	}
}

// preview 取出 Pages、Numbers、Keynote 存檔時附的預覽圖。
func preview(r io.ReaderAt, size int64) []byte {
	z := unzip(r, size)
	if z == nil {
		return nil
	}
	for _, f := range z.File {
		if f.Name != "preview.jpg" || f.UncompressedSize64 > 8<<20 {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		defer rc.Close()
		b, err := io.ReadAll(io.LimitReader(rc, 8<<20))
		if err != nil {
			return nil
		}
		if c, _, err := image.DecodeConfig(bytes.NewReader(b)); err != nil || c.Width > 4096 || c.Height > 4096 {
			return nil
		}
		return b
	}
	return nil
}
