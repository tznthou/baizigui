import base64, os, subprocess, sys, time
def sh(c, t=40, show=True):
    try: r = subprocess.run(c, shell=True, capture_output=True, text=True, timeout=t); o = (r.stdout + r.stderr).strip()
    except subprocess.TimeoutExpired: o = "TIMEOUT"
    if show: print("$", c[:230].replace("\n", " "), "\n   ", o[:2500].replace("\n", "\n    "), flush=True)
    return o
def osa(*lines): return sh("osascript " + " ".join("-e '" + l + "'" for l in lines))
APP = "/Applications/百子櫃.app"
RUN = os.path.expanduser("~/Library/Application Support/Baizigui/run.json")
Q = "xattr -w com.apple.quarantine '0083;68000000;Safari;11111111-2222-3333-4444-555555555555'"
n = 0
def state(name):
    global n; n += 1
    print("==>", name)
    sh("""osascript -e 'tell application "System Events" to tell process "CoreServicesUIAgent" to get {value of every static text, name of every button} of every window' """)
    print("    run.json:", os.path.exists(RUN), flush=True); sh("pgrep -fl MacOS/baizigui; mount | grep -i transloc")
    sh(f"screencapture -x /tmp/s.png && sips -s format jpeg -s formatOptions 45 -Z 1000 /tmp/s.png --out /tmp/{n}.jpg >/dev/null", show=False)
    print(f"SHOT {n} {name} " + base64.b64encode(open(f"/tmp/{n}.jpg", "rb").read()).decode(), flush=True)
def click(b): osa(f'tell application "System Events" to tell process "CoreServicesUIAgent" to click button "{b}" of window 1'); time.sleep(2)
def reveal(p): osa('tell application "Finder"', "activate", f'reveal (POSIX file "{p}" as alias)', "end tell"); time.sleep(1.5)
def pids(): return sh("pgrep -f MacOS/baizigui", show=False)
def dialogs(): return sh("""osascript -e 'tell application "System Events" to tell process "CoreServicesUIAgent" to get value of every static text of every window'""", show=False).strip(", ")
def settle():
    """等到出現對話框或服務跑起來，最多 40 秒。"""
    a, t = (pids(), dialogs()), time.time()
    while time.time() - t < 40:
        time.sleep(1); b = (pids(), dialogs())
        if b[1] and "error" not in b[1] or b[0] != a[0] and os.path.exists(RUN): break
    print(f"    等了 {time.time() - t:.0f} 秒", flush=True); time.sleep(2)
def go(): osa('tell application "Finder" to activate', 'tell application "System Events" to key code 125 using command down'); settle()
def dbl(p): reveal(p); go()
def get(v):
    d = os.path.expanduser(f"~/Downloads/{v}"); os.makedirs(d)
    sh(f"gh release download {v} -p baizigui-mac.zip -D {d}; cd {d}; {Q} baizigui-mac.zip; open -a 'Archive Utility' baizigui-mac.zip")
    for _ in range(40):
        if os.path.exists(d + "/百子櫃.app/Contents/Info.plist"): break
        time.sleep(.5)
    time.sleep(2); return d + "/百子櫃.app"
def put(src): osa('tell application "Finder"', f'duplicate (POSIX file "{src}" as alias) to (path to applications folder) with replacing', "end tell"); sh(f"grep -A1 VersionString '{APP}/Contents/Info.plist' | tail -1; xattr '{APP}'")
def clean(): sh(f"xattr -dr com.apple.quarantine '{APP}'")
s = sys.argv[1]
sh("sw_vers -productVersion; uname -m")
new = get("v0.4.3")
if s == "replace":
    old = get("v0.4.2"); put(old); clean(); dbl(APP); state("舊版"); put(new); clean(); dbl(APP); state("開著時換新版")
    sh("pkill -f MacOS/baizigui; sleep 2"); dbl(APP); state("結束後再開")
elif s == "block_done_xattr":
    put(new); dbl(APP); state("被擋"); click("Done"); clean(); dbl(APP); state("按完成並解除後再開"); dbl(APP); state("再開一次")
elif s == "block_trash":
    put(new); dbl(APP); state("被擋"); click("Move to Trash"); state("丟垃圾桶後"); sh("ls /Applications | grep 百; ls ~/.Trash"); put(new); clean(); dbl(APP); state("重放一份再開")
elif s == "gone":
    put(new); clean(); osa('tell application "Finder"', "activate", "reveal (POSIX file \"" + APP + "\" as alias)", "end tell"); time.sleep(2)
    subprocess.Popen(f"sleep 0.6; mv '{APP}' /tmp/moved.app", shell=True)
    osa('tell application "Finder" to activate', "delay 0.5", 'tell application "System Events" to key code 125 using command down'); settle(); state("開啟的瞬間不見"); 
elif s == "dock":
    put(new); clean()
    sh(f"defaults write com.apple.dock persistent-apps -array-add '<dict><key>tile-data</key><dict><key>file-data</key><dict><key>_CFURLString</key><string>{APP}</string><key>_CFURLStringType</key><integer>0</integer></dict></dict></dict>'; killall Dock; sleep 5")
    sh("""osascript -e 'tell application "System Events" to tell process "Dock" to get name of every UI element of every UI element' | tr ',' '\n' | grep 百""")
    def dock(): osa('tell application "System Events" to tell process "Dock" to click (first UI element of UI element 1 whose name contains "百子櫃")'); settle()
    dock(); state("Dock正常"); sh("pkill -f MacOS/baizigui; sleep 2"); sh(f"rm -rf '{APP}'"); dock(); state("Dock指向刪掉的App")
    put(new); clean(); dock(); state("Dock放回新版")
sh("log show --last 4m --style compact --predicate 'process == \"CoreServicesUIAgent\" OR process == \"Finder\" OR process == \"Dock\" OR process == \"lsd\"' | grep -E -- 'Code=-43|error -43|-43[^0-9A-F-]|fnfErr' | cut -c1-400 | tail -12", 60)
