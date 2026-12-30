package ai

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/config"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

type anthropicProvider struct {
	client anthropic.Client
	model  string
}

const anthropicBase = "https://api.anthropic.com"

func newAnthropic(p Profile, extra ...option.RequestOption) *anthropicProvider {
	// SDK 會照這個環境變數換網址，而且不管有沒有加密，換登入憑證時也是。
	// 金鑰只能送到官方網址，要走別的網址就選「自訂服務」。
	_ = os.Unsetenv("ANTHROPIC_BASE_URL")
	// 也不跟著轉址走，檔名和內容才不會被帶到別的網址。
	stay := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	opts := []option.RequestOption{option.WithRequestTimeout(3 * time.Minute), option.WithBaseURL(anthropicBase), option.WithHTTPClient(stay)}
	if p.Key != "" {
		opts = append(opts, option.WithAPIKey(p.Key))
	}
	// 沒填金鑰時由 SDK 自己找環境變數或 ant auth login 的登入。
	return &anthropicProvider{client: anthropic.NewClient(append(opts, extra...)...), model: p.Model}
}

// signedIn 看環境變數或 ant auth login 有沒有留下登入。順序照 SDK 找登入的方式。
// 分不清楚時當作有，讓使用者試了再說，不要把能用的擋掉。
func signedIn() bool {
	for _, k := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_PROFILE", "ANTHROPIC_FEDERATION_RULE_ID"} {
		if os.Getenv(k) != "" {
			return true
		}
	}
	_, err := config.LoadConfig()
	return !errors.Is(err, os.ErrNotExist)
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

func (a *anthropicProvider) Complete(ctx context.Context, system, user string, schema map[string]any, images ...Image) (string, Usage, error) {
	blocks := []anthropic.BetaContentBlockParamUnion{}
	for _, m := range images {
		blocks = append(blocks, anthropic.NewBetaImageBlock(anthropic.BetaBase64ImageSourceParam{
			Data: base64.StdEncoding.EncodeToString(m.Data), MediaType: anthropic.BetaBase64ImageSourceMediaType(m.Mime),
		}))
	}
	blocks = append(blocks, anthropic.NewBetaTextBlock(user))
	params := anthropic.BetaMessageNewParams{
		Model:     a.model,
		MaxTokens: 16000,
		System:    []anthropic.BetaTextBlockParam{{Text: system}},
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(blocks...)},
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
