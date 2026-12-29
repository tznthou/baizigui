# Baizigui 百子櫃

[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8.svg)](https://go.dev/)
[![Vanilla JS](https://img.shields.io/badge/Vanilla-JavaScript-f7df1e.svg)](internal/server/web)
![macOS 13+](https://img.shields.io/badge/macOS-13+-000000.svg)
![Windows 10 | 11](https://img.shields.io/badge/Windows-10%20%7C%2011-0078D4.svg)

[安裝](#安裝) | [接 AI](#接-ai) | [已知限制](#已知限制) | [設計決定](design-system/decisions.md) | [English](README_EN.md)

先看出空間被誰占走，再把散落一地的檔案收進抽屜的 Mac 和 Windows 小工具。

![散落的檔案一個個飛進京都旅行、螢幕截圖、帳務等抽屜，接著列出分類提案](docs/flow.gif)

畫面是範例檔案和模擬的 AI 回覆，流程與實際使用相同。

---

## 核心概念

中藥行的百子櫃一格放一味藥，抓藥的人看名籤就知道該開哪一格。資料夾也可以這樣整理：一格收一類，名字寫清楚，要找的時候不用翻。

百子櫃先提議怎麼分，你點頭了才動手。提案可以拖拉、改名，也可以整格不收。搬完後悔了，整批放回原位。

分類有兩種方式：內建規則完全離線；接上 AI 的話，它會依檔名看懂「這幾張是同一趟旅行」「這幾份是同一門課」。遇到 `IMG_4210` 這種看不出內容的檔名，也可以請它打開來看，順便建議一個好找的名字。

## 功能特色

| 功能 | 說明 |
|------|------|
| **空間圖** | 色塊越大占越多，點資料夾可以往裡面走 |
| **分抽屜** | 替資料夾最外層的散檔提議子資料夾，按下按鈕才會搬 |
| **看內容** | 請 AI 看圖片和文件的內容再分。預設只交給這台電腦上的模型，內容不會傳出去 |
| **建議檔名** | 看過內容後建議更清楚的檔名。你採用了才會改，也可以自己再修 |
| **看得到過程** | AI 判斷、收進抽屜和復原時，檔案會一個個流進或離開抽屜。可以略過，也可以在設定關掉 |
| **騰出空間** | 找出內容完全相同的檔案和放超過 30 天的安裝檔，移到「待清理」 |
| **復原** | 每次搬動和改名都有紀錄，可以整批放回原位、改回原名 |

![空間圖：Downloads 裡最大的是影片，其次是安裝檔和旅行照片](docs/map.png)

![分類提案：左邊是抽屜櫃，右邊是選中抽屜裡的檔案和縮圖](docs/drawers.png)

## 它不會做什麼

- **不取代 Finder 或檔案總管。** 它只負責看空間和收散檔，平常開檔案還是用原本的。
- **不刪除你的檔案。** 重複檔只會移到「待清理」，要不要刪由你決定。
- **不覆蓋同名檔案。** 撞名就自動加編號。
- **不碰會搬壞的地方。** 系統資料夾、App 內部、隱藏資料夾和程式專案只能看。
- **不會自己把檔案內容傳出去。** 平常只送檔名、大小、日期、子資料夾名稱，還有你自己寫的整理偏好。打開「看內容」時，內容只交給這台電腦上的模型；要傳給雲端服務，得由你在設定裡選。完整路徑一律不送。
- **不看密碼和金鑰。** 檔名或內容看起來是密碼、金鑰的檔案，以及 JSON、YAML 這類設定檔，連本機模型也不給看。這是靠規則判斷，不保證全部認得出來。

## 安裝

到[最新版的下載頁](https://github.com/tznthou/baizigui/releases/latest)下載。每一版都在 Mac 和 Windows 上跑完自動測試才會發布。也可以照[開發](#開發)的方式自己打包。

### Mac

需要 macOS 13 以上，Apple 晶片和 Intel 都能用。下載 `baizigui-mac.zip`，解壓縮後把 `百子櫃.app` 拖進「應用程式」。App 沒有 Apple 開發者簽章，第一次打開會被擋，先在終端機執行一次：

```sh
xattr -dr com.apple.quarantine /Applications/百子櫃.app
```

第一次看「下載項目」等資料夾時，macOS 會詢問權限。看整個家目錄時會走進各個 App 的資料，可能連續問好幾次。不允許也沒關係，那些資料夾會標成沒有權限。

### Windows

需要 64 位元的 Windows 10 或 11。下載 `baizigui-windows.zip`，解壓縮後把 `百子櫃.exe` 放在你想放的地方，點兩下就能用，不用安裝。

執行檔沒有程式碼簽章，第一次打開可能出現「Windows 已保護您的電腦」。確認檔案是從這個儲存庫下載的，再按「其他資訊」和「仍要執行」。

- 桌面和文件被 OneDrive 接管時，會自動找到實際位置。只存在雲端的檔案不會被下載。
- 如果開了「受控資料夾存取」，要在 Windows 安全性裡允許百子櫃，才能搬動文件和圖片裡的檔案。
- 有 DLL 或解除安裝程式的資料夾會當成程式，不能整理，找重複檔時也會跳過。
- 正被其他程式開著的檔案不會硬搬，會列出來告訴你。

### 開始用

打開後，畫面會出現在你的預設瀏覽器。

1. 選「下載項目」，看看空間被誰占走。
2. 按「看看怎麼分」，把不對的檔案拖到別的抽屜。
3. 按下方的「收進 N 個抽屜」。不滿意就按「全部復原」。

## 接 AI

在「設定」選服務並填 API 金鑰。不接也能用，只是改成照內建規則分。

| 服務 | 備註 |
|------|------|
| **Anthropic** | 預設型號 `claude-opus-5-6`，可以改成便宜的型號。這個型號要求 API 端保留資料 30 天。安全分類器誤擋時，會由 API 改派其他 Claude 模型回覆 |
| **OpenAI**、**Google Gemini** | 填金鑰後可以列出型號來選 |
| **DeepSeek** | 預設型號 `deepseek-flash`。檔名會送到 DeepSeek，[他們的隱私政策](https://cdn.deepseek.com/policies/en-US/deepseek-privacy-policy.html)說資料存放在中國 |
| **Ollama** | 檔名不會離開這台電腦（選它的雲端型號除外），但模型本身會占不少記憶體 |
| **其他** | 任何 OpenAI 相容服務，自己填網址 |

Anthropic 也可以用登入的方式：

```sh
ant auth login   # or set ANTHROPIC_API_KEY, ant CLI: https://platform.claude.com/docs/en/cli-sdks-libraries/cli/quickstart
```

金鑰沒有加密，存在你自己的帳號底下：

| 系統 | 位置 |
|------|------|
| Mac | `~/Library/Application Support/Baizigui/config.json` |
| Windows | `%LocalAppData%\Baizigui\config.json` |

### 看內容再分

1. 安裝 [Ollama](https://ollama.com)，下載一個看得懂圖片的型號，例如：

   ```sh
   ollama pull qwen3-vl:4b
   ```

2. 在「設定」的「看檔案內容時，給誰看」填型號，按「檢查型號」。
3. 分抽屜前勾選「也看檔案內容，順便建議檔名」。

| 檔案 | 看什麼 |
|------|--------|
| 文字、Word、PowerPoint、Excel、OpenDocument、EPUB、PDF | 開頭約 1,500 個字 |
| JPEG、PNG、GIF | 縮小的圖 |
| Pages、Numbers、Keynote | 存檔時附的預覽圖 |
| HEIC、掃描的 PDF、舊版 Office | 只有 Mac 看得到，借用系統的 Quick Look |
| 影片、音訊、壓縮檔、安裝檔 | 不看，照檔名分 |

- 檔名看不出內容的會先看，一次最多 300 個。等太久可以按「夠了，用看過的來分」。
- 在一台沒有顯示卡的 4 核心 Linux 上，用 2B 的型號看一張圖約 35 秒，看文字約 2 到 5 秒。
- 太小的型號看得懂內容，但不太會分。用十個以內的範例檔案試，2B 有時全放同一格，有時一個檔案一格；4B 用範例摘要試，分得比較合理。
- Ollama 的雲端型號也會用本機的網址，百子櫃認得出來，並且會擋下。

## 為什麼省記憶體

整理 3,000 個散檔時，程式本身用 14 到 18 MB（在 Linux 上量的，不含瀏覽器分頁）。

- 沒有內建瀏覽器，畫面借用你本來就開著的那一個。
- 掃描時只留總數和每層最大的 40 個檔案，不把所有檔名放進記憶體。
- 分頁關掉 90 秒後，程式自己結束，不在背景常駐。
- 看內容時一次只打開一個檔案，看完就放掉。大張照片解碼時會暫時多用一些。本機模型另外占好幾 GB，那是 Ollama 在用。

## 系統架構

```mermaid
flowchart LR
    subgraph Browser["你的瀏覽器"]
        UI["空間圖、抽屜櫃<br/>app.js"]
        Flow["檔案流動的動畫<br/>flow.js"]
    end

    subgraph App["百子櫃（只聽 127.0.0.1）"]
        Server["server<br/>通行碼、進度回報"]
        Scan["scan<br/>算空間"]
        Plan["plan<br/>提議抽屜、找重複檔"]
        Peek["peek<br/>讀出檔案開頭或縮圖"]
        Ask["ai<br/>問 AI、檢查答案"]
        Guard["guard<br/>擋下不能整理的地方"]
        Mover["mover<br/>搬檔、紀錄、復原"]
    end

    AI["AI 服務<br/>（可不接）"]
    Disk[("你的資料夾")]

    UI <--> Server
    Server -- "哪個檔案去了哪一格" --> Flow
    Server --> Scan --> Disk
    Server --> Plan --> Disk
    Server -- "勾選看內容時" --> Peek --> Disk
    Server --> Ask
    Server --> Guard
    Server --> Mover --> Disk
    Ask <-- "檔名、大小、日期" --> AI
    Ask <-- "檔案內容" --> Local["這台電腦上的 Ollama"]
```

## 技術棧

| 技術 | 用途 | 備註 |
|------|------|------|
| Go | 掃描、搬檔、本機伺服器 | 打包成單一執行檔，不用另外裝執行環境 |
| HTML、CSS、JavaScript | 介面 | 不用框架，直接包在執行檔裡 |
| Canvas | 檔案流動的動畫 | 播完就釋放畫布 |
| Anthropic Go SDK | 接 Claude | 其他服務走 OpenAI 相容格式 |

## 驗證狀態

目前是 0.x 版。下面分開列出實際跑過和還沒跑過的。

| 項目 | 狀態 |
|------|------|
| Mac：打包、搬檔、復原、用 Safari 引擎走完整流程 | 在 GitHub 的 macOS 上通過 |
| Windows：打包、搬檔、復原、用 Edge 走完整流程 | 在 GitHub 的 Windows Server 上通過 |
| Intel Mac、一般使用者的 Windows 10 和 11 電腦 | 還沒試過 |
| 真的 OneDrive 雲端檔案、受控資料夾存取、SmartScreen 提示 | 還沒試過 |
| 真的本機模型（Ollama 0.40 和 Qwen3-VL 2B） | 在 Linux 上跑完整個流程：看圖片、看文字、建議檔名、分抽屜。內容看得準，分抽屜不理想 |
| Qwen3-VL 4B（建議的型號） | 只在 Linux 上用 10 筆範例摘要試過分抽屜；還沒用它看過檔案 |
| 真的雲端 AI 服務 | 還沒試過，目前只用模擬服務測 |
| 看內容：HEIC、掃描的 PDF、Pages 檔，以及各種軟體產生的 PDF | 還沒用真的檔案試過 |

## 已知限制

- 一次最多處理 3,000 個散檔，其中最多看 300 個的內容。
- AI 建議的檔名可能看錯，圖片裡的日期和人名尤其要自己核對。加密的 PDF 不看。
- 介面只有繁體中文。
- 分頁本身的記憶體算在瀏覽器上。
- 用 Finder「複製」產生的檔案在 APFS 上可能共用空間，刪掉後騰出的空間會比顯示的少。
- Windows 上只有 JPEG、PNG、GIF 有縮圖。硬連結會重複計算，所以 Windows 系統資料夾顯示的大小會偏高。

## 開發

需要 Go 1.27 以上。

```sh
go run . -no-open    # 啟動並印出網址
go test ./...        # 測試
```

啟動成功會印出一次性的網址，貼到瀏覽器打開：

```
http://127.0.0.1:32979/#c=53bead77…
```

打包和檢查：

```sh
build/package.sh           # 在 Mac 上打包到 dist/
build/package-windows.sh   # 打包 Windows 版，任何系統都能跑
build/smoke.sh             # 對打包好的 Mac App 做一輪操作
python build/smoke-windows.py dist/windows/百子櫃.exe   # 同上，在 Windows 上跑
```

發布新版：改 `main.go` 的版號，合併進 `main`。GitHub Actions 會在 Mac 和 Windows 上測試、打包，全部通過才打 tag 並放到發布頁。

`BAIZIGUI_DATA` 可以改設定和紀錄的存放位置。

## 專案結構

```
baizigui/
├── main.go               # 啟動、單一執行個體、閒置自動結束
├── internal/
│   ├── scan/             # 走訪資料夾、算空間
│   ├── plan/             # 內建分類規則、找重複檔
│   ├── peek/             # 讀出檔案內容的一小部分
│   ├── ai/               # 各家 AI 服務
│   ├── guard/            # 哪些地方只能看
│   ├── mover/            # 搬檔、紀錄、復原
│   ├── fsx/              # Mac 和 Windows 的檔案差異
│   ├── kind/             # 檔案種類
│   └── server/           # 本機伺服器，web/ 裡是介面
├── build/                # 打包、打包後檢查、瀏覽器測試
├── design-system/        # 設計決定
├── docs/                 # README 用的圖
├── README.md             # 中文
└── README_EN.md          # 英文
```

## 隨想：幾個設計抉擇

**借用瀏覽器，不自己帶一個。** 常見做法是把整個瀏覽器引擎包進 App。但一個整理檔案的工具，不該比它整理的東西還占空間。代價是畫面會混在你的分頁裡，少了一點「這是一個 App」的感覺。

**AI 只能提議，不能動手。** AI 回傳的只是「哪個檔案放哪一格」，搬檔的程式會重新檢查每一筆。它就算亂講，最糟也只是提案難看，搬之前你還會看到。

**內容預設不出門。** 看內容比看檔名準得多，但檔案裡什麼都可能有。所以預設只給本機模型看，而且看過內容後的摘要也不會再交給雲端，分抽屜這一步同樣留在本機。代價是慢，也要多裝一套 Ollama。

**動畫只播真的發生過的事。** 假的進度條很好做，但看久了就沒有人信。所以伺服器回報一個檔案，畫面才飛一片。AI 還在想的時候，檔案堆就只是輕輕起伏。

**寧可留在原地，也不要分錯。** 檔案在提案後被改過、在 Windows 上正被別的程式開著，或看不出屬於哪裡，都不搬。少收一個檔案，比之後找不到它好。

## 授權

尚未指定授權。儲存庫目前是私人的，公開前會補上。

## 作者

子超 - [@tznthou](https://github.com/tznthou)
