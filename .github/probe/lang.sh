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
E=A=1
try base "$U$SHOW"
try mixed "$F const i=\$.NSBundle.mainBundle.infoDictionary;i.setObjectForKey(true,'CFBundleAllowMixedLocalizations');$U$SHOW"
try locs "$F const i=\$.NSBundle.mainBundle.infoDictionary;i.setObjectForKey(\$(['zh-Hant','zh_TW','en']),'CFBundleLocalizations');i.setObjectForKey(\$('zh_TW'),'CFBundleDevelopmentRegion');$U$SHOW"
E=CFProcessPath=/tmp/T.app/Contents/MacOS/t
try procpath "$U$SHOW"
