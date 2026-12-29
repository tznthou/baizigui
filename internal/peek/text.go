package peek

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"image"
	"io"
	"path"
	"regexp"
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

const maxXML = 4 << 20 // 解壓縮後最多讀多少，免得碰到壓縮炸彈

var number = regexp.MustCompile(`\d+`)

// office 讀出 Office、OpenDocument 和 EPUB 裡的文字。它們都是包著 XML 的壓縮檔。
func office(ctx context.Context, r io.ReaderAt, size int64, ext string) string {
	z, err := zip.NewReader(r, size)
	if err != nil {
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
	z, err := zip.NewReader(r, size)
	if err != nil {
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
