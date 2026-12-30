package peek

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/hex"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// 這裡只做一件事：拿出前幾頁的文字，讓模型知道這份 PDF 在講什麼。
// 不求排版正確，看不懂的就跳過。PDF 常是別人寄來的，所以每一步都有上限。
const (
	maxPages  = 3
	maxStream = 8 << 20  // 一段解壓縮後的上限
	maxTotal  = 48 << 20 // 全部解壓縮的上限
	maxDepth  = 40
	maxObjs   = 300000
	maxParts  = 100000 // 一個物件裡最多幾個值；正常的頂多幾千個
)

type (
	pdfName string
	pdfOp   string
	pdfRef  int
	pdfStr  []byte
	pdfDict map[string]any
)

type pdfDoc struct {
	ctx   context.Context
	data  []byte
	at    map[int]int // 物件編號 -> 內容開始的位置
	inner map[int][]byte
	left  int // 還能解壓縮多少
}

var (
	reObj  = regexp.MustCompile(`(\d{1,9})[ \r\n\t]+\d{1,5}[ \r\n\t]+obj`)
	reRoot = regexp.MustCompile(`^/Root[ \r\n\t]+(\d{1,9})[ \r\n\t]+\d{1,5}[ \r\n\t]+R`)
)

func pdfText(ctx context.Context, data []byte) (text string) {
	defer func() {
		if recover() != nil { // 格式再怪也只是看不到內容，不能讓程式停掉
			text = ""
		}
	}()
	if bytes.Contains(data, []byte("/Encrypt")) {
		return "" // 有加密的不碰
	}
	d := &pdfDoc{ctx: ctx, data: data, at: map[int]int{}, inner: map[int][]byte{}, left: maxTotal}
	for _, m := range reObj.FindAllSubmatchIndex(data, maxObjs) {
		n, _ := strconv.Atoi(string(data[m[2]:m[3]]))
		d.at[n] = m[1] // 同一個編號出現多次時，後面的是新版
	}
	for _, p := range d.at {
		if bytes.Contains(data[p:min(p+400, len(data))], []byte("/ObjStm")) {
			d.unpack(p)
		}
		if ctx.Err() != nil {
			return ""
		}
	}
	var last []byte // 改過的 PDF 會有好幾個，最後一個才是新的
	for end := len(data); last == nil; {
		if end = bytes.LastIndex(data[:end], []byte("/Root")); end < 0 || ctx.Err() != nil {
			return ""
		}
		if m := reRoot.FindSubmatch(data[end:min(end+64, len(data))]); m != nil {
			last = m[1]
		}
	}
	n, _ := strconv.Atoi(string(last))
	root, _ := d.get(pdfRef(n)).(pdfDict)
	w := &pdfWriter{doc: d}
	d.pages(root["Pages"], nil, map[int]bool{}, new(int), w)
	if !w.legible() {
		return ""
	}
	return w.b.String()
}

// unpack 打開壓在一起的物件。
func (d *pdfDoc) unpack(p int) {
	dict, body := d.stream(p)
	if dict == nil || dict["Type"] != pdfName("ObjStm") {
		return
	}
	n, first := toInt(dict["N"]), toInt(dict["First"])
	if first <= 0 || first > len(body) || n > maxObjs {
		return
	}
	head := &pdfLex{b: body[:first]}
	for range n {
		num, ok1 := head.next(0).(float64)
		off, ok2 := head.next(0).(float64)
		if !ok1 || !ok2 {
			return
		}
		if o := first + int(off); off >= 0 && o < len(body) {
			d.inner[int(num)] = body[o:]
		}
	}
}

// get 順著參照找到真正的物件；串流只回傳它的字典。
func (d *pdfDoc) get(v any) any {
	for range 10 {
		r, ok := v.(pdfRef)
		if !ok {
			return v
		}
		if p, ok := d.at[int(r)]; ok {
			v = (&pdfLex{b: d.data, i: p}).next(0)
		} else if b, ok := d.inner[int(r)]; ok {
			v = (&pdfLex{b: b}).next(0)
		} else {
			return nil
		}
	}
	return nil
}

func (d *pdfDoc) dict(v any) pdfDict { m, _ := d.get(v).(pdfDict); return m }

// load 取出參照指到的串流。
func (d *pdfDoc) load(v any) (pdfDict, []byte) {
	r, ok := v.(pdfRef)
	if !ok {
		return nil, nil
	}
	p, ok := d.at[int(r)]
	if !ok {
		return nil, nil
	}
	return d.stream(p)
}

func (d *pdfDoc) stream(p int) (pdfDict, []byte) {
	l := &pdfLex{b: d.data, i: p}
	dict, ok := l.next(0).(pdfDict)
	if !ok {
		return nil, nil
	}
	l.space()
	if !bytes.HasPrefix(l.b[l.i:], []byte("stream")) {
		return dict, nil
	}
	i := l.i + len("stream")
	if i < len(l.b) && l.b[i] == '\r' {
		i++
	}
	if i < len(l.b) && l.b[i] == '\n' {
		i++
	}
	end := i + toInt(d.get(dict["Length"]))
	// 長度常常寫錯，後面不是 endstream 就自己找。
	if end <= i || end > len(l.b) || !bytes.HasPrefix(bytes.TrimLeft(l.b[end:min(end+16, len(l.b))], "\r\n \t"), []byte("endstream")) {
		k := bytes.Index(l.b[i:], []byte("endstream"))
		if k < 0 {
			return dict, nil
		}
		end = i + k
	}
	raw := l.b[i:end]
	f := d.get(dict["Filter"])
	if a, ok := f.([]any); ok {
		if len(a) > 1 {
			return dict, nil
		}
		f = nil
		if len(a) == 1 {
			f = d.get(a[0])
		}
	}
	switch f {
	case nil:
		return dict, raw[:min(len(raw), maxStream)]
	case pdfName("FlateDecode"), pdfName("Fl"):
		if d.left <= 0 || d.ctx.Err() != nil {
			return dict, nil
		}
		z, err := zlib.NewReader(bytes.NewReader(raw))
		if err != nil {
			return dict, nil
		}
		out, _ := io.ReadAll(io.LimitReader(z, int64(min(maxStream, d.left)))) // 後段壞掉也留著前段
		d.left -= len(out)
		return dict, out
	}
	return dict, nil
}

func (d *pdfDoc) pages(v any, res pdfDict, seen map[int]bool, n *int, w *pdfWriter) {
	if r, ok := v.(pdfRef); ok {
		if seen[int(r)] {
			return
		}
		seen[int(r)] = true
	}
	node := d.dict(v)
	if node == nil || *n >= maxPages || len(seen) > 1000 || w.full() {
		return
	}
	if r := d.dict(node["Resources"]); r != nil {
		res = r // 沒寫的話沿用上一層的
	}
	if kids, ok := d.get(node["Kids"]).([]any); ok {
		for _, k := range kids {
			d.pages(k, res, seen, n, w)
		}
		return
	}
	*n++
	list, ok := d.get(node["Contents"]).([]any)
	if !ok {
		list = []any{node["Contents"]}
	}
	var body []byte
	for _, c := range list {
		_, b := d.load(c)
		body = append(append(body, b...), '\n')
		if len(body) > maxStream {
			break
		}
	}
	w.run(body, res, 0)
	w.b.WriteByte('\n')
}

// pdfWriter 照著頁面的指令收集文字。
type pdfWriter struct {
	doc       *pdfDoc
	b         strings.Builder
	n, bad    int // 收到幾個字、其中幾個看不懂
	y         float64
	fonts     map[pdfRef]*pdfFont
	runBudget int
}

func (w *pdfWriter) full() bool    { return w.n > maxRunes*2 }
func (w *pdfWriter) legible() bool { return w.n > 0 && w.bad*4 < w.n }

func (w *pdfWriter) run(body []byte, res pdfDict, depth int) {
	fonts, forms := w.doc.dict(res["Font"]), w.doc.dict(res["XObject"])
	var font *pdfFont
	var st []any
	num := func(i int) float64 {
		if i = len(st) - i; i >= 0 {
			f, _ := st[i].(float64)
			return f
		}
		return 0
	}
	l := &pdfLex{b: body}
	for i := 0; !w.full(); i++ {
		if i%1000 == 0 && w.doc.ctx.Err() != nil {
			return
		}
		v := l.next(0)
		if v == nil && l.i >= len(l.b) {
			return
		}
		op, ok := v.(pdfOp)
		if !ok {
			if len(st) < 64 {
				st = append(st, v)
			}
			continue
		}
		switch op {
		case "Tf":
			if len(st) >= 2 {
				n, _ := st[len(st)-2].(pdfName)
				font = w.font(fonts[string(n)])
			}
		case "Td", "TD":
			w.move(num(1) != 0)
		case "T*":
			w.move(true)
		case "Tm":
			y := num(1)
			w.move(y != w.y)
			w.y = y
		case "Tj", "'", "\"":
			if op != "Tj" {
				w.move(true)
			}
			if len(st) > 0 {
				w.show(font, st[len(st)-1])
			}
		case "TJ":
			if len(st) > 0 {
				a, _ := st[len(st)-1].([]any)
				for _, x := range a {
					if k, ok := x.(float64); ok && k < -200 {
						w.b.WriteByte(' ') // 用位移代替空白
					}
					w.show(font, x)
				}
			}
		case "ET":
			w.b.WriteByte(' ')
		case "ID": // 頁面裡直接夾帶的圖，跳到結尾
			k := bytes.Index(l.b[l.i:], []byte("EI"))
			if k < 0 {
				return
			}
			l.i += k + 2
		case "Do":
			if len(st) > 0 && depth < 3 && w.runBudget < 50 {
				n, _ := st[len(st)-1].(pdfName)
				if x := w.doc.dict(forms[string(n)]); x != nil && x["Subtype"] == pdfName("Form") {
					w.runBudget++
					_, b := w.doc.load(forms[string(n)])
					r := w.doc.dict(x["Resources"])
					if r == nil {
						r = res
					}
					w.run(b, r, depth+1)
				}
			}
		}
		st = st[:0]
	}
}

func (w *pdfWriter) move(line bool) {
	if line {
		w.b.WriteByte('\n')
	} else {
		w.b.WriteByte(' ')
	}
}

func (w *pdfWriter) show(f *pdfFont, v any) {
	s, ok := v.(pdfStr)
	if !ok || f == nil {
		return
	}
	for _, r := range f.decode(s) {
		w.n++
		if r == unicode.ReplacementChar || unicode.Is(unicode.Co, r) || (unicode.IsControl(r) && !unicode.IsSpace(r)) {
			w.bad++
			continue
		}
		w.b.WriteRune(r)
	}
}

// pdfFont 把字碼換成文字。
type pdfFont struct {
	wide  int // 一個字碼幾個位元組
	codes map[uint32]string
	whole func([]byte) ([]byte, error) // 整段一起轉的編碼
}

func (w *pdfWriter) font(v any) *pdfFont {
	r, isRef := v.(pdfRef)
	if f, ok := w.fonts[r]; ok && isRef {
		return f
	}
	f := w.doc.font(w.doc.dict(v))
	if isRef && len(w.fonts) < 200 {
		if w.fonts == nil {
			w.fonts = map[pdfRef]*pdfFont{}
		}
		w.fonts[r] = f
	}
	return f
}

func (d *pdfDoc) font(m pdfDict) *pdfFont {
	if m == nil {
		return nil
	}
	f := &pdfFont{wide: 1}
	if m["Subtype"] == pdfName("Type0") {
		f.wide = 2
	}
	if _, b := d.load(m["ToUnicode"]); len(b) > 0 {
		f.codes = map[uint32]string{}
		f.cmap(b)
		if len(f.codes) > 0 {
			return f
		}
	}
	enc := d.get(m["Encoding"])
	if f.wide == 2 {
		n, _ := enc.(pdfName)
		switch s := string(n); {
		case strings.Contains(s, "UCS2"), strings.Contains(s, "UTF16"):
			f.whole = func(b []byte) ([]byte, error) { return []byte(utf16BE(b)), nil }
		case strings.Contains(s, "B5"):
			f.whole = traditionalchinese.Big5.NewDecoder().Bytes
		case strings.HasPrefix(s, "GB"):
			f.whole = simplifiedchinese.GBK.NewDecoder().Bytes
		default:
			return nil // 只有字型自己知道對應，讀不出來
		}
		return f
	}
	f.codes = map[uint32]string{}
	for i := 32; i < 256; i++ {
		f.codes[uint32(i)] = string(charmap.Windows1252.DecodeByte(byte(i)))
	}
	if e, ok := enc.(pdfDict); ok {
		diff, _ := d.get(e["Differences"]).([]any)
		at := uint32(0)
		for _, x := range diff {
			switch x := x.(type) {
			case float64:
				at = uint32(max(x, 0))
			case pdfName:
				if at < 256 {
					f.codes[at] = glyph(string(x))
				}
				at++
			}
		}
	}
	return f
}

var glyphs = map[string]string{"space": " ", "period": ".", "comma": ",", "hyphen": "-", "colon": ":", "semicolon": ";", "slash": "/", "parenleft": "(", "parenright": ")", "at": "@", "percent": "%", "dollar": "$", "zero": "0", "one": "1", "two": "2", "three": "3", "four": "4", "five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9", "fi": "fi", "fl": "fl", "ff": "ff", "ffi": "ffi", "quoteright": "'", "endash": "-", "emdash": "-", "bullet": "•"}

func glyph(n string) string {
	if len(n) == 1 {
		return n
	}
	if s, ok := glyphs[n]; ok {
		return s
	}
	if h, ok := strings.CutPrefix(n, "uni"); ok && len(h) == 4 {
		if b, err := hex.DecodeString(h); err == nil {
			return utf16BE(b)
		}
	}
	return ""
}

func (f *pdfFont) decode(b []byte) string {
	if f.whole != nil {
		s, err := f.whole(b)
		if err != nil {
			return ""
		}
		return string(s)
	}
	var out strings.Builder
	for i := 0; i+f.wide <= len(b); i += f.wide {
		c := code(b[i : i+f.wide])
		if s, ok := f.codes[c]; ok {
			out.WriteString(s)
		} else {
			out.WriteRune(unicode.ReplacementChar)
		}
	}
	return out.String()
}

// cmap 讀字碼和文字的對照表。
func (f *pdfFont) cmap(b []byte) {
	const most = 70000
	l := &pdfLex{b: b}
	var st []any
	for {
		v := l.next(0)
		if v == nil && l.i >= len(l.b) {
			return
		}
		op, ok := v.(pdfOp)
		if !ok {
			if len(st) < most {
				st = append(st, v)
			}
			continue
		}
		switch op {
		case "endcodespacerange":
			if len(st) > 0 {
				if s, ok := st[0].(pdfStr); ok && (len(s) == 1 || len(s) == 2) {
					f.wide = len(s)
				}
			}
		case "endbfchar":
			for i := 0; i+1 < len(st); i += 2 {
				k, ok1 := st[i].(pdfStr)
				t, ok2 := st[i+1].(pdfStr)
				if ok1 && ok2 && len(f.codes) < most {
					f.codes[code(k)] = utf16BE(t)
				}
			}
		case "endbfrange":
			for i := 0; i+2 < len(st); i += 3 {
				lo, ok1 := st[i].(pdfStr)
				hi, ok2 := st[i+1].(pdfStr)
				if !ok1 || !ok2 {
					continue
				}
				a, z := code(lo), code(hi)
				switch t := st[i+2].(type) {
				case []any:
					for k, x := range t {
						if s, ok := x.(pdfStr); ok && a+uint32(k) <= z && len(f.codes) < most {
							f.codes[a+uint32(k)] = utf16BE(s)
						}
					}
				case pdfStr:
					if len(t) == 0 {
						continue
					}
					for c := a; c <= z && c-a < 65536 && len(f.codes) < most; c++ {
						s := append([]byte{}, t...)
						for k, carry := len(s)-1, c-a; k >= 0 && carry > 0; k-- {
							carry += uint32(s[k])
							s[k] = byte(carry)
							carry >>= 8
						}
						f.codes[c] = utf16BE(s)
					}
				}
			}
		}
		st = st[:0]
	}
}

func code(b []byte) uint32 {
	var c uint32
	for _, x := range b[:min(len(b), 4)] {
		c = c<<8 | uint32(x)
	}
	return c
}

func utf16BE(b []byte) string {
	if len(b) == 1 {
		return string(rune(b[0]))
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return string(utf16.Decode(u))
}

func toInt(v any) int {
	f, ok := v.(float64)
	if !ok || f < 0 || f > 1<<31 {
		return 0
	}
	return int(f)
}

// pdfLex 把位元組切成 PDF 的物件。看不懂的就跳過，一定會往前走。
type pdfLex struct {
	b []byte
	i int
	n int // 這個物件裡已經有幾個值
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0
}
func isDelim(c byte) bool { return strings.IndexByte("()<>[]{}/%", c) >= 0 }

func (l *pdfLex) space() {
	for l.i < len(l.b) {
		if l.b[l.i] == '%' {
			for l.i < len(l.b) && l.b[l.i] != '\n' && l.b[l.i] != '\r' {
				l.i++
			}
		} else if isSpace(l.b[l.i]) {
			l.i++
		} else {
			return
		}
	}
}

func (l *pdfLex) word() string {
	s := l.i
	for l.i < len(l.b) && !isSpace(l.b[l.i]) && !isDelim(l.b[l.i]) {
		l.i++
	}
	return string(l.b[s:l.i])
}

// next 讀下一個物件；讀完了回傳 nil，這時 i 會在結尾。
func (l *pdfLex) next(depth int) any {
	l.space()
	if l.n++; depth == 0 {
		l.n = 0
	}
	if l.i >= len(l.b) || depth > maxDepth || l.n > maxParts {
		l.i = len(l.b)
		return nil
	}
	c := l.b[l.i]
	switch {
	case c == '/':
		l.i++
		return pdfName(unescape(l.word()))
	case c == '(':
		return l.text()
	case c == '<' && l.i+1 < len(l.b) && l.b[l.i+1] == '<':
		l.i += 2
		m := pdfDict{}
		for {
			l.space()
			if l.i >= len(l.b) {
				return m
			}
			if l.b[l.i] == '>' {
				l.i = min(l.i+2, len(l.b))
				return m
			}
			k, ok := l.next(depth + 1).(pdfName)
			if !ok {
				continue
			}
			l.space()
			if l.i < len(l.b) && l.b[l.i] == '>' {
				continue
			}
			m[string(k)] = l.next(depth + 1)
		}
	case c == '<':
		l.i++
		s := l.i
		for l.i < len(l.b) && l.b[l.i] != '>' {
			l.i++
		}
		h := bytes.Map(func(r rune) rune {
			if strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return r
			}
			return -1
		}, l.b[s:l.i])
		l.i = min(l.i+1, len(l.b))
		if len(h)%2 == 1 {
			h = append(h, '0')
		}
		out := make([]byte, len(h)/2)
		_, _ = hex.Decode(out, h)
		return pdfStr(out)
	case c == '[':
		l.i++
		a := []any{}
		for {
			l.space()
			if l.i >= len(l.b) {
				return a
			}
			if l.b[l.i] == ']' {
				l.i++
				return a
			}
			a = append(a, l.next(depth+1))
		}
	case isDelim(c):
		l.i++
		return pdfOp(c)
	}
	w := l.word()
	if f, err := strconv.ParseFloat(w, 64); err == nil && c != 'i' && c != 'I' && c != 'n' && c != 'N' {
		// 「12 0 R」是參照
		if f == float64(int(f)) && f >= 0 {
			back := l.i
			l.space()
			if g := l.word(); g != "" && strings.Trim(g, "0123456789") == "" {
				l.space()
				if l.word() == "R" {
					return pdfRef(int(f))
				}
			}
			l.i = back
		}
		return f
	}
	switch w {
	case "null":
		return false
	case "true":
		return true
	case "false":
		return false
	}
	return pdfOp(w)
}

func unescape(s string) string {
	if !strings.Contains(s, "#") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && i+2 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(n))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func (l *pdfLex) text() pdfStr {
	l.i++
	out := pdfStr{}
	for deep := 1; l.i < len(l.b); l.i++ {
		c := l.b[l.i]
		switch c {
		case '(':
			deep++
		case ')':
			if deep--; deep == 0 {
				l.i++
				return out
			}
		case '\\':
			l.i++
			if l.i >= len(l.b) {
				return out
			}
			switch c = l.b[l.i]; c {
			case 'n':
				c = '\n'
			case 'r':
				c = '\r'
			case 't':
				c = '\t'
			case 'b', 'f':
				c = ' '
			case '\r':
				if l.i+1 < len(l.b) && l.b[l.i+1] == '\n' {
					l.i++
				}
				continue
			case '\n':
				continue
			case '0', '1', '2', '3', '4', '5', '6', '7':
				n := 0
				k := 0
				for ; k < 3 && l.i+k < len(l.b) && l.b[l.i+k] >= '0' && l.b[l.i+k] <= '7'; k++ {
					n = n*8 + int(l.b[l.i+k]-'0')
				}
				l.i += k - 1
				c = byte(n)
			}
		}
		out = append(out, c)
	}
	return out
}
