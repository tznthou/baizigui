#!/bin/bash
# 打包 Windows 版，在任何系統上都能跑。產出 dist/windows/百子櫃.exe 和 dist/baizigui-windows.zip
set -euo pipefail
cd "$(dirname "$0")/.."
VERSION="${VERSION:-$(sed -n 's/^var version = "\([0-9.]*\)".*/\1/p' main.go)}"; test -n "$VERSION"
OUT="dist/windows"
RES="$PWD/rsrc_windows_amd64.syso"
rm -rf "$OUT" dist/baizigui-windows.zip && mkdir -p "$OUT"
trap 'rm -f "$RES"' EXIT
# 圖示、版本資訊和 manifest 要先做成 .syso，go build 會自動連進執行檔。
env -u GOOS -u GOARCH go run github.com/tc-hib/go-winres@v0.3.3 make --in build/winres/winres.json --arch amd64 \
  --file-version "$VERSION" --product-version "$VERSION" --out rsrc
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui -X main.version=$VERSION" -o "$OUT/百子櫃.exe" .
env -u GOOS -u GOARCH go run ./build/licenses "$OUT/LICENSES.txt"
PY=$(command -v python3 || command -v python)
"$PY" -c 'import sys, zipfile
with zipfile.ZipFile(sys.argv[1], "w", zipfile.ZIP_DEFLATED) as z: z.write(sys.argv[2], "百子櫃.exe"); z.write(sys.argv[3], "LICENSES.txt")' dist/baizigui-windows.zip "$OUT/百子櫃.exe" "$OUT/LICENSES.txt"
ls -lh "$OUT" dist/baizigui-windows.zip
sha256sum "$OUT/百子櫃.exe"
