//go:build !windows

package guard

import (
	"slices"
	"strings"
)

var systemRoots = []string{
	"/System", "/Library", "/Applications", "/usr", "/bin", "/sbin", "/etc", "/dev", "/proc", "/sys",
	"/private", "/var", "/opt", "/cores", "/boot", "/lib", "/lib64", "/Network",
}

var exactRoots = []string{"/", "/Users", "/home", "/Volumes"}

var appData = []string{"Library", "Applications"}

func isRoot(path string) bool {
	return slices.ContainsFunc(exactRoots, func(r string) bool { return strings.EqualFold(path, r) })
}

func isSystem(path string) bool {
	return slices.ContainsFunc(systemRoots, func(r string) bool { return under(path, r) })
}

// IsProgram 只在 Windows 有意義：Mac 的 App 是套件，已經另外擋下。
func IsProgram(string) bool { return false }
