// Package picker 打開系統的「選擇資料夾」視窗。
//
// 視窗開在另一個程式裡，選完就結束：Windows 的檔案總管外掛會跟著視窗載進來，
// 不能讓它們留在背景服務裡占記憶體，它們當掉也不該拖垮服務。
package picker

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

const (
	title = "百子櫃：選擇要看的資料夾"
	okay  = "選這個"
)

// run 執行開視窗的程式，回傳選到的路徑；按了取消就是空字串。ctx 取消時視窗會跟著關掉。
func run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 2 * time.Second
	var out, bad bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &bad
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.Join(err, errors.New(strings.TrimSpace(bad.String())))
	}
	return strings.TrimSuffix(out.String(), "\n"), nil // 只去掉一個換行，資料夾名稱自己可能有空白
}
