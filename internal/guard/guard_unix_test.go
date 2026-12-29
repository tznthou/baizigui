//go:build !windows

package guard

import "testing"

func TestReason(t *testing.T) {
	home := "/Users/me"
	for _, p := range []string{"/", "/Users", "/System", "/system/Library", "/Library/Fonts", "/Applications", "/usr/local", "/private/etc", "/Volumes",
		home + "/Library", home + "/Library/Mail", home + "/Applications", home + "/.ssh", home + "/Documents/.git/x", home + "/X.app/Contents", home + "/P.photoslibrary"} {
		if Reason(p, home) == "" {
			t.Errorf("%s 應該不能整理", p)
		}
	}
	for _, p := range []string{home, home + "/Downloads", home + "/Documents/Library", "/Volumes/USB", "/Users/me2/x", "/Systematic", home + "/v1.2 資料"} {
		if why := Reason(p, home); why != "" {
			t.Errorf("%s 應該可以整理：%s", p, why)
		}
	}
}
