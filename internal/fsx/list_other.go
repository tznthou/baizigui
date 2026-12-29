//go:build !darwin

package fsx

import "os"

func listDir(f *os.File, path string, each func(*Entry) bool) error { return listSlow(f, path, each) }
