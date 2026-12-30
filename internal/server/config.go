package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"baizigui/internal/ai"
)

// Config 是使用者的設定。金鑰只存在本機，檔案權限 0600，不會回傳給畫面。
type Config struct {
	UseAI      bool                  `json:"useAI"`
	Still      bool                  `json:"still"` // 不播放檔案流動的動畫
	Provider   string                `json:"provider"`
	Profiles   map[string]ai.Profile `json:"profiles"`
	Preference string                `json:"preference"`
	Want       string                `json:"want,omitempty"`      // 上次跨資料夾彙整時想收的東西
	Peek       bool                  `json:"peek"`                // 上次有沒有請 AI 看內容
	PeekModel  string                `json:"peekModel,omitempty"` // 看內容用的本機型號
	PeekTo     string                `json:"peekTo,omitempty"`    // 使用者同意把內容傳給哪個服務；空字串表示只給本機

	NoNews  bool      `json:"noNews,omitempty"` // 有新版時不要提醒，也不主動去問
	Latest  string    `json:"latest,omitempty"` // 上次問到的最新版號
	AskedAt time.Time `json:"askedAt,omitzero"` // 上次問到的時間
	Skip    string    `json:"skip,omitempty"`   // 這一版不用再提醒
}

func loadConfig(path string) Config {
	c := Config{Provider: ai.Anthropic, Profiles: map[string]ai.Profile{}}
	b, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	if json.Unmarshal(b, &c) != nil {
		// 壞掉的設定留一份備份，不直接蓋掉。
		_ = os.Rename(path, path+".broken")
		return Config{Provider: ai.Anthropic, Profiles: map[string]ai.Profile{}}
	}
	if c.Profiles == nil {
		c.Profiles = map[string]ai.Profile{}
	}
	if c.Provider == "" {
		c.Provider = ai.Anthropic
	}
	return c
}

func saveConfig(path string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, b)
}

// WriteFileAtomic 先寫暫存檔再換名，寫到一半斷電也不會留下壞檔。權限固定 0600。
func WriteFileAtomic(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(b)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := replace(tmp, path); err != nil {
		if rmErr := os.Remove(tmp); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			return errors.Join(err, rmErr)
		}
		return err
	}
	return nil
}
