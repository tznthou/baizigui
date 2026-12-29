"""在 Mac 上打開真的選擇資料夾視窗，用鍵盤選、取消，再確認畫面關掉時視窗會跟著關。用法：pick-mac.py <執行檔> <截圖資料夾>"""
import http.client, json, os, shutil, subprocess, sys, threading, time

exe, shots = os.path.abspath(sys.argv[1]), sys.argv[2]
work = os.path.expanduser("~/baizigui-pick")
shutil.rmtree(work, ignore_errors=True)
want = work + "/要選的 資料夾/結尾有空白 "
os.makedirs(want + "/裡面一層")
env = {**os.environ, "BAIZIGUI_DATA": work + "/data"}
bad = 0


def check(ok, name, more=""):
    global bad
    print("ok  " if ok else "FAIL", name, more, flush=True)
    bad += not ok


def js(code):
    r = subprocess.run(["osascript", "-l", "JavaScript", "-e", code], capture_output=True, text=True, timeout=20)
    return r.stdout.strip() or r.stderr.strip()


def windows():
    """畫面上的視窗，最前面的排第一個。"""
    return json.loads(js("ObjC.import('CoreGraphics');JSON.stringify(ObjC.deepUnwrap(ObjC.castRefToObject($.CGWindowListCopyWindowInfo(1,0)))"
                         ".filter(w=>w.kCGWindowBounds.Height>200&&w.kCGWindowLayer>=0&&w.kCGWindowOwnerName!=='Dock').map(w=>[w.kCGWindowOwnerName,w.kCGWindowLayer,w.kCGWindowOwnerPID]))"))


def asking():
    return subprocess.run(["pgrep", "-f", "NSOpenPanel.openPanel"], capture_output=True, text=True).stdout.split()


def key(code):
    print("    ", subprocess.run(["osascript", "-e", f'tell application "System Events" to key code {code}'], capture_output=True, text=True, timeout=20).stderr.strip())


subprocess.run([exe, "-no-open"], env=env, check=True, stdout=subprocess.DEVNULL)
run = json.load(open(work + "/data/run.json"))


class Ask(threading.Thread):
    def __init__(self, path):
        super().__init__(daemon=True)
        self.path, self.got = path, None
        self.c = http.client.HTTPConnection("127.0.0.1", run["port"], timeout=50)
        self.start()

    def run(self):
        try:
            self.c.request("POST", "/api/pick", json.dumps({"path": self.path}), {"X-Baizi-Token": run["token"], "Content-Type": "application/json"})
            self.got = json.loads(self.c.getresponse().read())
        except Exception as e:
            self.got = repr(e)


def wait(f, s=15):
    end = time.time() + s
    while time.time() < end:
        if v := f():
            return v
        time.sleep(0.3)
    return f()


try:
    subprocess.run(["open", "-a", "TextEdit", os.path.abspath("README.md")])  # 前面先擋一個別的程式
    wait(lambda: any(w[0] == "TextEdit" for w in windows()))
    a = Ask(want)
    t = time.time()
    w = wait(lambda: [x for x in windows() if str(x[2]) in asking()])
    print("    ", windows())
    check(w, "視窗有跳出來", f"{time.time() - t:.1f} 秒")
    check(windows()[0][0] == (w[0][0] if w else None), "視窗在最前面，沒有被別的程式蓋住")
    time.sleep(1.5)
    subprocess.run(["screencapture", "-x", shots + "/pick-mac.png"])
    key(36)
    a.join(8)
    check(a.got == {"path": want}, "按 Enter 選到目前的資料夾", a.got)
    subprocess.run(["pkill", "-f", "NSOpenPanel.openPanel"])
    a.join(5)

    a = Ask("")
    wait(asking); time.sleep(2.5)
    key(53)
    a.join(8)
    check(a.got == {"path": ""}, "按 Esc 取消", a.got)
    subprocess.run(["pkill", "-f", "NSOpenPanel.openPanel"])
    a.join(5)

    a = Ask("")
    check(wait(asking), "取消後可以再開")
    a.c.sock.shutdown(2)
    check(wait(lambda: not asking(), 6), "畫面關掉，視窗跟著關")
    a = Ask("")
    check(wait(asking), "再開一次")
    q = http.client.HTTPConnection("127.0.0.1", run["port"], timeout=10)
    q.request("POST", "/api/quit", "{}", {"X-Baizi-Token": run["token"], "Content-Type": "application/json"})
    q.getresponse().read()
    check(wait(lambda: not asking() and not os.path.exists(work + "/data/run.json"), 8), "結束百子櫃時，視窗也跟著關")
finally:
    subprocess.run(["pkill", "-x", "TextEdit"])
    subprocess.run(["kill", str(run["pid"])], capture_output=True)
    print(open(work + "/data/service.log").read())
    time.sleep(1)
    shutil.rmtree(work, ignore_errors=True)
sys.exit(bool(bad))
