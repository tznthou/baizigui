#!/bin/bash
# 在 Mac 上打包：Apple 晶片與 Intel 通用，臨時簽章。產出 dist/百子櫃.app 和 dist/baizigui-mac.zip
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="${VERSION:-$(sed -n 's/^var version = "\([0-9.]*\)".*/\1/p' main.go)}"; test -n "$VERSION"
APP="dist/百子櫃.app"
rm -rf dist && mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources" dist/tmp/icon.iconset
for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "dist/tmp/$arch" .
done
lipo -create -output "$APP/Contents/MacOS/baizigui" dist/tmp/arm64 dist/tmp/amd64
for s in 16 32 128 256 512; do
  sips -z $s $s build/icon.png --out "dist/tmp/icon.iconset/icon_${s}x${s}.png" >/dev/null
  sips -z $((s * 2)) $((s * 2)) build/icon.png --out "dist/tmp/icon.iconset/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns -o "$APP/Contents/Resources/icon.icns" dist/tmp/icon.iconset
cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>tw.baizigui.app</string>
  <key>CFBundleName</key><string>百子櫃</string>
  <key>CFBundleDisplayName</key><string>百子櫃</string>
  <key>CFBundleExecutable</key><string>baizigui</string>
  <key>CFBundleIconFile</key><string>icon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$VERSION</string>
  <key>CFBundleVersion</key><string>$VERSION</string>
  <key>CFBundleDevelopmentRegion</key><string>zh_TW</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>LSUIElement</key><true/>
  <key>NSDownloadsFolderUsageDescription</key><string>百子櫃要看到「下載項目」裡的檔案，才能顯示空間和幫你分抽屜。</string>
  <key>NSDesktopFolderUsageDescription</key><string>百子櫃要看到桌面的檔案，才能顯示空間和幫你分抽屜。</string>
  <key>NSDocumentsFolderUsageDescription</key><string>百子櫃要看到「文件」裡的檔案，才能顯示空間和幫你分抽屜。</string>
  <key>NSRemovableVolumesUsageDescription</key><string>百子櫃要看到外接磁碟的檔案，才能顯示空間和幫你分抽屜。</string>
</dict></plist>
PLIST
# 要在簽章之前放進去，不然簽章會失效。
go run ./build/licenses "$APP/Contents/Resources/LICENSES.txt"
plutil -lint "$APP/Contents/Info.plist"
codesign --force --sign - --timestamp=none "$APP"
codesign --verify --strict --verbose=1 "$APP"
rm -rf dist/tmp
ditto -c -k --keepParent "$APP" dist/baizigui-mac.zip
ls -lh dist
