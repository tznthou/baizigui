# Baizigui

[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8.svg)](https://go.dev/)
[![Vanilla JS](https://img.shields.io/badge/Vanilla-JavaScript-f7df1e.svg)](internal/server/web)
![macOS 13+](https://img.shields.io/badge/macOS-13+-000000.svg)
![Windows 10 | 11](https://img.shields.io/badge/Windows-10%20%7C%2011-0078D4.svg)

[Install](#install) | [Connect an AI](#connect-an-ai) | [Known limits](#known-limits) | [Design notes (Chinese)](design-system/decisions.md) | [中文](README.md)

See what is eating your disk, then file the loose stuff into drawers. For Mac and Windows.

![Loose files fly one by one into labelled drawers, then the proposed sorting appears](docs/flow.gif)

Recorded with sample files and a simulated AI reply. The steps are the same with your own files.

---

## Core Concept

A *baizigui* (百子櫃, "cabinet of a hundred drawers") is the wall of small labelled drawers in a traditional Chinese pharmacy. One herb per drawer, and the label tells you which one to pull. This app treats a messy Downloads folder the same way.

It suggests, you decide. Drag files between drawers, rename a drawer, or drop one from the plan. Nothing on disk moves until you press the button, and a whole batch can be put back afterwards.

Sorting works offline with built-in rules. Connect an AI and it can also read meaning from file names: these photos are from one trip, those slides belong to one course.

## Features

| Feature | What it does |
|---------|--------------|
| **Space map** | Bigger block, more disk used. Click a folder to go inside |
| **Drawers** | Proposes subfolders for the loose files at the top level of a folder |
| **Watch it happen** | Files fly into their drawers, or back out, as the AI sorts, the app moves or you undo. Skip it, or turn it off in settings |
| **Free up space** | Finds byte-identical duplicates and installers older than 30 days, and moves them to a 待清理 ("to clean up") folder |
| **Undo** | Every move is logged, so any batch can go back where it came from |

![Space map of a Downloads folder: a video is the largest block, then installers and travel photos](docs/map.png)

![A sorting proposal: the drawer cabinet on the left, files with thumbnails on the right](docs/drawers.png)

## What It Won't Do

- **Replace Finder or File Explorer.** It shows space and files loose items. Open your files wherever you do now.
- **Delete anything.** Duplicates only move to the clean-up folder. Emptying it is your call.
- **Overwrite a file.** Name clashes get a number.
- **Touch places that break when moved.** System folders, app internals, hidden folders and code projects are view-only.
- **Send file contents or full paths to an AI.** It sends names, sizes, dates, subfolder names and any sorting preference you type in.

## Install

There is no release page yet. Open [Actions](https://github.com/tznthou/baizigui/actions/workflows/ci.yml), pick the latest successful run that was started by hand (workflow_dispatch), and download from Artifacts at the bottom. GitHub keeps them for 90 days. After that, start a new run or build it yourself as shown under [Development](#development).

### Mac

Needs macOS 13 or later, built for both Apple silicon and Intel. Download `baizigui-mac`, unzip it and drag `百子櫃.app` into Applications. The app has no Apple developer signature, so macOS blocks the first launch. Run this once in Terminal:

```sh
xattr -dr com.apple.quarantine /Applications/百子櫃.app
```

macOS asks for permission the first time you look at folders like Downloads. Viewing your whole home folder reaches into other apps' data and can trigger several prompts in a row. Declining is fine: those folders are just marked as unreadable.

### Windows

Needs 64-bit Windows 10 or 11. Download `baizigui-windows`, unzip it, put `百子櫃.exe` wherever you like and double-click it. There is no installer.

The executable is not code-signed, so you may see "Windows protected your PC". Check that the file came from this repository, then choose "More info" and "Run anyway".

- If OneDrive manages your Desktop or Documents, the app finds the real location. Cloud-only files are not downloaded.
- With Controlled folder access on, allow the app in Windows Security before it can move files in Documents or Pictures.
- Folders with DLLs or an uninstaller count as programs. They can't be sorted, and the duplicate search skips them.
- Files open in another program are left alone and listed for you.

### First run

The app opens in your default browser. The interface is in Traditional Chinese, so here are the buttons to look for.

1. Pick 下載項目 (Downloads) to see what takes up space.
2. Press 看看怎麼分 (suggest a sorting) and drag anything misplaced to another drawer.
3. Press 收進 N 個抽屜 (file into N drawers) at the bottom. Changed your mind? Press 全部復原 (undo all).

## Connect an AI

Choose a service in settings and paste an API key. Without one, the built-in rules do the sorting.

| Service | Notes |
|---------|-------|
| **Anthropic** | Defaults to `claude-opus-5-6`; you can pick a cheaper model. This model requires 30-day data retention on the API side. If a safety classifier declines a request by mistake, the API hands it to another Claude model |
| **OpenAI**, **Google Gemini** | Enter a key, then list the models and choose one |
| **DeepSeek** | Defaults to `deepseek-flash`. File names go to DeepSeek, whose [privacy policy](https://cdn.deepseek.com/policies/en-US/deepseek-privacy-policy.html) says data is stored in China |
| **Ollama** | File names stay on your computer, though the model itself needs plenty of memory |
| **Custom** | Any OpenAI-compatible service, at a URL you provide |

For Anthropic you can sign in instead:

```sh
ant auth login   # or set ANTHROPIC_API_KEY, ant CLI: https://platform.claude.com/docs/en/cli-sdks-libraries/cli/quickstart
```

Keys are stored unencrypted under your own account:

| System | Location |
|--------|----------|
| Mac | `~/Library/Application Support/Baizigui/config.json` |
| Windows | `%LocalAppData%\Baizigui\config.json` |

## Why It Stays Small

Sorting 3,000 loose files, the app itself used 14 to 18 MB (measured on Linux, browser tab not included).

- It has no built-in browser. It borrows the one you already have open.
- A scan keeps totals and the 40 largest files per level, not every file name.
- Close the tab and the program quits 90 seconds later. Nothing lingers in the background.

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
    Server --> Ask
    Server --> Guard
    Server --> Mover --> Disk
    Ask <-- "names, sizes, dates" --> AI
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
| Intel Macs, everyday Windows 10 and 11 PCs | Not tried yet |
| Real OneDrive cloud files, Controlled folder access, the SmartScreen prompt | Not tried yet |
| Real AI services | Not tried yet, only simulated ones |

## Known Limits

- Up to 3,000 loose files at a time.
- The interface is in Traditional Chinese only.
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
python build/smoke-windows.py dist/windows/百子櫃.exe   # the same, on Windows
```

Set `BAIZIGUI_DATA` to keep settings and logs somewhere else.

## Project Structure

```
baizigui/
├── main.go               # startup, single instance, idle exit
├── internal/
│   ├── scan/             # walks folders, measures space
│   ├── plan/             # built-in rules, duplicate search
│   ├── ai/               # AI services
│   ├── guard/            # which places are view-only
│   ├── mover/            # moves, log, undo
│   ├── fsx/              # Mac and Windows file differences
│   ├── kind/             # file types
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

**Animate only what happened.** Fake progress bars are easy, and people learn to ignore them. Here a card flies only after the server reports a real file. While the AI is thinking, the pile just sways.

**When in doubt, leave it.** A file that changed since the proposal, is open in another program on Windows, or doesn't clearly belong anywhere stays put. One untidy file beats one you can't find.

## License

No license has been chosen yet. The repository is private for now, and one will be added before it goes public.

## Author

子超 - [@tznthou](https://github.com/tznthou)
