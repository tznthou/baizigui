#!/bin/bash
# 對打包好的 App 做一輪真的操作。用假的家目錄，不碰使用者的檔案。
set -euo pipefail
cd "$(dirname "$0")/.."
BIN="$PWD/dist/百子櫃.app/Contents/MacOS/baizigui"
WORK=$(mktemp -d "$HOME/baizigui-smoke.XXXXXX")
export BAIZIGUI_DATA="$WORK/data"
trap '[ -f "$WORK/data/run.json" ] && kill "$(json pid)"; rm -rf "$WORK"' EXIT
json() { python3 -c "import json;print(json.load(open('$WORK/data/run.json'))['$1'])"; }
api() { curl -sS -X "$1" -H "X-Baizi-Token: $(json token)" -H 'Content-Type: application/json' ${3:+-d "$3"} "http://127.0.0.1:$(json port)/api/$2"; }
get() { python3 -c "import json,sys;d=json.load(sys.stdin);print($1)"; }
check() { [ $# = 3 ] || { echo "FAIL 測試寫錯，check 收到 $# 個參數：$*"; exit 1; }; if [ "$1" = "$2" ]; then echo "ok   $3"; else echo "FAIL $3：得到 $1，應該是 $2"; exit 1; fi; }

D="$WORK/Downloads"; mkdir -p "$D/photos"
cp build/icon.png "$D/照片 1.png"; cp build/icon.png "$D/照片 2.png"
printf a > "$D/筆記.txt"; printf b > "$D/Café.txt"; echo '{}' > "$D/x.unknown"
HOME="$WORK" "$BIN" -no-open -idle 20s >/dev/null
check "$(api GET ping | get "d['ok']")" True "服務啟動"
check "$(api POST scan "{\"path\":\"$D\"}" | get "d['loose']")" 5 "掃描"
P=$(api POST plan "{\"path\":\"$D\"}")
ID=$(get "d['plan']['id']" <<<"$P")
IMG=$(get "[i['id'] for i in d['plan']['items'] if i['kind']=='image'][0]" <<<"$P")
curl -sS -o "$WORK/thumb" -w '%{content_type}\n' -H "X-Baizi-Token: $(json token)" "http://127.0.0.1:$(json port)/api/thumb?plan=$ID&id=$IMG" | tee "$WORK/type"
[ "$(uname)" = Darwin ] && check "$(cat "$WORK/type")" image/png "Quick Look 縮圖"
if [ "$(uname)" = Darwin ]; then
  TXT=$(get "[i['id'] for i in d['plan']['items'] if i['name']=='筆記.txt'][0]" <<<"$P")
  check "$(pgrep -x TextEdit || true)" "" "文字編輯原本沒開著"
  # Mac 內建的 bash 3.2 會把 "$(… "{a,b}")" 裡的大括號展開成好幾個字，所以先存成變數
  BODY="{\"plan\":\"$ID\",\"id\":$TXT}"
  check "$(api POST open "$BODY")" '{"ok":true}' "從提案打開檔案"
  for _ in $(seq 1 40); do pgrep -x TextEdit >/dev/null && break; sleep 0.25; done
  check "$(pgrep -x TextEdit >/dev/null && echo 有)" 有 "文字編輯打開了"
  pkill -x TextEdit || true
  for _ in $(seq 1 20); do pgrep -x TextEdit >/dev/null || break; sleep 0.25; done
  # 檔名帶重音：Mac 可能把一個字拆成兩段存，打一般的 é 也要找得到
  F=$(curl -sS -G -H "X-Baizi-Token: $(json token)" --data-urlencode "path=$D" --data-urlencode "q=CAFÉ" "http://127.0.0.1:$(json port)/api/find")
  check "$(get "d['total']" <<<"$F")" 1 "找檔名"
  BODY="{\"find\":\"$(get "d['id']" <<<"$F")\",\"id\":0}"
  check "$(api POST open "$BODY")" '{"ok":true}' "從搜尋結果打開檔案"
  for _ in $(seq 1 40); do pgrep -x TextEdit >/dev/null && break; sleep 0.25; done
  check "$(pgrep -x TextEdit >/dev/null && echo 有)" 有 "文字編輯又打開了"
  pkill -x TextEdit || true
  check "$(api POST reveal "{\"path\":\"$D/x.unknown\"}")" '{"ok":true}' "在 Finder 顯示"
fi
check "$(api POST update '{"now":true}' | get "d['latest'].count('.')")" 2 "真的問得到最新版"
MOVES=$(get "json.dumps([{'id':i['id'],'drawer':'PHOTOS' if i['kind']=='image' else i['drawer']} for i in d['plan']['items'] if i['drawer']])" <<<"$P")
R=$(api POST apply "{\"plan\":\"$ID\",\"moves\":$MOVES}")
check "$(get "d['moved']" <<<"$R")" 4 "搬進抽屜"
check "$(ls "$D/文件" | wc -l | tr -d ' ')" 2 "文件抽屜有 2 個"
[ "$(uname)" = Darwin ] && check "$(ls "$D" | grep -ic photos)" 1 "大小寫不同的抽屜名沿用既有資料夾"
check "$(api POST clean "{\"path\":\"$D\"}" | get "len(d['plan']['items'])")" 1 "找到重複檔"
check "$(api POST undo "{\"batch\":\"$(get "d['batch']" <<<"$R")\"}" | get "d['moved']")" 4 "復原"
check "$(ls "$D" | wc -l | tr -d ' ')" 6 "復原後和原本一樣"
[ "$(uname)" = Darwin ] && ps -o rss= -p "$(json pid)" | awk '{printf "記憶體 %.0f MB\n", $1/1024}'
PID=$(json pid); api POST quit '{}' >/dev/null; 
for _ in $(seq 1 20); do
  STATE=$(ps -o stat= -p "$PID" 2>/dev/null || true)
  case "$STATE" in ""|Z*) echo "ok   結束"; exit 0 ;; esac
  sleep 0.25
done
echo "FAIL 沒有結束"; exit 1
