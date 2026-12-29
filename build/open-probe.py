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
def go(): osa('tell application "Finder" to activate', 'tell application "System Events" to key code 125 using command down'); time.sleep(7)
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
if s == "fresh":
    put(new); clean(); dbl(APP); state("新裝0.4.3")
elif s == "replace":
    old = get("v0.4.2"); put(old); clean(); dbl(APP); state("舊版"); put(new); clean(); dbl(APP); state("開著時換新版")
    sh("pkill -f MacOS/baizigui; sleep 2"); dbl(APP); state("結束後再開")
elif s == "block_then_xattr":
    put(new); dbl(APP); state("被擋"); clean(); dbl(APP); state("對話框還在時解除"); click("Done"); dbl(APP); state("按完成後再開")
elif s == "trash_button":
    old = get("v0.4.2"); put(old); clean(); dbl(APP); put(new); dbl(APP); state("被擋"); click("Move to Trash"); state("丟垃圾桶後"); sh("ls -la /Applications | grep 百; ls -la ~/.Trash"); go(); state("再按開啟")
elif s == "gone":
    put(new); clean(); reveal(APP); sh(f"kill -STOP $(pgrep -x fseventsd); mv '{APP}' /tmp/moved.app"); go(); state("Finder 還沒發現 App 不見了")
    sh("mv /tmp/moved.app '%s'" % APP); clean()
    sh(f"defaults write com.apple.dock persistent-apps -array-add '<dict><key>tile-data</key><dict><key>file-data</key><dict><key>_CFURLString</key><string>{APP}</string><key>_CFURLStringType</key><integer>0</integer></dict></dict></dict>'; killall Dock; sleep 4; rm -rf '{APP}'")
    osa('tell application "System Events" to tell process "Dock" to click UI element "百子櫃" of list 1'); time.sleep(5); state("Dock 指向刪掉的 App")
sh("log show --last 3m --style compact --predicate 'process == \"CoreServicesUIAgent\" OR process == \"Finder\" OR process == \"lsd\"' | grep -E -- '-43|fnf|-10[68][0-9][0-9]|baizigui' | cut -c1-300 | tail -25", 60)
