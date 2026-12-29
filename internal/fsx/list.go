package fsx

import (
	"io"
	"os"
	"path/filepath"
)

// Entry 是資料夾裡的一個項目。Name 只在回呼期間有效，要留著得先 strings.Clone。
type Entry struct {
	Name string
	Dir  bool // 真的資料夾，不含捷徑
	Stat
}

// List 逐一回報資料夾裡的項目，不含子資料夾的內容。dev 是這個資料夾所在的磁碟，
// enter 說不要就不往下讀；each 說不要就停。
func List(path string, enter func(dev uint64) bool, each func(*Entry) bool) error {
	return list(path, enter, each)
}

const listBatch = 256

// listAny 用標準函式庫讀，任何系統和檔案系統都能用。
func listAny(path string, enter func(dev uint64) bool, each func(*Entry) bool) error {
	f, err := openDir(path)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !enter(Usage(path, fi).Dev) {
		return nil
	}
	return listSlow(f, path, each)
}

// Windows 列資料夾時就附上大小，不必再逐一查。
func listSlow(f *os.File, path string, each func(*Entry) bool) error {
	var e Entry
	for {
		ents, err := f.ReadDir(listBatch)
		for _, d := range ents {
			e = Entry{Name: d.Name(), Dir: d.IsDir()}
			if !e.Dir {
				fi, err := d.Info()
				if err != nil {
					continue
				}
				e.Stat = Usage(filepath.Join(path, e.Name), fi)
			}
			if !each(&e) {
				return nil
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
