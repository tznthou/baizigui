package peek

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"golang.org/x/text/encoding/traditionalchinese"

	"baizigui/internal/fsx"
	"baizigui/internal/plan"
)

var noShot = func(context.Context, string) ([]byte, string, error) { return nil, "", errors.New("沒有圖") }

// see 把內容寫成檔案，走一遍真的讀取流程。
func see(t *testing.T, name string, data []byte, vision bool, shot Shot) (Sample, error) {
	t.Helper()
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := plan.Sort(context.Background(), d, "")
	if err != nil || len(p.Items) != 1 {
		t.Fatalf("%v %+v", err, p)
	}
	return Read(context.Background(), filepath.Join(d, name), p.Items[0], vision, shot)
}

func zipped(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, s := range files {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(s))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func Test讀得出各種文件的文字(t *testing.T) {
	const say = "十一月電費繳費通知單，台灣電力公司"
	big5, err := traditionalchinese.Big5.NewEncoder().Bytes([]byte(say))
	if err != nil {
		t.Fatal(err)
	}
	utf16 := []byte{0xFF, 0xFE}
	for _, r := range say {
		utf16 = append(utf16, byte(r), byte(r>>8))
	}
	for name, data := range map[string][]byte{
		"a.txt":    []byte(say),
		"bom.txt":  append([]byte("\xEF\xBB\xBF"), say...),
		"big5.txt": big5,
		"u16.csv":  utf16,
		"怪檔案":      []byte(say),
		"a.docx":   zipped(t, map[string]string{"word/document.xml": `<w:document xmlns:w="w"><w:p><w:r><w:t>十一月電費</w:t></w:r><w:r><w:t>繳費通知單，台灣電力公司</w:t></w:r></w:p><w:instrText>不要這個</w:instrText></w:document>`}),
		"a.xlsx":   zipped(t, map[string]string{"xl/sharedStrings.xml": `<sst><si><t>` + say + `</t></si></sst>`}),
		"a.odt":    zipped(t, map[string]string{"content.xml": `<office:text xmlns:office="o" xmlns:text="t"><text:p>` + say + `</text:p></office:text>`}),
		"a.epub":   zipped(t, map[string]string{"OEBPS/content.opf": `<package xmlns:dc="d"><dc:title>` + say + `</dc:title><meta>不要這個</meta></package>`}),
		"a.pdf":    pdf(t, true, say),
		"舊.pdf":    pdf(t, false, say),
	} {
		s, err := see(t, name, data, true, noShot)
		if err != nil || s.Text != say {
			t.Errorf("%s：%q %v", name, s.Text, err)
		}
	}
}

func Test投影片照頁碼排(t *testing.T) {
	m := map[string]string{"ppt/notesSlides/notesSlide1.xml": "<a:t>備忘稿不看</a:t>"}
	for i := 1; i <= 11; i++ {
		m[fmt.Sprintf("ppt/slides/slide%d.xml", i)] = fmt.Sprintf("<a:p><a:t>第%d頁內容</a:t></a:p>", i)
	}
	s, err := see(t, "a.pptx", zipped(t, m), false, noShot)
	if err != nil || !strings.HasPrefix(s.Text, "第1頁內容\n第2頁內容\n第3頁") || !strings.HasSuffix(s.Text, "第11頁內容") {
		t.Errorf("%q %v", s.Text, err)
	}
}

func Test只拿開頭(t *testing.T) {
	s, err := see(t, "a.txt", []byte(strings.Repeat("字", 100000)), false, noShot)
	if err != nil || len([]rune(s.Text)) != maxRunes {
		t.Errorf("%d %v", len([]rune(s.Text)), err)
	}
}

func Test密碼和金鑰不看(t *testing.T) {
	shot := func(context.Context, string) ([]byte, string, error) {
		t.Error("不該畫出來")
		return []byte("x"), "image/png", nil
	}
	for _, n := range []string{"server.pem", "我的密碼.txt", "Passwords.csv", "id_rsa", "config.json", "docker.YAML", "GitHub recovery codes.txt", "錢包助記詞.png", "api_key.txt"} {
		if _, err := see(t, n, []byte("普通的內容普通的內容普通的內容"), true, shot); !errors.Is(err, ErrPrivate) {
			t.Errorf("%s：%v", n, err)
		}
	}
	long := strings.Repeat("前言", 100)
	x := strings.Repeat("Ab1", 30)
	for _, body := range []string{"-----BEGIN OPENSSH PRIVATE KEY-----\nabc", long + "\nAKIAABCDEFGHIJKLMNOP 說明文字", "token=ghp_abcdefghijklmnopqrstuvwxyz0123456789",
		"記一下 github_pat_" + x, "記一下 AIza" + x[:35], "記一下 GOCSPX-" + x[:28], "記一下 sk_live_" + x[:24], "記一下 rk_live_" + x[:24], "記一下 glpat-" + x[:20], "記一下 npm_" + x[:36], "記一下 hf_" + x[:34],
		"記一下 SG." + x[:22] + "." + x[:43], "記一下 123456789:AA" + x[:33], "記一下 ASIAABCDEFGHIJKLMNOP", "記一下 eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.abc", "記一下 postgres://admin:hunter2@db.example.com/x"} {
		for _, n := range []string{"筆記.txt", "a.key", "無副檔名"} {
			if _, err := see(t, n, []byte(body), true, shot); !errors.Is(err, ErrPrivate) {
				t.Errorf("%s %q：%v", n, body[:10], err)
			}
		}
	}
}

func Test沒有文字才看畫面(t *testing.T) {
	shot := func(context.Context, string) ([]byte, string, error) { return []byte("圖"), "image/png", nil }
	var j bytes.Buffer
	if err := jpeg.Encode(&j, image.NewGray(image.Rect(0, 0, 9, 9)), nil); err != nil {
		t.Fatal(err)
	}
	pages := zipped(t, map[string]string{"preview.jpg": j.String()})
	for _, c := range []struct {
		name   string
		data   []byte
		vision bool
		image  string
	}{
		{"a.jpg", []byte("x"), true, "圖"},
		{"a.jpg", []byte("x"), false, ""},
		{"掃描.pdf", pdf(t, true, ""), true, "圖"},
		{"掃描.pdf", pdf(t, true, ""), false, ""},
		{"a.doc", []byte("舊格式"), true, "圖"},
		{"a.pages", pages, true, j.String()},
		{"a.pages", pages, false, ""},
		{"a.mp4", []byte("x"), true, ""},
		{"a.zip", pages, true, ""},
		{"亂碼.xyz", []byte{1, 2, 3, 0, 200, 201, 202, 203, 204, 205, 206, 207, 208, 209, 210}, true, ""},
		{"短.go", []byte("package a"), true, ""},
	} {
		s, err := see(t, c.name, c.data, c.vision, shot)
		if string(s.Image) != c.image || s.Text != "" || (c.image == "") != errors.Is(err, ErrNothing) {
			t.Errorf("%s 看圖=%v：%d 位元組 %q %v", c.name, c.vision, len(s.Image), s.Text, err)
		}
	}
}

func Test提案後被換掉就不看(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "a.txt")
	_ = os.WriteFile(path, []byte("原本的內容原本的內容原本的內容"), 0o600)
	p, err := plan.Sort(context.Background(), d, "")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(path, []byte("換過的內容換過的內容換過的內容換過"), 0o600)
	if s, err := Read(context.Background(), path, p.Items[0], true, noShot); !errors.Is(err, ErrNothing) {
		t.Errorf("%q %v", s.Text, err)
	}
}

// 檢查完到打開之間被換掉的，不能拿去給模型看。
func Test打開的不是原本那個就不看(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "a.txt")
	_ = os.WriteFile(path, []byte("原本"), 0o600)
	p, err := plan.Sort(context.Background(), d, "")
	if err != nil {
		t.Fatal(err)
	}
	f, _, err := open(path, p.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	_ = os.WriteFile(path, []byte("換成別的內容"), 0o600)
	if f, _, err := open(path, p.Items[0]); !errors.Is(err, ErrNothing) || f != nil {
		t.Errorf("%v", err)
	}
}

func Test只在雲端的檔案不碰(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "a.jpg")
	_ = os.WriteFile(path, nil, 0o600)
	if err := os.Truncate(path, 1<<20); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(path); err != nil || !fsx.Dataless(fi) {
		t.Skip("這個檔案系統做不出只有佔位的檔案")
	}
	p, err := plan.Sort(context.Background(), d, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Read(context.Background(), path, p.Items[0], true, func(context.Context, string) ([]byte, string, error) {
		t.Error("一讀就會觸發下載")
		return []byte("x"), "image/png", nil
	})
	if !errors.Is(err, ErrNothing) {
		t.Error(err)
	}
}

func Test看得出檔名沒意義(t *testing.T) {
	for n, want := range map[string]bool{
		"IMG_4210.png": true, "DSC00012 (1).jpg": true, "未命名.pdf": true, "20261103_120000.jpg": true, "螢幕截圖 2026-12-10 上午9.00.12.png": true,
		"螢幕擷取畫面 2024-06-22 213654.png": true, "螢幕擷取畫面 (3).png": true, "擷取.PNG": true, "屏幕截图 2024-06-22 213654.png": true, "擷取重點.png": false, "螢幕擷取畫面 登入錯誤.png": false,
		"3f2a9c1be77d40aa.pdf": true, "scan0001.pdf": true, "下載 (3).pdf": true, "Screenshot 2026-12-01 at 9.41.00 AM.png": true,
		"電費帳單 2026-11.pdf": false, "IMG 京都.png": false, "invoice_apple_1203.pdf": false, "讀書筆記.md": false, "newsletter.pdf": false, "decade.txt": false,
	} {
		if Vague(n) != want {
			t.Errorf("%s 應該是 %v", n, want)
		}
	}
}

// pdf 做出一份最小的 PDF。packed 時照新版的寫法，把物件壓在一起、字型附對照表；否則照舊版寫法用 Big5。
func pdf(t testing.TB, packed bool, say string) []byte {
	t.Helper()
	flate := func(s string) string {
		var b bytes.Buffer
		w := zlib.NewWriter(&b)
		_, _ = w.Write([]byte(s))
		_ = w.Close()
		return b.String()
	}
	stream := func(n int, dict, s string) string {
		s = flate(s)
		return fmt.Sprintf("%d 0 obj\n<<%s/Filter/FlateDecode/Length %d>>\nstream\n%s\nendstream\nendobj\n", n, dict, len(s), s)
	}
	show := ""
	font, cmap := "", ""
	if packed {
		var codes, table strings.Builder
		for i, r := range []rune(say) {
			fmt.Fprintf(&codes, "%04X", i+3)
			fmt.Fprintf(&table, "<%04X> <%04X>\n", i+3, r)
		}
		cmap = "1 begincodespacerange <0000> <FFFF> endcodespacerange\n1 beginbfchar\n" + table.String() + "endbfchar"
		font = "<</Type/Font/Subtype/Type0/Encoding/Identity-H/ToUnicode 6 0 R>>"
		show = "[<" + codes.String() + ">] TJ"
	} else {
		b, err := traditionalchinese.Big5.NewEncoder().Bytes([]byte(say))
		if err != nil {
			t.Fatal(err)
		}
		font = "<</Type/Font/Subtype/Type0/Encoding/ETen-B5-H>>"
		show = fmt.Sprintf("<%X> Tj", b)
	}
	objs := []string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[3 0 R]/Count 1/Resources<</Font<</F1 4 0 R>>>>>>", "<</Type/Page/Parent 2 0 R/Contents 5 0 R>>", font}
	out := "%PDF-1.7\n"
	if packed {
		head, body := "", ""
		for i, o := range objs {
			head += fmt.Sprintf("%d %d ", i+1, len(body))
			body += o + "\n"
		}
		out += stream(9, fmt.Sprintf("/Type/ObjStm/N %d/First %d", len(objs), len(head)), head+body)
	} else {
		for i, o := range objs {
			out += fmt.Sprintf("%d 0 obj\n%s\nendobj\n", i+1, o)
		}
	}
	out += stream(5, "", "q 1 0 0 1 0 0 cm BT /F1 12 Tf 72 720 Td "+show+" ET Q")
	out += stream(6, "", cmap)
	return []byte(out + "trailer\n<</Root 1 0 R/Size 10>>\n%%EOF")
}

func TestPDF的各種寫法(t *testing.T) {
	ctx := context.Background()
	page := func(font, body string) []byte {
		return fmt.Appendf(nil, "%%PDF-1.4\n1 0 obj<</Pages 2 0 R>>endobj 2 0 obj<</Kids[3 0 R]>>endobj 3 0 obj<</Resources<</Font<</F %s>>/XObject<</X 7 0 R>>>>/Contents[5 0 R]>>endobj\n"+
			"7 0 obj<</Subtype/Form/Length 27>>stream\nBT /F 9 Tf (from form) Tj ET\nendstream endobj\n5 0 obj<</Length 8 0 R>>stream\n%s\nendstream endobj trailer<</Root 1 0 R>>", font, body)
	}
	plainFont := "<</Subtype/Type1>>"
	for name, c := range map[string]struct{ font, body, want string }{
		"跳脫字元":    {plainFont, `BT /F 9 Tf (a\(b\)\101 \(c) Tj ET`, "a(b)A (c"},
		"位移當空白":   {plainFont, `BT /F 9 Tf [(Hel) -20 (lo) -300 (World)] TJ ET`, "Hello World"},
		"換行":      {plainFont, `BT /F 9 Tf (one) Tj 0 -12 Td (two) Tj T* (three) Tj ET`, "one\ntwo\nthree"},
		"同一行":     {plainFont, `BT /F 9 Tf 1 0 0 1 9 50 Tm (one) Tj 1 0 0 1 40 50 Tm (two) Tj ET`, "one two"},
		"自訂編碼":    {"<</Subtype/Type1/Encoding<</Differences[1/H/i/space/fi]>>>>", "BT /F 9 Tf (\\001\\002\\003\\004) Tj ET", "Hi fi"},
		"包在表單裡":   {plainFont, `/X Do`, "from form"},
		"夾帶圖片":    {plainFont, "BI /W 1 ID \x01(((\x02 EI BT /F 9 Tf (after) Tj ET", "after"},
		"字型沒有對照表": {"<</Subtype/Type0/Encoding/Identity-H>>", "BT /F 9 Tf <00030004> Tj ET", ""},
	} {
		if got := tidy(pdfText(ctx, page(c.font, c.body))); got != c.want {
			t.Errorf("%s：%q，應該是 %q", name, got, c.want)
		}
	}
	if got := pdfText(ctx, append(page(plainFont, "BT /F 9 Tf (secret) Tj ET"), "/Encrypt 9 0 R"...)); got != "" {
		t.Errorf("加密的不該讀：%q", got)
	}
}

func Test對照表的範圍寫法(t *testing.T) {
	f := &pdfFont{wide: 2, codes: map[uint32]string{}}
	f.cmap([]byte("begincodespacerange <00> <FF> endcodespacerange 2 beginbfrange <10> <12> <0041> <20> <21> [<96FB> <8CBB>] endbfrange"))
	if got := f.decode([]byte{0x10, 0x12, 0x20, 0x21, 0x99}); got != "AC電費\uFFFD" {
		t.Errorf("%q", got)
	}
}

func Test惡意檔案有上限(t *testing.T) {
	loop := "1 0 obj<</Pages 2 0 R>>endobj 2 0 obj<</Kids[2 0 R 3 0 R]>>endobj 3 0 obj<</Kids[2 0 R]/Contents 3 0 R>>endobj trailer<</Root 1 0 R>>"
	var bomb bytes.Buffer
	z := zlib.NewWriter(&bomb)
	_, _ = z.Write(make([]byte, 12<<20))
	_ = z.Close()
	many := "trailer<</Root 1 0 R>>1 0 obj<</Pages 2 0 R>>endobj 2 0 obj<</Kids["
	for i := 10; i < 20; i++ {
		many += fmt.Sprintf("%d 0 R ", i)
	}
	many += "]>>endobj "
	for i := 10; i < 20; i++ {
		many += fmt.Sprintf("%d 0 obj<</Type/ObjStm/N 1/First 4/Filter/FlateDecode/Length %d>>stream\n%s\nendstream endobj ", i, bomb.Len(), bomb.String())
	}
	for name, b := range map[string]string{
		"繞圈":   loop,
		"壓縮炸彈": many,
		"很深":   "trailer<</Root 1 0 R>>1 0 obj" + strings.Repeat("[", 1<<17),
		"很深字典": "trailer<</Root 1 0 R>>1 0 obj" + strings.Repeat("<</a", 1<<15),
	} {
		t0 := time.Now()
		pdfText(context.Background(), []byte(b))
		if d := time.Since(t0); d > 20*time.Second { // 正常不到一秒，開競態檢查時會慢十幾倍
			t.Errorf("%s 花了 %v", name, d)
		}
	}
	d := &pdfDoc{ctx: context.Background(), data: []byte(many), at: map[int]int{}, inner: map[int][]byte{}, left: 10 << 20}
	at := strings.Index(many, "10 0 obj") + len("10 0 obj")
	if _, b := d.stream(at); len(b) != maxStream || d.left != 2<<20 {
		t.Errorf("一段最多 %d：%d，剩 %d", maxStream, len(b), d.left)
	}
	if _, b := d.stream(at); len(b) != 2<<20 {
		t.Errorf("總量用完就停：%d", len(b))
	}
	xml := "<a>" + strings.Repeat("<b>", 1<<16)
	if _, err := see(t, "a.odt", zipped(t, map[string]string{"content.xml": xml}), false, noShot); !errors.Is(err, ErrNothing) {
		t.Error(err)
	}
}

func FuzzPDF(f *testing.F) {
	f.Add(pdf(f, true, "電費"))
	f.Add(pdf(f, false, "電費"))
	f.Add([]byte("trailer<</Root 1 0 R>>1 0 obj<</Pages 1 0 R/Contents 1 0 R/Length 9>>stream\nBI ID EI (\\"))
	f.Fuzz(func(t *testing.T, b []byte) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		pdfText(ctx, b)
		if ctx.Err() != nil {
			t.Fatal("太久")
		}
	})
}

func utf16le(s string) string {
	var b []byte
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u), byte(u>>8))
	}
	return string(b)
}

// 舊格式的文件只交畫面，畫面上一樣看得到密碼。
func Test舊格式的文件寫著密碼也不看(t *testing.T) {
	shot := func(context.Context, string) ([]byte, string, error) { return []byte("圖"), "image/png", nil }
	junk := "\xd0\xcf\x11\xe0\x00\x01\xff\xfe\x02"
	for _, c := range []struct {
		name, data string
		private    bool
	}{
		{"a.rtf", `{\rtf1\ansi 銀行\par Password: hunter2\par}`, true},
		{"a.rtf", `{\rtf1\ansi\ansicpg950 \'b1\'4b\'bdX\u-230?hunter2}`, true},  // 密碼：，Big5
		{"a.rtf", `{\rtf1\ansi\uc1 \u23494?\u30908?\u-230?{\b hunter2}}`, true}, // 密碼：，Unicode
		{"a.rtf", `{\rtf1\ansi 會議記錄\par \u20027?\u25345?\u20154?}`, false},
		{"a.doc", junk + "My notes. Password: hunter2" + junk, true},
		{"a.doc", junk + utf16le("銀行的密碼：hunter2") + junk, true},
		{"a.doc", junk + "\x00" + utf16le("銀行的密碼：hunter2") + junk, true}, // 沒對齊
		{"a.doc", junk + utf16le("會議記錄：主持人說明時程") + junk, false},
		{"a.doc", junk + "pwd\x00\x0112" + junk, false}, // 圖片裡湊巧的字
		{"a.xls", junk + "\x02\x00\x01" + utf16le("帳號") + "\x02\x00\x01" + utf16le("密碼") + "\x08\x00\x00abcdefgh", true},
		{"a.ppt", junk + utf16le("第三季業績") + junk, false},
	} {
		s, err := see(t, c.name, []byte(c.data), true, shot)
		if errors.Is(err, ErrPrivate) != c.private || !c.private && string(s.Image) != "圖" {
			t.Errorf("%s %q：%q %v", c.name, c.data, s.Image, err)
		}
	}
}

// 記憶體是一次要到的，不能只看時間。
func Test惡意檔案不會吃光記憶體(t *testing.T) {
	many := func(s string) []byte {
		return []byte("trailer<</Root 1 0 R>>1 0 obj" + strings.Repeat(s, (8<<20)/len(s)))
	}
	var list bytes.Buffer
	z := zip.NewWriter(&list)
	for i := range 200000 {
		if _, err := z.CreateHeader(&zip.FileHeader{Name: strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	_ = z.Close()
	for name, f := range map[string]func(){
		"很長的陣列":   func() { pdfText(context.Background(), bytes.Replace(many("1 a "), []byte("obj"), []byte("obj["), 1)) },
		"很長的字典":   func() { pdfText(context.Background(), bytes.Replace(many("/a[]"), []byte("obj"), []byte("obj<<"), 1)) },
		"很多 Root": func() { pdfText(context.Background(), many("/Root 1 0 R ")) },
		"壓縮檔的目錄": func() {
			if unzip(bytes.NewReader(list.Bytes()), int64(list.Len())) != nil {
				t.Error("目錄太大應該不收")
			}
		},
	} {
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		f()
		runtime.ReadMemStats(&b)
		if n := (b.TotalAlloc - a.TotalAlloc) >> 20; n > 64 {
			t.Errorf("%s 前後要了 %d MB", name, n)
		}
	}
}

func Test內文寫著密碼就不看(t *testing.T) {
	yes := []string{
		"網銀帳號 abc\n密碼：hunter2", "密碼: 1234", "家裡 Wi-Fi 密碼 abcd1234", "密碼是abcd1234", "Password: hunter2", "password = x", `{"password": "abc"}`,
		"My password is hunter2 ok", "PIN 碼：0000", "PIN 1234", "pwd=abc", "name,url,username,password\na,b,c,d", "網站\t帳號\t密碼\nx\ty\tz", "帳號\n密碼\nabc\nqwerty",
		"助記詞：apple banana", "API key: abcdef", "client_secret=abc", "還原用的復原碼：\n1111-2222", "密碼（銀行）\n密碼）：abc",
	}
	no := []string{
		"這份講義介紹密碼學的歷史和應用", "附件密碼為您的身分證字號後四碼", "How to reset a forgotten password in this app", "請妥善保管您的密碼，不要告訴別人", "會議記錄：主持人說明時程", "pinned 3 items to the board", "secretary: 王小姐",
	}
	for i, list := range [][]string{yes, no} {
		for _, s := range list {
			body := "這是一份隨手寫的筆記，內容很普通。\n" + s
			_, err := see(t, "筆記.txt", []byte(body), false, noShot)
			if errors.Is(err, ErrPrivate) != (i == 0) || i == 1 && err != nil {
				t.Errorf("%q：%v", s, err)
			}
		}
	}
	// 文件和試算表裡的也算
	x := zipped(t, map[string]string{"xl/sharedStrings.xml": "<sst><si><t>網站</t></si><si><t>帳號</t></si><si><t>密碼</t></si><si><t>abcdefgh</t></si></sst>"})
	if _, err := see(t, "清單.xlsx", x, false, noShot); !errors.Is(err, ErrPrivate) {
		t.Errorf("試算表：%v", err)
	}
}
