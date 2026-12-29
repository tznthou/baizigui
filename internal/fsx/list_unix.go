//go:build unix

package fsx

import (
	"os"
	"syscall"
)

// 不跟著捷徑走：列出來之後被換成捷徑，也不會走到別的地方。
func openDir(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
}
