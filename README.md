# 百子櫃

Mac 和 Windows 的資料夾整理工具。先讓你看到空間被誰占走，再幫散落的檔案分抽屜。可以接 AI 判斷，也可以完全離線。

![空間圖](docs/map.png)

![分抽屜](docs/drawers.png)

## 它會做什麼

- **空間圖**：色塊越大占越多，點資料夾可以往裡面走。
- **分抽屜**：替資料夾最外層的散檔提議子資料夾。你可以拖拉、改名、不收，按下按鈕才會搬。
- **看得到過程**：AI 判斷、收進抽屜和復原時，會看到檔案一個個流進（或離開）抽屜。可以略過，也可以在設定關掉。
- **騰出空間**：找出內容完全相同的檔案和放超過 30 天的安裝檔，移到「待清理」。
- **復原**：每次搬動都有紀錄，可以整批放回原位。

## 它不會做什麼

- 不刪除你的檔案。「待清理」要由你自己在 Finder 或檔案總管刪。
- 不覆蓋同名檔案，會自動加編號。
- 不整理系統資料夾、App 內部、隱藏資料夾和程式專案。這些地方只能看。
- 不把檔案內容或完整路徑交給 AI。只送檔名、大小、日期和子資料夾名稱。

## 安裝

### Mac

需要 macOS 13 以上。App 沒有 Apple 開發者簽章，第一次打開會被擋。把 `百子櫃.app` 拖進「應用程式」後，在終端機執行一次：

```sh
xattr -dr com.apple.quarantine /Applications/百子櫃.app
```

打開 App 後，畫面會出現在你的預設瀏覽器。第一次看「下載項目」等資料夾時，macOS 會詢問權限。看整個家目錄時會走進各個 App 的資料，可能連續問好幾次，不允許也沒關係，那些資料夾會標成沒有權限。

### Windows

需要 64 位元的 Windows 10 或 11。解壓縮 `baizigui-windows`，把 `百子櫃.exe` 放在你想放的地方，點兩下就能用，不用安裝。

執行檔沒有程式碼簽章，第一次打開可能出現「Windows 已保護您的電腦」。確認檔案是從這個儲存庫下載的，再按「其他資訊」和「仍要執行」。

- 桌面和文件被 OneDrive 接管時，會自動找到實際位置。只存在雲端的檔案不會被下載。
- 如果開了「受控資料夾存取」，要在 Windows 安全性裡允許百子櫃，才能搬動文件和圖片裡的檔案。
- 有 DLL 或解除安裝程式的資料夾會當成程式，不能整理，找重複檔時也會跳過。
- 正被其他程式開著的檔案不會硬搬，會列出來告訴你。

## 接 AI

在「設定」選服務並填 API 金鑰。支援 Anthropic、OpenAI、Google Gemini、DeepSeek、Ollama，以及其他 OpenAI 相容服務。用 Ollama 的話，檔名也不會離開這台電腦，但模型本身會占不少記憶體。

Anthropic 的登入方式：

```sh
ant auth login   # or set ANTHROPIC_API_KEY, ant CLI: https://platform.claude.com/docs/en/cli-sdks-libraries/cli/quickstart
```

預設型號是 `claude-opus-5-6`，可以在設定改成便宜的型號。這個型號要求 API 端保留資料 30 天。安全分類器誤擋時，會由 API 改派其他 Claude 模型回覆。

DeepSeek 的預設型號是 `deepseek-flash`。檔名會送到 DeepSeek，[他們的隱私政策](https://cdn.deepseek.com/policies/en-US/deepseek-privacy-policy.html)說資料存放在中國。

金鑰存在 `~/Library/Application Support/Baizigui/config.json`，只有你的帳號能讀，但沒有加密。Windows 存在 `%LocalAppData%\Baizigui\config.json`，也沒有加密。

## 為什麼省記憶體

- 沒有內建瀏覽器，畫面借用你本來就開著的那一個。
- 掃描時只留總數和每層最大的 40 個檔案，不把所有檔名放進記憶體。
- 分頁關掉 90 秒後，程式自己結束，不留背景常駐。

## 已知限制

- 用 Finder「複製」產生的檔案在 APFS 上可能共用空間，刪掉後騰出的空間會比顯示的少。
- Windows 上只有 JPEG、PNG、GIF 有縮圖。硬連結會重複計算，所以 Windows 系統資料夾顯示的大小會偏高。
- 一次最多處理 3,000 個散檔。
- 分頁本身的記憶體算在瀏覽器上。

## 開發

```sh
go test ./...        # 測試
go run . -no-open    # 啟動並印出網址
build/package.sh     # 在 Mac 上打包到 dist/
build/package-windows.sh   # 打包 Windows 版，任何系統都能跑
build/smoke.sh       # 對打包好的 App 做一輪操作
python build/smoke-windows.py dist/windows/百子櫃.exe   # 同上，在 Windows 上跑
```

`BAIZIGUI_DATA` 可以改設定和紀錄的存放位置。
