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
v = "v0.4.2" if s.endswith("42") else "v0.4.3"
new = get(v)
def cli():
    sh(f"date; open '{APP}'; echo 結果 $?"); settle(); state("用open")
if s.startswith("trash"):
    put(new); dbl(APP); state("被擋"); click("Move to Trash"); put(new); clean(); dbl(APP); state("重放再開"); cli(); dbl(APP); state("第三次")
elif s.startswith("done"):
    put(new)
    dbl(APP)
    for _ in range(30):
        if "Not Opened" in dialogs(): break
        time.sleep(1)
    state("被擋"); click("Done"); clean(); dbl(APP); state("解除再開"); cli(); dbl(APP); state("第三次")
elif s == "dock":
    put(new); clean()
    sh(f"defaults write com.apple.dock persistent-apps -array-add '<dict><key>tile-data</key><dict><key>file-data</key><dict><key>_CFURLString</key><string>file://{APP}/</string><key>_CFURLStringType</key><integer>15</integer></dict></dict></dict>'; killall Dock; sleep 5")
    sh("""osascript -l JavaScript -e "ObjC.import('AppKit');JSON.stringify($.NSScreen.mainScreen.frame)" """)
    def dock():
        sh("""osascript -l JavaScript -e "ObjC.import('AppKit');var f=$.NSScreen.mainScreen.frame.size;var p={x:f.width*.793,y:f.height*.955};[5,1,2].forEach(function(t){\$.CGEventPost(0,\$.CGEventCreateMouseEvent(null,t,p,0));delay(.3)});JSON.stringify(p)" """.replace("\\$", "$").replace("$.", "\\$."))
        settle()
    dock(); state("Dock正常"); sh("pkill -f MacOS/baizigui; sleep 2"); sh(f"rm -rf '{APP}'"); dock(); state("Dock指向刪掉的App")
sh("log show --last 5m --style compact --predicate 'eventMessage CONTAINS \"baizigui\" OR eventMessage CONTAINS \"百子櫃\" OR eventMessage CONTAINS \"AppTranslocation\"' | grep -vE 'TransactionLog|TCC|amfid|filecoord|kernel' | cut -c1-420 | tail -60", 90)
