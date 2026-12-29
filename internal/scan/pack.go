package scan

import (
	"encoding/binary"
	"path/filepath"
	"strings"

	"baizigui/internal/kind"
)

// Pack 是壓成一段連續資料的掃描結果。幾千個資料夾各自當成物件放著，光是零碎的空間就占掉一大半；
// 壓起來只要幾分之一，要看哪一層再解開那一層。
//
// 每個資料夾依序是：旗標、有哪些種類、名稱、檔案數、各種類的大小、內容的長度、內容。
// 內容依序是：沒列出的數量和大小、檔案們、子資料夾們。
type Pack struct{ b []byte }

const (
	isPruned = 1 << iota
	isOpaque
	isDenied
)

// Pack 把整份結果壓起來。
func (d *Dir) Pack() Pack {
	b, _ := d.pack(nil, nil)
	p := make([]byte, len(b)) // 只留剛好的長度
	copy(p, b)
	return Pack{p}
}

// pack 把 d 接在 b 後面。內容的長度要先寫，所以先把內容放在 tmp 的尾端。
func (d *Dir) pack(b, tmp []byte) (out, spare []byte) {
	var flags, has byte
	if d.Pruned {
		flags |= isPruned
	}
	if d.Opaque {
		flags |= isOpaque
	}
	if d.Denied {
		flags |= isDenied
	}
	for i, v := range d.Kinds {
		if v != 0 {
			has |= 1 << i
		}
	}
	b = putString(append(b, flags, has), d.Name)
	b = binary.AppendUvarint(b, uint64(d.Files))
	for _, v := range d.Kinds {
		if v != 0 {
			b = binary.AppendUvarint(b, uint64(v))
		}
	}
	at := len(tmp)
	if len(d.Top)+len(d.Dirs) > 0 {
		tmp = binary.AppendUvarint(tmp, uint64(d.RestN))
		tmp = binary.AppendUvarint(tmp, uint64(d.Rest))
		tmp = binary.AppendUvarint(tmp, uint64(len(d.Top)))
		for _, f := range d.Top {
			tmp = binary.AppendUvarint(putString(append(tmp, byte(f.Kind)), f.Name), uint64(f.Size))
		}
		for _, c := range d.Dirs {
			tmp, b = c.pack(tmp, b) // 兩段輪流當對方的暫存，不必每層都另外要記憶體
		}
	}
	b = binary.AppendUvarint(b, uint64(len(tmp)-at))
	return append(b, tmp[at:]...), tmp[:at]
}

func putString(b []byte, s string) []byte {
	return append(binary.AppendUvarint(b, uint64(len(s))), s...)
}

// Size 是占用的記憶體。
func (p Pack) Size() int64 { return int64(len(p.b)) }

// Find 依相對路徑解開一個資料夾，只解這一層：子資料夾有名稱和大小，沒有內容。
// 回傳 nil 表示沒有這個資料夾，或它的細節已經省略。
func (p Pack) Find(rel string) *Dir {
	r := reader(p.b)
	d, body := r.dir()
	if rel != "." && rel != "" {
		for part := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
			body.top(nil)
			for d = nil; len(body) > 0; {
				if c, in := body.dir(); c.Name == part {
					d, body = c, in
					break
				}
			}
			if d == nil || d.Pruned {
				return nil
			}
		}
	}
	body.top(d)
	for len(body) > 0 {
		c, _ := body.dir()
		d.Dirs = append(d.Dirs, c)
	}
	return d
}

type reader []byte

func (r *reader) num() int64 {
	v, n := binary.Uvarint(*r)
	*r = (*r)[n:]
	return int64(v)
}

func (r *reader) byte() byte {
	v := (*r)[0]
	*r = (*r)[1:]
	return v
}

func (r *reader) bytes() []byte {
	n := r.num()
	v := (*r)[:n]
	*r = (*r)[n:]
	return v
}

// dir 讀出一個資料夾的開頭和它的內容，並跳到下一個。
func (r *reader) dir() (*Dir, reader) {
	flags, has := r.byte(), r.byte()
	d := &Dir{Name: string(r.bytes()), Pruned: flags&isPruned != 0, Opaque: flags&isOpaque != 0, Denied: flags&isDenied != 0}
	d.Files = r.num()
	for i := range d.Kinds {
		if has&(1<<i) != 0 {
			d.Kinds[i] = r.num()
			d.Size += d.Kinds[i]
		}
	}
	return d, reader(r.bytes())
}

// top 讀出直屬的檔案放進 d。d 是 nil 就只跳過。
func (r *reader) top(d *Dir) {
	if len(*r) == 0 {
		return
	}
	restN, rest, n := r.num(), r.num(), r.num()
	if d != nil {
		d.RestN, d.Rest, d.Top = restN, rest, make([]File, 0, n)
	}
	for range n {
		k, name, size := kind.Kind(r.byte()), r.bytes(), r.num()
		if d != nil {
			d.Top = append(d.Top, File{string(name), size, k})
		}
	}
}
