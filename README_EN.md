# Baizigui

[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8.svg)](https://go.dev/)
[![Vanilla JS](https://img.shields.io/badge/Vanilla-JavaScript-f7df1e.svg)](internal/server/web)
![macOS 13+](https://img.shields.io/badge/macOS-13+-000000.svg)
![Windows 10 | 11](https://img.shields.io/badge/Windows-10%20%7C%2011-0078D4.svg)
[![MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

[Install](#install) | [Connect an AI](#connect-an-ai) | [Known limits](#known-limits) | [Design notes (Chinese)](design-system/decisions.md) | [中文](README.md)

See what is eating your disk, then file the loose stuff into drawers. For Mac and Windows.

![Loose files fly one by one into labelled drawers, then the proposed sorting appears](docs/flow.gif)

Recorded with sample files and a simulated AI reply. The steps are the same with your own files.

---

## Core Concept

A *baizigui* (百子櫃, "cabinet of a hundred drawers") is the wall of small labelled drawers in a traditional Chinese pharmacy. One herb per drawer, and the label tells you which one to pull. This app treats a messy Downloads folder the same way.

It suggests, you decide. Drag files between drawers, rename a drawer, or drop one from the plan. Nothing on disk moves until you press the button, and a whole batch can be put back afterwards.

Sorting works offline with built-in rules. Connect an AI and it can also read meaning from file names: these photos are from one trip, those slides belong to one course. When a name says nothing, like `IMG_4210`, you can let it look inside the file and suggest a better one.

## Features

| Feature | What it does |
|---------|--------------|
| **Space map** | Bigger block, more disk used. Click a folder to go inside |
| **Find by name** | Type a few letters to find files in the open folder and everything under it, then open one or go to where it lives |
| **Drawers** | Proposes subfolders for the loose files at the top level of a folder |
| **Gather across folders** | Tick some subfolders, say what belongs together, and the AI picks the matching files into one drawer |
| **Look inside** | Let the AI read images and documents before sorting. By default only a model on your own computer sees them |
| **Better names** | Suggests a clearer file name after looking inside. Nothing is renamed until you accept, and you can edit the suggestion first |
| **Watch it happen** | Files fly into their drawers, or back out, as the AI sorts, the app moves or you undo. Skip it, or turn it off in settings |
| **Free up space** | Finds byte-identical duplicates and installers older than 30 days, and moves them to a 待清理 ("to clean up") folder |
| **Undo** | Every move and rename is logged, so any batch can go back to its old place and old name |
| **Open to check** | Open a photo, video or document straight from the proposal. Anything else is shown in Finder or File Explorer |
| **Cost before you start** | Shows roughly what a run with your AI will cost, with a link to the official prices |
| **New version notice** | Tells you on the home screen. Skip that version, or turn notices off |

![Space map of a Downloads folder: a video is the largest block, then installers and travel photos](docs/map.png)

![A sorting proposal: the drawer cabinet on the left, files with thumbnails on the right](docs/drawers.png)

## What It Won't Do

- **Replace Finder or File Explorer.** It shows space and files loose items. Open your files wherever you do now.
- **Delete anything.** Duplicates only move to the clean-up folder. One click shows you where it is, and emptying it is your call.
- **Overwrite a file.** Name clashes get a number. When gathering across folders they get the original folder's name instead, so you can still tell them apart.
- **Open subfolders on its own.** It normally sorts only loose files at the top level. Subfolders join in only when you tick them. The rest stay put, and the AI is not told about them.
- **Touch places that break when moved.** System folders, app internals, hidden folders and code projects are view-only, and nothing is moved into them. Projects are recognized by common project files, so an unusual one can be missed.
- **Send file contents out on its own.** Normally an AI gets names, sizes, dates, subfolder names and any sorting preference you type in. Gathering across folders also sends the folder each file sits in, such as `2026/Acme`. If you turn on looking inside, contents go only to a model on your computer. Sending them to a cloud service is a choice you make in settings. Full paths are never sent.
- **Read passwords or keys.** Files named like passwords, text that says "password: …" or contains keys, and config formats such as JSON and YAML are not shown even to a local model. This relies on rules, so it can miss some. A password inside a picture is not caught.
- **Download or update itself.** On opening, it asks GitHub for the latest version number, at most once a day, and sends no file names, settings or identifiers. Turn this off under 版本 (version) in settings, and it only asks when you press 看看有沒有新版 (check for a new version).

## Install

Download from the [latest release](https://github.com/tznthou/baizigui/releases/latest). Every version passes automated tests on Mac and Windows before it is published. You can also build it yourself as shown under [Development](#development).

### Mac

Needs macOS 13 or later, built for both Apple silicon and Intel. Download `baizigui-mac.zip`, unzip it and drag `百子櫃.app` into Applications. The app has no Apple developer signature, so macOS blocks the first launch of every version you download:

1. Open 百子櫃 and dismiss the warning.
2. In System Settings, open Privacy & Security, scroll down to Security, click Open next to 百子櫃, then Open Anyway.
3. Enter your login password. From then on a double-click works.

Open Anyway only appears for about an hour after you try to open the app. If it isn't there, open 百子櫃 again. The steps come from [Apple's guide](https://support.apple.com/zh-tw/guide/mac-help/mh40616/mac) (in Chinese). Only do this for files downloaded from this repository.

To update, press 結束 (quit) at the top right of the old version, drag the new `百子櫃.app` into Applications to replace it, then allow it once more as above. Settings and history are kept.

macOS asks for permission the first time you look at folders like Downloads. Viewing your whole home folder reaches into other apps' data and can trigger several prompts in a row. Declining is fine: those folders are just marked as unreadable.

### Windows

Needs 64-bit Windows 10 or 11. Download `baizigui-windows.zip`, unzip it, put `百子櫃.exe` wherever you like and double-click it. There is no installer.

The executable is not code-signed, so you may see "Windows protected your PC". Check that the file came from this repository, then choose "More info" and "Run anyway".

- If OneDrive manages your Desktop or Documents, the app finds the real location. Cloud-only files are not downloaded.
- With Controlled folder access on, allow the app in Windows Security before it can move files in Documents or Pictures.
- Folders with DLLs or an uninstaller count as programs. They can't be sorted, and the duplicate search skips them.
- Files open in another program are left alone and listed for you.

### First run

The app opens in your default browser. The interface is in Traditional Chinese, so here are the buttons to look for.

1. Click 下載項目 (Downloads) on the left, or press 選擇資料夾 (choose a folder) for any other, to see what takes up space. No typing paths.
2. Press 看看怎麼分 (suggest a sorting) and drag anything misplaced to another drawer. Can't tell what a file is? Press 打開 (open) next to it. You can leave halfway: going back to the map or reloading the page keeps your changes.
3. Press 收進 N 個抽屜 (file into N drawers) at the bottom. Changed your mind? Press 全部復原 (undo all).

## Connect an AI

In settings, press 一步一步設定 (step-by-step setup). It walks you through choosing a service, getting a key and choosing a model, then has the AI sort one made-up file name and saves only if that works. To enter an address or model yourself, open 自己填 AI 的設定.

Without an AI, the built-in rules do the sorting. Each proposal says who sorted it, and if the AI isn't set up or fails partway, the app tells you instead of passing the built-in result off as the AI's.

Cloud services charge you directly. While you choose a model, the app shows the rough price of sorting 100 files, and before each run it estimates again from the number of files. Estimates use each provider's prices as of December 30, 2026 and lean high; your provider's bill is what counts. No figure is shown for a model without a known price, for an address you entered yourself, or once the prices are over six months old. Local Ollama models cost nothing.

| Service | Notes |
|---------|-------|
| **Anthropic** | Defaults to `claude-opus-5-6`; you can pick a cheaper model. This model requires 30-day data retention on the API side. If a safety classifier declines a request by mistake, the API hands it to another Claude model |
| **OpenAI**, **Google Gemini** | Enter a key, then list the models and choose one |
| **DeepSeek** | Defaults to `deepseek-flash`. File names go to DeepSeek, whose [privacy policy](https://cdn.deepseek.com/policies/en-US/deepseek-privacy-policy.html) says data is stored in China |
| **Ollama** | File names stay on your computer unless you pick one of its cloud models, though the model itself needs plenty of memory |
| **Custom** | Any OpenAI-compatible service, at a URL you provide |

For Anthropic you can sign in instead:

```sh
ant auth login   # or set ANTHROPIC_API_KEY, ant CLI: https://platform.claude.com/docs/en/cli-sdks-libraries/cli/quickstart
```

That key only goes to Anthropic's official address, and `ANTHROPIC_BASE_URL` is ignored. To go through another address, choose the custom service instead.

Keys are stored unencrypted under your own account:

| System | Location |
|--------|----------|
| Mac | `~/Library/Application Support/Baizigui/config.json` |
| Windows | `%LocalAppData%\Baizigui\config.json` |

### Gather across folders

1. Open the folder that contains the ones you want to gather from, then choose 連子資料夾一起彙整 (gather subfolders too) on the right.
2. Tick the folders to include. Code projects, apps and unreadable folders can't be ticked.
3. Say what belongs together, such as "all client invoices in one place, quotes in another", and press 看看怎麼彙整 (show me the plan).
4. Review the proposal. Files are listed under their original folder, and you can drop a whole folder at once. Nothing moves until you confirm.

- This needs an AI service. Files you didn't mention, or the AI isn't sure about, stay where they are.
- New drawers go inside the folder you opened.
- Of the picked files, byte-identical ones are kept once and the rest move to the clean-up folder.
- Emptied folders are left in place.

### Look inside before sorting

1. Install [Ollama](https://ollama.com) and open it. Search for `qwen3-vl:4b` where you pick a model, select it and send any message to start the download. This model can see images.
2. In settings, under 看檔案內容時，給誰看 (who may see file contents), enter the model name and press 檢查型號 (check model).
3. Tick 也看檔案內容，順便建議檔名 (also look inside and suggest names) before you sort.

| Files | What the model sees |
|-------|---------------------|
| Text, Word, PowerPoint, Excel, OpenDocument, EPUB, PDF | The first 1,500 characters or so |
| JPEG, PNG, GIF | A reduced image |
| Pages, Numbers, Keynote | The preview saved inside the file |
| HEIC, scanned PDFs, old Office formats | Mac only, through Quick Look |
| Video, audio, archives, installers | Nothing. These are sorted by name |

- Files with meaningless names go first, up to 300 per run. Tired of waiting? Press 夠了，用看過的來分 (enough, sort with what you have).
- On a 4-core Linux machine without a GPU, a 2B model took about 35 seconds per image and 2 to 5 seconds per text file.
- Very small models read well but sort poorly. With up to ten sample files, 2B either used one drawer for everything or one per file. 4B, tried with sample summaries only, grouped them more sensibly.
- Ollama's cloud models also answer on a local address. The app detects them and refuses.

## Why It Stays Small

Sorting 3,000 loose files, the app itself used 14 to 18 MB (measured on Linux, browser tab not included).

- It has no built-in browser. It borrows the one you already have open.
- A scan keeps totals and the 40 largest files per level, not every file name.
- It remembers recently viewed folders, so going back is instant. This stays in memory only, is capped, and is dropped once files move.
- Close the tab and the program quits 90 seconds later. Nothing lingers in the background.
- When looking inside, it opens one file at a time and lets it go. Decoding a large photo briefly takes more. The local model needs several GB of its own, used by Ollama.

## How Fast It Opens a Folder

Measured on GitHub's Mac (5 cores) and Windows (2 cores), alternating between 0.3.2 and 0.4.0:

| Folder | First scan | Going back |
|--------|------------|------------|
| Mac, 100,000 small files | 1.15 s → 0.07 s | 1.2 s → under 0.001 s |
| Mac, Homebrew, 170,000 files | 3.8 s → 0.28 s | 3.4 s → under 0.001 s |
| Windows, 100,000 small files | 1.5 s → 0.08 s | 1.5 s → about 0.001 s |
| Windows, Program Files, 270,000 files | 3.5 s → 1.8 s | 3.4 s → about 0.001 s |

- This is the time the program needs, without the browser's drawing. From click to picture, the 100,000-file folder takes about 0.12 to 0.19 s the first time and 0.03 to 0.04 s when going back. Files the system has not read since startup take longer.
- It reads several folders at once. On both systems it asks for file details in batches.
- Going back shows the last result right away, then rescans in the background and updates if anything changed.
- Remembered results are packed into one small block. After viewing five or six large folders, the app's own memory is about 13 MB on the Mac and 7 MB on Windows, roughly 1 MB more than 0.3.2, which remembered nothing. In 0.4.0 it was 18 MB and 20 MB.
- To measure it yourself: `python build/bench.py <work folder> old=<binary> new=<binary>`.

## Architecture

```mermaid
flowchart LR
    subgraph Browser["Your browser"]
        UI["Space map, drawers<br/>app.js"]
        Flow["File animation<br/>flow.js"]
    end

    subgraph App["Baizigui (127.0.0.1 only)"]
        Server["server<br/>access token, progress"]
        Scan["scan<br/>measures space"]
        Plan["plan<br/>suggests drawers, finds duplicates"]
        Peek["peek<br/>reads a file's opening or thumbnail"]
        Ask["ai<br/>asks the AI, checks answers"]
        Guard["guard<br/>blocks unsafe folders"]
        Mover["mover<br/>moves, logs, undoes"]
    end

    AI["AI service<br/>(optional)"]
    Disk[("Your folders")]

    UI <--> Server
    Server -- "which file went where" --> Flow
    Server --> Scan --> Disk
    Server --> Plan --> Disk
    Server -- "only when you ask" --> Peek --> Disk
    Server --> Ask
    Server --> Guard
    Server --> Mover --> Disk
    Ask <-- "names, sizes, dates" --> AI
    Ask <-- "file contents" --> Local["Ollama on your computer"]
```

## Tech Stack

| Technology | Purpose | Notes |
|------------|---------|-------|
| Go | Scanning, moving, local server | Ships as one executable with no runtime to install |
| HTML, CSS, JavaScript | Interface | No framework, embedded in the executable |
| Canvas | File animation | Released as soon as playback ends |
| Anthropic Go SDK | Talks to Claude | Other services use the OpenAI-compatible format |

## What Has Been Tested

This is a 0.x version. Here is what has actually been run, and what hasn't.

| Item | Status |
|------|--------|
| Mac: packaging, moving, undo, full walkthrough in Safari's engine | Passed on GitHub's macOS machines |
| Windows: packaging, moving, undo, full walkthrough in Edge | Passed on GitHub's Windows Server machines |
| The system window behind 選擇資料夾: opens in front, choose, cancel | Passed with the real window on GitHub's macOS and Windows Server machines |
| Mac: allowing the app from Privacy & Security, without Terminal | Not tried yet; the steps follow Apple's guide |
| Downloading a model from Ollama's own window, without a terminal | Not tried yet |
| An everyday Windows 10 PC | Sorting files ran smoothly on 0.5.0, without AI |
| An everyday Mac | 0.5.0 worked fine; which chip it has was not recorded |
| An everyday Windows 11 PC | Not tried yet |
| Real OneDrive cloud files, Controlled folder access, the SmartScreen prompt | Not tried yet |
| Real local model (Ollama 0.40 with Qwen3-VL 2B) | Full flow ran on Linux: reading images and text, suggesting names, sorting. Reading was accurate, sorting was poor |
| Qwen3-VL 4B (the suggested model) | Only its sorting was tried on Linux, with 10 sample summaries; it has not read any files yet |
| Gathering across folders: how well a real AI picks | Not tried yet, only a simulated one |
| Step-by-step AI setup with a real account and key | Not tried yet; the key page addresses come from each provider's docs |
| How close the cost estimate is to a real bill | Not checked with a real AI yet; it is worked out from list prices and file counts |
| Opening files from a proposal | Really opened with TextEdit on GitHub's Mac and Notepad on its Windows; other formats and apps have not been tried one by one |
| Finding files by name | On GitHub's Windows machine, about 0.06 seconds for 100,000 files and 0.7 seconds for the 270,000 in Program Files; about 0.15 seconds for 100,000 on Linux. Speed on Mac has not been measured yet |
| Checking for a new version | Asked the real GitHub from Linux, Mac and Windows |
| Real AI services | One user has sorted files with one and found it usable, but which service was not recorded. The providers have not been tried one by one; routine tests use simulated ones |
| Looking inside HEIC, scanned PDFs, Pages files, and PDFs made by various apps | Not tried with real files yet |

## Known Limits

- If a file was replaced or re-saved after moving, undo leaves it in the drawer and lists it, because there is no telling whether it is still the original.
- Finding looks at names only, never contents, and only in the folder you opened and below. Hidden files, app internals and other disks are skipped. It lists up to 200 matches.
- An unfinished proposal lives in memory only, and only the latest one is kept. It is gone once the app quits, 90 seconds after you close the tab.
- Up to 3,000 files at a time, 300 of them looked inside.
- Suggested names can be wrong. Check dates and people's names taken from images. Encrypted PDFs are not read.
- The interface is in Traditional Chinese only.
- Installers, programs, web pages, archives and Office files that may carry macros (including the old `.doc`, `.xls` and `.ppt`) can't be opened from a proposal or a search, only located, so you don't launch one by accident.
- The tab's own memory counts towards your browser.
- Files made with Finder's Duplicate can share space on APFS, so deleting them may free less than shown.
- On Windows, only JPEG, PNG and GIF get thumbnails. Hard links are counted more than once, so Windows system folders look larger than they are.

## Development

Needs Go 1.27 or later.

```sh
go run . -no-open    # start and print the address
go test ./...        # run the tests
```

It prints a one-time address to open in your browser:

```
http://127.0.0.1:32979/#c=53bead77…
```

Packaging and checks:

```sh
build/package.sh           # package on a Mac, output in dist/
build/package-windows.sh   # package for Windows, runs on any system
build/smoke.sh             # exercise the packaged Mac app
build/install-mac.sh <new zip> <version> [old zip]   # install as a user would, then open from Finder; test machines only
python build/smoke-windows.py dist/windows/百子櫃.exe   # the same, on Windows
python3 build/pick-mac.py <binary> <screenshot folder>      # opens the real folder window and types into it
python build/pick-windows.py <binary> <screenshot folder>   # the same, on Windows
```

To release, change the version in `main.go` and merge into `main`. GitHub Actions tests and packages on Mac and Windows, then tags and publishes only if everything passes.

Set `BAIZIGUI_DATA` to keep settings and logs somewhere else.

## Project Structure

```
baizigui/
├── main.go               # startup, single instance, idle exit
├── internal/
│   ├── scan/             # walks folders, measures space, finds names
│   ├── plan/             # built-in rules, duplicate search
│   ├── peek/             # Reads a small part of a file
│   ├── ai/               # AI services
│   ├── guard/            # which places are view-only
│   ├── mover/            # moves, log, undo
│   ├── fsx/              # Mac and Windows file differences
│   ├── kind/             # file types
│   ├── picker/           # opens the system folder window
│   └── server/           # local server, interface in web/
├── build/                # packaging, smoke checks, browser tests
├── design-system/        # design notes
├── docs/                 # images for the README
├── README.md             # Chinese
└── README_EN.md          # English
```

## Reflections: A Few Design Choices

**Borrow the browser.** The usual move is to ship a whole browser engine inside the app. A tool for tidying files shouldn't outweigh the mess it tidies. The price is that it lives among your tabs and feels a little less like an app.

**The AI proposes and never moves.** Its answer is only a list of which file goes in which drawer, and the mover checks every entry again before touching the disk. A bad answer gives you an ugly proposal, and you see it before anything moves.

**Contents stay home by default.** Looking inside beats guessing from names, but a file can hold anything. So only a local model sees it, and the summaries it writes never go to a cloud service either: the sorting step stays local too. The price is speed, and one more program to install.

**Animate only what happened.** Fake progress bars are easy, and people learn to ignore them. Here a card flies only after the server reports a real file. While the AI is thinking, the pile just sways.

**When in doubt, leave it.** A file that changed since the proposal, is open in another program on Windows, or doesn't clearly belong anywhere stays put. One untidy file beats one you can't find.

## License

Released under the [MIT](LICENSE) license.

The Go packages it uses carry their own licenses, collected in `LICENSES.txt`: inside the zip on Windows, and under "Show Package Contents" → `Contents/Resources` in the Mac app. 0.4.2 and earlier do not include it in the download; it is [here](docs/LICENSES-0.3.2-0.4.2.txt).

## Author

子超 - [@tznthou](https://github.com/tznthou)
