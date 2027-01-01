package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// compat 接 OpenAI 相容的服務：OpenAI、Gemini 相容端點、DeepSeek、Ollama、LM Studio 等。
type compat struct {
	p      Profile
	client *http.Client
	local  bool
	deep   bool // DeepSeek：只支援 json_object，而且預設會長考
	quick  bool // Ollama：關掉長考，本機模型才不會一個檔案想好幾分鐘
}

// Batch 是一次判斷的檔案數。
func (c *compat) Batch() int {
	if c.local {
		return localChunk
	}
	return Chunk
}

func newCompat(p Profile, name string) *compat {
	p.BaseURL = strings.TrimRight(p.BaseURL, "/")
	return &compat{p: p, local: name == Ollama || name == Custom, deep: name == DeepSeek, quick: name == Ollama, client: &http.Client{
		Timeout: 5 * time.Minute, // 本機模型可能很慢
		// 不跟著轉址走，金鑰只會送到使用者填的那個網址。
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *compat) do(ctx context.Context, method, path string, body any, out any) (int, error) {
	return c.doURL(ctx, method, c.p.BaseURL+path, body, out)
}

func (c *compat) doURL(ctx context.Context, method, url string, body any, out any) (int, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		return 0, errors.New("服務網址的格式不對")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.p.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.p.Key)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, errors.New("連不上 AI 服務，請確認網址和網路")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, statusError(resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return resp.StatusCode, errors.New("AI 服務回覆的格式不對")
	}
	return resp.StatusCode, nil
}

func (c *compat) Complete(ctx context.Context, system, user string, schema map[string]any, images ...Image) (string, Usage, error) {
	if c.p.Model == "" {
		return "", Usage{}, errors.New("還沒有選擇型號")
	}
	hint, err := json.Marshal(schema)
	if err != nil {
		return "", Usage{}, err
	}
	var ask any = user
	if len(images) > 0 {
		parts := []map[string]any{}
		for _, m := range images {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{
				"url": "data:" + m.Mime + ";base64," + base64.StdEncoding.EncodeToString(m.Data)}})
		}
		ask = append(parts, map[string]any{"type": "text", "text": user})
	}
	body := map[string]any{
		"model": c.p.Model,
		"messages": []map[string]any{
			{"role": "system", "content": system + "\n\n只回覆符合這個 JSON Schema 的 JSON，不要加其他文字：\n" + string(hint)},
			{"role": "user", "content": ask},
		},
		"response_format": map[string]any{
			"type":        "json_schema",
			"json_schema": map[string]any{"name": "drawers", "strict": true, "schema": schema},
		},
	}
	if c.deep {
		body["response_format"] = map[string]any{"type": "json_object"}
		body["reasoning_effort"] = "low" // 分類不需要長考
	}
	if c.quick {
		body["reasoning_effort"] = "none"
		body["max_tokens"] = 4000 // 小模型偶爾會停不下來
	}
	var used Usage
	for try := 0; ; try++ {
		text, u, err := c.ask(ctx, body)
		used.In += u.In
		used.Out += u.Out
		// DeepSeek 的 JSON 模式寫壞時會回一串空白，官方建議重試。
		if err == nil && c.deep && strings.TrimSpace(text) == "" && try == 0 {
			continue
		}
		return text, used, err
	}
}

// ask 送出一次要求，取出回覆的文字。
func (c *compat) ask(ctx context.Context, body map[string]any) (string, Usage, error) {
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			In  int64 `json:"prompt_tokens"`
			Out int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	code, err := c.do(ctx, http.MethodPost, "/chat/completions", body, &out)
	if code == http.StatusBadRequest || code == http.StatusUnprocessableEntity {
		// 有些服務不支援 json_schema 或思考設定，改靠提示詞
		delete(body, "response_format")
		if c.quick {
			delete(body, "reasoning_effort")
		}
		_, err = c.do(ctx, http.MethodPost, "/chat/completions", body, &out)
	}
	if err != nil {
		return "", Usage{}, err
	}
	u := Usage{out.Usage.In, out.Usage.Out}
	if len(out.Choices) == 0 {
		return "", u, errors.New("AI 沒有回覆內容")
	}
	switch out.Choices[0].FinishReason {
	case "length":
		return "", u, errors.New("AI 的回覆太長，被截斷了")
	case "content_filter":
		return "", u, errors.New("AI 拒絕判斷這批檔案")
	case "insufficient_system_resource", "aborted":
		return "", u, errors.New("AI 服務太忙，回覆到一半中斷了，請稍後再試")
	}
	return stripThink(out.Choices[0].Message.Content), u, nil
}

// stripThink 去掉部分本機模型會寫在回覆裡的思考過程。
func stripThink(s string) string {
	if i := strings.LastIndex(s, "</think>"); i >= 0 {
		return s[i+len("</think>"):]
	}
	return s
}

func (c *compat) Models(ctx context.Context) ([]string, error) {
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/models", nil, &out); err != nil {
		return nil, err
	}
	var ids []string
	for _, m := range out.Data {
		ids = append(ids, strings.TrimPrefix(m.ID, "models/"))
	}
	sort.Strings(ids)
	return ids, nil
}
