package kind

import "testing"

func TestSuggest(t *testing.T) {
	for in, want := range map[string]string{
		"螢幕截圖 2026-01-01.png": DrawerShot, "Screenshot 2026.PNG": DrawerShot, "Screen Shot.png": DrawerShot,
		"螢幕擷取畫面 2024-06-22 213654.png": DrawerShot, "螢幕擷取畫面 (3).png": DrawerShot, "螢幕擷取畫面_2023-10-15_220002.png": DrawerShot, "擷取.PNG": DrawerShot, "擷取 (2).png": DrawerShot, "擷取2.PNG": DrawerShot,
		"屏幕截图 2024-06-22 213654.png": DrawerShot, "螢幕快照 2018-10-13 下午4.47.13.png": DrawerShot,
		"擷取重點.png": DrawerImage, "會議擷取.png": DrawerImage, "擷取.pdf": DrawerDoc, "螢幕擷取畫面教學.pdf": DrawerDoc,
		"IMG_1.HEIC": DrawerImage, "電費帳單.pdf": DrawerReceipt, "invoice_1.pdf": DrawerReceipt, "Billy 的歌.pdf": DrawerDoc,
		"租屋合約.docx": DrawerContract, "Agenda.pdf": DrawerDoc, "a.tar.gz": DrawerArchive, "x.dmg": DrawerInstaller,
		"發票.zip": DrawerArchive, "沒有副檔名": "", "x.weird": "", "截圖工具.dmg": DrawerInstaller,
	} {
		if got, why := Suggest(in); got != want || why == "" {
			t.Errorf("%s：得到 %q（%s），應該是 %q", in, got, why, want)
		}
	}
}

func TestOf(t *testing.T) {
	for in, want := range map[string]Kind{"a.JPG": Image, "a.mov": Media, "a.pdf": Document, "a.zip": Archive, "a.go": Code, "a": Other, ".zshrc": Other} {
		if got := Of(in); got != want {
			t.Errorf("%s：%v", in, got)
		}
	}
}

func TestIsPackage與Partial(t *testing.T) {
	if !IsPackage("Xcode.APP") || !IsPackage("照片.photoslibrary") || IsPackage("app") || IsPackage("v1.2") {
		t.Error("套件判斷不對")
	}
	if !Partial("x.zip.crdownload") || Partial("x.zip") {
		t.Error("下載中判斷不對")
	}
	if !Installer("a.PKG") || Installer("a.zip") {
		t.Error("安裝檔判斷不對")
	}
}

// 會執行程式、帶巨集或打開後會跑網頁程式的，不能從百子櫃直接打開。
func TestViewable(t *testing.T) {
	for _, n := range []string{"a.PDF", "b.jpeg", "c.docx", "d.mov", "e.f.txt"} {
		if !Viewable(n) {
			t.Error("可以打開", n)
		}
	}
	for _, n := range []string{"a.exe", "a.msi", "a.dmg", "a.pkg", "a.app", "a.command", "a.sh", "a.bat", "a.cmd", "a.ps1", "a.vbs", "a.js", "a.jar", "a.scr", "a.com", "a.hta", "a.lnk", "a.url", "a.webloc",
		"a.html", "a.htm", "a.svg", "a.xlsm", "a.docm", "a.pptm", "a.doc", "a.xls", "a.ppt", "a.iso", "a.zip", "a.workflow", "a.terminal", "a.reg", "a.py", "a.pdf.exe", "a.pdf ", "a.pdf.", "pdf", ".pdf.exe", ""} {
		if Viewable(n) {
			t.Error("不能打開", n)
		}
	}
}
