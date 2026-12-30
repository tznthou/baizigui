#!/bin/bash
# 照使用者的步驟裝新版：從壓縮檔解開、取代「應用程式」裡的舊版、解除隔離，再請 Finder 打開。
# 會動到真的「應用程式」資料夾，只在測試機上跑。用法：install-mac.sh <新版壓縮檔> <新版號> [舊版壓縮檔]
set -euo pipefail
[ "${CI:-}" = true ] || { echo "這個測試會取代「應用程式」裡的百子櫃，只在測試機上跑"; exit 2; }
NEW=$1 WANT=$2 OLD=${3:-}
APP="/Applications/百子櫃.app"
RUN="$HOME/Library/Application Support/Baizigui/run.json"
WORK=$(mktemp -d "$HOME/Downloads/baizigui-install.XXXXXX")
quit() { [ ! -f "$RUN" ] || api POST quit >/dev/null; for _ in $(seq 1 40); do [ -f "$RUN" ] || return 0; sleep 0.25; done; echo "FAIL 沒有結束"; return 1; }
trap 'quit || true; rm -rf "$WORK" "$APP"' EXIT
info() { python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))[sys.argv[2]])' "$RUN" "$1"; }
api() { curl -sSf -X "$1" -H "X-Baizi-Token: $(info token)" -H 'Content-Type: application/json' ${3:+-d "$3"} "http://127.0.0.1:$(info port)/api/$2"; }

install() { # 壓縮檔 名稱
  local d="$WORK/$2"; mkdir "$d"; cp "$1" "$d/baizigui-mac.zip"
  # 瀏覽器下載的檔案都帶著隔離標記，解壓縮後會傳給 App。
  xattr -w com.apple.quarantine "0083;$(printf %x "$(date +%s)");Safari;" "$d/baizigui-mac.zip"
  # 上一次用完要幾秒才會自己關掉，還沒關完就丟新的檔案給它，它會漏接。
  for _ in $(seq 1 120); do pgrep -x "Archive Utility" >/dev/null || break; sleep 0.25; done
  open -a "Archive Utility" "$d/baizigui-mac.zip"
  for _ in $(seq 1 60); do codesign --verify --strict "$d/百子櫃.app" 2>/dev/null && break; sleep 0.5; done
  codesign --verify --strict "$d/百子櫃.app"
  xattr -p com.apple.quarantine "$d/百子櫃.app" >/dev/null || { echo "FAIL 解開的 App 沒有隔離標記，測不到使用者遇到的情況"; exit 1; }
  osascript -e 'on run argv' -e 'tell application "Finder" to duplicate (POSIX file (item 1 of argv) as alias) to (path to applications folder) with replacing' -e 'end run' "$d/百子櫃.app" >/dev/null
  xattr -dr com.apple.quarantine "$APP"
}
launch() { # 應有的版號
  osascript -e 'on run argv' -e 'tell application "Finder" to open (POSIX file (item 1 of argv) as alias)' -e 'end run' "$APP" >/dev/null
  for _ in $(seq 1 120); do [ -f "$RUN" ] && break; sleep 0.5; done
  [ -f "$RUN" ] || { echo "FAIL 從 Finder 打開後沒有跑起來"; exit 1; }
  local got; got=$(api GET state | python3 -c 'import json,sys;print(json.load(sys.stdin)["version"])')
  [ "$got" = "$1" ] || { echo "FAIL 打開的是 ${got}，應該是 $1"; exit 1; }
  echo "ok   從 Finder 打開 ${got}"
}

quit
if [ -n "$OLD" ]; then
  install "$OLD" old; launch "$(plutil -extract CFBundleShortVersionString raw "$APP/Contents/Info.plist")"; quit
  echo "ok   舊版結束"
fi
install "$NEW" new; launch "$WANT"
