package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

type anthropicProvider struct {
	client anthropic.Client
	model  string
}

func newAnthropic(p Profile, extra ...option.RequestOption) *anthropicProvider {
	opts := []option.RequestOption{option.WithRequestTimeout(3 * time.Minute)}
	if p.Key != "" {
		opts = append(opts, option.WithAPIKey(p.Key))
	}
	// 沒填金鑰時由 SDK 自己找環境變數或 ant auth login 的登入。
	return &anthropicProvider{client: anthropic.NewClient(append(opts, extra...)...), model: p.Model}
}

// 這些型號支援 server-side fallback：安全分類器誤擋時，由 API 改派其他模型回覆。
func hasFallback(model string) bool {
	switch model {
	case "claude-opus-5-6", "claude-opus-5-5", "claude-opus-5", "claude-sonnet-5-6", "claude-sonnet-5-5",
		"claude-fable-5-2", "claude-fable-5-1":
		return true
	}
	return false
}

func (a *anthropicProvider) Complete(ctx context.Context, system, user string, schema map[string]any) (string, Usage, error) {
	params := anthropic.BetaMessageNewParams{
		Model:     a.model,
		MaxTokens: 16000,
		System:    []anthropic.BetaTextBlockParam{{Text: system}},
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(user))},
		OutputConfig: anthropic.BetaOutputConfigParam{
			Format: anthropic.BetaJSONOutputFormatParam{Schema: schema},
		},
	}
	if a.model != "claude-haiku-4-5" {
		params.OutputConfig.Effort = anthropic.BetaOutputConfigEffortLow // 分類不需要長考
	}
	if hasFallback(a.model) {
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}
	var used Usage
	for try := 0; ; try++ {
		resp, err := a.client.Beta.Messages.New(ctx, params)
		if err != nil {
			return "", used, explainAnthropic(ctx, err)
		}
		used.In += resp.Usage.InputTokens
		used.Out += resp.Usage.OutputTokens
		switch resp.StopReason {
		case anthropic.BetaStopReasonSchemaEnforcementFailed:
			if try == 0 {
				continue
			}
			return "", used, errors.New("AI 兩次都沒有照格式回覆")
		case anthropic.BetaStopReasonRefusal:
			return "", used, errors.New("AI 拒絕判斷這批檔案")
		case anthropic.BetaStopReasonMaxTokens:
			return "", used, errors.New("AI 的回覆太長，被截斷了")
		}
		text := ""
		for _, b := range resp.Content {
			if t, ok := b.AsAny().(anthropic.BetaTextBlock); ok && strings.TrimSpace(t.Text) != "" {
				text = t.Text
			}
		}
		return text, used, nil
	}
}

func (a *anthropicProvider) Models(ctx context.Context) ([]string, error) {
	page, err := a.client.Models.List(ctx, anthropic.ModelListParams{})
	if err != nil {
		return nil, explainAnthropic(ctx, err)
	}
	var out []string
	for _, m := range page.Data {
		out = append(out, m.ID)
	}
	return out, nil
}

func explainAnthropic(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var api *anthropic.Error
	if errors.As(err, &api) {
		return statusError(api.StatusCode)
	}
	if strings.Contains(err.Error(), "credential") || strings.Contains(err.Error(), "authentication method") {
		return errors.New("還沒有設定 Anthropic 的登入或 API 金鑰")
	}
	return errors.New("連不上 AI 服務，請檢查網路")
}

func statusError(code int) error {
	switch {
	case code == 401 || code == 403:
		return errors.New("AI 服務不接受這組金鑰")
	case code == 404:
		return errors.New("AI 服務找不到這個型號或網址")
	case code == 402:
		return errors.New("AI 服務的額度用完了")
	case code == 429:
		return errors.New("AI 服務說用量太多，請稍後再試")
	case code >= 500:
		return errors.New("AI 服務暫時出問題，請稍後再試")
	}
	return fmt.Errorf("AI 服務不接受這個要求（代碼 %d），請確認型號是否支援", code)
}
