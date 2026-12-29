import base64, glob, os, plistlib, shutil, subprocess, time
def sh(c, t=60):
    try: r = subprocess.run(c, shell=True, capture_output=True, text=True, timeout=t); o = (r.stdout + r.stderr).strip()
    except subprocess.TimeoutExpired: o = "TIMEOUT"
    print("$", c[:200], "\n   ", o[:2500].replace("\n", "\n    "), flush=True); return o
sh("sw_vers; uname -m; spctl --status")
print("== 哪些系統訊息是「找不到檔案」")
def walk(o, p=""):
    if isinstance(o, dict):
        for k, v in o.items(): yield from walk(v, p + "/" + str(k))
    elif isinstance(o, str): yield p, o
seen = 0
for root in ["/System/Library/CoreServices", "/System/Library/Frameworks", "/System/Library/PrivateFrameworks"]:
    for f in subprocess.run(["find", root, "(", "-name", "*.loctable", "-o", "-path", "*zh_TW.lproj*.strings", ")"], capture_output=True, text=True).stdout.split("\n"):
        try: d = plistlib.load(open(f, "rb"))
        except Exception: continue
        zh = d.get("zh_TW", d) if isinstance(d, dict) else {}
        for p, s in walk(zh):
            if s.strip().rstrip("。") == "找不到檔案" and seen < 60:
                seen += 1; en = d.get("en", {}) if "zh_TW" in d else {}
                print("  ", f, p, "|", s, "| en:", en.get(p.strip("/")) if isinstance(en, dict) else "")
APP = "/Applications/百子櫃.app"
RUN = os.path.expanduser("~/Library/Application Support/Baizigui/run.json")
n = 0
def shot(name):
    global n; n += 1
    sh(f"screencapture -x /tmp/s.png && sips -s format jpeg -s formatOptions 45 -Z 1000 /tmp/s.png --out /tmp/{n}.jpg >/dev/null")
    print(f"SHOT {n} {name} " + base64.b64encode(open(f"/tmp/{n}.jpg", "rb").read()).decode(), flush=True)
def wins(): sh("""osascript -l JavaScript -e "ObjC.import('CoreGraphics');JSON.stringify(ObjC.deepUnwrap(ObjC.castRefToObject($.CGWindowListCopyWindowInfo(1,0))).filter(w=>w.kCGWindowBounds.Height>100&&w.kCGWindowLayer>=0).map(w=>[w.kCGWindowOwnerName,w.kCGWindowName||'',w.kCGWindowLayer]))" """)
def finder_open(p):
    """選取檔案，按 Command-下，等於在 Finder 裡點兩下。"""
    sh(f"""osascript -e 'tell application "Finder"' -e 'activate' -e 'reveal (POSIX file "{p}" as alias)' -e 'end tell' -e 'delay 1.5' -e 'tell application "System Events" to key code 125 using command down'""")
    time.sleep(7)
def result(name):
    wins(); print("   run.json:", os.path.exists(RUN)); sh("pgrep -fl MacOS/baizigui"); shot(name)
def reset():
    sh("osascript -e 'tell application \"System Events\" to key code 53'"); sh("pkill -f MacOS/baizigui; pkill -x Safari; pkill CoreServicesUIAgent; sleep 2")
Q = "xattr -w com.apple.quarantine '0083;68000000;Safari;11111111-2222-3333-4444-555555555555'"
for v in ["v0.4.2", "v0.4.3"]:
    d = os.path.expanduser(f"~/Downloads/{v}"); os.makedirs(d)
    sh(f"gh release download {v} -p baizigui-mac.zip -D {d}; cd {d}; {Q} baizigui-mac.zip; open -W -a 'Archive Utility' baizigui-mac.zip & sleep 8; ls -la@ {d}")
    sh(f"codesign -dv --verify --strict '{d}/百子櫃.app' 2>&1; codesign --verify --strict --verbose=2 '{d}/百子櫃.app'; xattr -lr '{d}/百子櫃.app' | head; spctl -a -vv '{d}/百子櫃.app'")
def install(v):
    sh(f"rm -rf '{APP}'; cp -Rp ~/Downloads/{v}/百子櫃.app '{APP}'")
for v in ["v0.4.2", "v0.4.3"]:
    print("== A 沒解除隔離", v); install(v); sh(f"xattr '{APP}'"); finder_open(APP); result("A-" + v); reset()
    print("== B 解除隔離", v); install(v); sh(f"xattr -dr com.apple.quarantine '{APP}'"); finder_open(APP); result("B-" + v); reset()
print("== C 舊版開著時換成新版"); install("v0.4.2"); sh(f"xattr -dr com.apple.quarantine '{APP}'"); finder_open(APP); install("v0.4.3"); sh(f"xattr -dr com.apple.quarantine '{APP}'"); finder_open(APP); result("C"); reset()
print("== D 換版後沒解除隔離"); install("v0.4.2"); sh(f"xattr -dr com.apple.quarantine '{APP}'"); finder_open(APP); reset(); install("v0.4.3"); finder_open(APP); result("D"); reset()
print("== E 替身和 Dock 指向刪掉的 App")
sh(f"""osascript -e 'tell application "Finder" to make alias file to (POSIX file "{APP}" as alias) at desktop'; ls -la ~/Desktop""")
sh(f"rm -rf '{APP}'"); finder_open(os.path.expanduser("~/Desktop/百子櫃.app")); result("E"); reset()
sh("log show --last 8m --style compact --predicate 'eventMessage CONTAINS \"baizigui\" OR eventMessage CONTAINS \"百子櫃\"' | grep -iE 'error|fail|deny|-43|not found|reject' | head -40", 120)
