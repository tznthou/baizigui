---
name: verify
description: 啟動百子櫃，用假資料夾實測。要確認改動在真的畫面和檔案上沒壞時用。
---
在儲存庫根目錄整段執行，約 1 分半。要先有 Go、Python 3、Node 和 Playwright。Windows 的寫法見 `.github/workflows/ci.yml`。
```sh
T=$(mktemp -d ~/bz.XXXXXX); mkdir $T/shots; python3 build/e2e/fakeai.py & AI=$!
run() { python3 build/e2e/seed.py $T/$1; URL=$(HOME=$T/$1 BAIZIGUI_DATA=$T/$1/data $T/bz -no-open -idle 1m)
  node build/e2e/$1.cjs "$URL" $T/$1 chromium $T/shots >$T/$1.log 2>&1; echo "$1 結束碼 $?"; }
go build -o $T/bz . && { ( run e2e & run habits & run gather & run newbie & run easy & run find & wait ); grep -h FAIL $T/*.log; }; kill $AI
python3 build/e2e/seed.py $T/my; echo "親手試：HOME=$T/my BAIZIGUI_DATA=$T/my/data $T/bz -no-open"
```
六個結束碼都是 0 才算過。再看 `$T/shots` 的截圖，並執行最後印出的「親手試」指令，用 Playwright 打開網址操作這次的改動。網址只能用一次，再執行一次就有新的。做完刪掉 `$T`。
- 假家目錄要放在 `~` 底下：Mac 的暫存資料夾算系統資料夾，會被擋。畫面包在執行檔裡，改完要重新 build；同一個 `BAIZIGUI_DATA` 還有舊服務在跑時，打開的仍是舊版。
- 真的選擇資料夾視窗只有 Mac、Windows 有，這裡用的是假回覆。真的視窗用 `build/pick-mac.py`、`build/pick-windows.py` 測。Mac 從下載檔安裝到打開，由 GitHub 的測試機跑 `build/install-mac.sh`，不要在自己的電腦上跑。

最容易壞的地方：
- **搬檔和復原**：提案後檔案被改過、同名、抽屜名只差大小寫；復原後要和原本完全一樣。連子資料夾一起彙整時，沒勾的資料夾不能動到。
- **掃描**：硬連結讓大小每次不同；背景更新蓋掉正在做的事；連點幾個資料夾時開錯。
- **畫面**：欄位已有值、清單很長、改到一半離開或重新整理、兩個分頁、視窗很小、只用鍵盤、注音輸入。AI 失敗時不能看起來像 AI 分的。
