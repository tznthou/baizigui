# 試幾種讓系統視窗跟著中文的做法
defaults write -g AppleLanguages -array zh-Hant-TW en-US
mkdir -p /tmp/T.app/Contents/MacOS; cp /bin/ls /tmp/T.app/Contents/MacOS/t
printf '<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>t</string><key>CFBundleIdentifier</key><string>t.t</string><key>CFBundleDevelopmentRegion</key><string>zh_TW</string><key>CFBundlePackageType</key><string>APPL</string></dict></plist>' > /tmp/T.app/Contents/Info.plist
SHOW='const app=$.NSApplication.sharedApplication;app.setActivationPolicy(1);const p=$.NSOpenPanel.openPanel;p.canChooseFiles=false;p.canChooseDirectories=true;p.canCreateDirectories=true;p.level=8;console.log(ObjC.deepUnwrap($.NSBundle.bundleForClass($.NSOpenPanel).preferredLocalizations),ObjC.deepUnwrap($.NSBundle.mainBundle.preferredLocalizations),ObjC.unwrap($.NSBundle.mainBundle.bundlePath));app.activateIgnoringOtherApps(true);p.runModal;'
F="ObjC.import('Foundation');"; U="ObjC.import('AppKit');"
try() { # 名稱 程式 參數…
  n=$1; code=$2; shift 2
  env $E /usr/bin/osascript -l JavaScript -e "$code" "$@" > o 2>&1 & 
  sleep 5; screencapture -x $n.png; pkill -x osascript; sleep 0.5; echo "== $n: $(tr '\n' ' ' < o)"
  sips -Z 900 -s format jpeg -s formatOptions 45 $n.png --out $n.jpg >/dev/null; echo "B64BEGIN $n"; base64 -b 4000 -i $n.jpg; echo B64END
}
shot() { screencapture -x $1.png; sips -Z 900 -s format jpeg -s formatOptions 45 $1.png --out $1.jpg >/dev/null; echo "B64BEGIN $1"; base64 -b 4000 -i $1.jpg; echo B64END; }
E=A=1
ps ax -o pid,lstart,command | grep -i "openAndSave" | grep -v grep
try base "$U$SHOW"
# 對照：系統自己的 App 在同樣環境打開的視窗是什麼語言
open -a TextEdit; sleep 4; osascript -e 'tell application "TextEdit" to activate' -e 'tell application "System Events" to keystroke "o" using command down'; sleep 4; shot textedit; pkill -x TextEdit
ps ax -o pid,lstart,command | grep -i "openAndSave" | grep -v grep
# 重開相關服務，讓它們讀到新的語言
killall cfprefsd; pkill -f openAndSavePanelService; pkill -f ViewBridgeAuxiliary; killall Finder; sleep 3
try fresh "$U$SHOW"
open -a TextEdit; sleep 4; osascript -e 'tell application "TextEdit" to activate' -e 'tell application "System Events" to keystroke "o" using command down'; sleep 4; shot textedit2
true
