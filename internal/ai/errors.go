package ai

import (
	"errors"
	"fmt"
	"net/http"
)

// refused 是服務回覆的錯誤代碼，附上看得懂的說明。
type refused struct {
	code int
	msg  string
}

func (r *refused) Error() string { return r.msg }

func statusError(code int) error {
	msg := fmt.Sprintf("AI 服務不接受這個要求（代碼 %d），請確認型號是否支援", code)
	switch {
	case code == 401 || code == 403:
		msg = "AI 服務不接受這組金鑰"
	case code == 404:
		msg = "AI 服務找不到這個型號或網址"
	case code == 402:
		msg = "AI 服務的額度用完了"
	case code == 429:
		msg = "AI 服務說用量太多，請稍後再試"
	case code >= 500:
		msg = "AI 服務暫時出問題，請稍後再試"
	}
	return &refused{code, msg}
}

// rejected 判斷是不是要求的內容不被接受，例如型號不收圖片；不是金鑰、額度或網路的問題。
func rejected(err error) bool {
	var r *refused
	if !errors.As(err, &r) {
		return false
	}
	switch r.code {
	case http.StatusBadRequest, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return true
	}
	return false
}
