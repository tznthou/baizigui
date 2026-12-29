//go:build !darwin && !windows

package fsx

func list(path string, enter func(dev uint64) bool, each func(*Entry) bool) error {
	return listAny(path, enter, each)
}
