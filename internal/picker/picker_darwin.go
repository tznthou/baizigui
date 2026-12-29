package picker

import (
	"context"
	"errors"
)

// 路徑走參數，不拼進程式裡。AppleLanguages 讓系統的按鈕和側邊欄也用中文。
// 視窗層級調高，瀏覽器在前面時才不會被蓋住。
const script = `function run(argv) {
  ObjC.import('AppKit');
  const app = $.NSApplication.sharedApplication;
  app.setActivationPolicy($.NSApplicationActivationPolicyAccessory);
  const p = $.NSOpenPanel.openPanel;
  p.canChooseFiles = false;
  p.canChooseDirectories = true;
  p.allowsMultipleSelection = false;
  p.canCreateDirectories = true;
  p.message = $(argv[1]);
  p.prompt = $(argv[2]);
  p.directoryURL = $.NSURL.fileURLWithPath($(argv[0]));
  p.level = $.NSModalPanelWindowLevel;
  app.activateIgnoringOtherApps(true);
  return p.runModal == 1 ? ObjC.unwrap(p.URL.path) : '';
}`

// Pick 打開視窗，從 start 開始選。
func Pick(ctx context.Context, start string) (string, error) {
	return run(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", script, start, title, okay, "-AppleLanguages", "(zh-Hant-TW, zh-Hant)")
}

// Show 只有 Windows 用得到。
func Show(string) (string, error) { return "", errors.ErrUnsupported }
