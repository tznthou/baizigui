//go:build !darwin && !windows

package picker

import (
	"context"
	"errors"
)

// Pick 只支援 Mac 和 Windows。
func Pick(context.Context, string) (string, error) { return "", errors.ErrUnsupported }

// Show 只有 Windows 用得到。
func Show(string) (string, error) { return "", errors.ErrUnsupported }
