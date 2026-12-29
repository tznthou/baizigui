"""在 Windows 上打開真的選擇資料夾視窗，用鍵盤選、取消，再確認畫面關掉時視窗會跟著關。用法：pick-windows.py <執行檔> <截圖資料夾>"""
import ctypes, http.client, json, os, shutil, subprocess, sys, threading, time
from ctypes import wintypes as wt

exe, shots = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2])
work = os.path.join(os.environ["USERPROFILE"], "baizigui-pick")
shutil.rmtree(work, ignore_errors=True)
want = os.path.join(work, "要選的 資料夾")
os.makedirs(os.path.join(want, "裡面一層"))
env = {**os.environ, "BAIZIGUI_DATA": os.path.join(work, "data")}
u = ctypes.windll.user32
u.GetForegroundWindow.restype = wt.HWND
bad = 0


def check(ok, name, more=""):
    global bad
    print("ok  " if ok else "FAIL", name, more, flush=True)
    bad += not ok


def text(h):
    b = ctypes.create_unicode_buffer(300)
    u.GetWindowTextW(wt.HWND(h), b, 300)
    return b.value


def each(call, *a):
    out = []
    f = ctypes.WINFUNCTYPE(wt.BOOL, wt.HWND, wt.LPARAM)(lambda h, _: out.append(h) or True)
    call(*a, f, 0)
    return out


def windows():
    """看得到的視窗，最前面的排第一個。"""
    out = []
    for h in each(u.EnumWindows):
        r = wt.RECT()
        u.GetWindowRect(wt.HWND(h), ctypes.byref(r))
        if u.IsWindowVisible(wt.HWND(h)) and r.bottom - r.top > 200:
            out.append((h, text(h)))
    return out


def dialog():
    return next((h for h, t in windows() if t == "百子櫃：選擇要看的資料夾"), None)


def key(vk):
    u.keybd_event(vk, 0, 0, 0)
    u.keybd_event(vk, 0, 2, 0)


def wait(f, s=15):
    end = time.time() + s
    while time.time() < end:
        if v := f():
            return v
        time.sleep(0.01)
    return f()


subprocess.run([exe, "-no-open"], env=env, check=True, stdout=subprocess.DEVNULL)
run = json.load(open(os.path.join(work, "data", "run.json")))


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


note = subprocess.Popen(["notepad.exe"])  # 前面先擋一個別的程式
try:
    wait(lambda: any("otepad" in t for _, t in windows()))
    a = Ask(want)
    t = time.time()
    h = wait(dialog)
    check(h, "視窗有跳出來", f"{time.time() - t:.1f} 秒")
    time.sleep(1.5)
    print("    ", windows(), "前景：", text(u.GetForegroundWindow() or 0))
    check(windows()[0][0] == h, "視窗在最前面，沒有被別的程式蓋住")
    check(u.GetForegroundWindow() == h, "鍵盤直接進到視窗")
    check("選這個" in [text(c) for c in each(u.EnumChildWindows, wt.HWND(h))], "按鈕寫著「選這個」")
    subprocess.run(["powershell", "-NoProfile", "-Command", "Add-Type -A System.Windows.Forms,System.Drawing;$b=[Windows.Forms.Screen]::PrimaryScreen.Bounds;"
                    "$i=New-Object Drawing.Bitmap $b.Width,$b.Height;[Drawing.Graphics]::FromImage($i).CopyFromScreen(0,0,0,0,$i.Size);$i.Save('" + shots + "\\pick-windows.png')"])
    key(13)
    a.join(8)
    check(a.got == {"path": want}, "按 Enter 選到目前的資料夾", a.got)
    if a.is_alive():
        u.PostMessageW(wt.HWND(h), 0x111, 2, 0)
        a.join(5)

    a = Ask("")
    h = wait(dialog); time.sleep(1)
    key(27)
    a.join(8)
    check(a.got == {"path": ""}, "按 Esc 取消", a.got)
    if a.is_alive():
        u.PostMessageW(wt.HWND(h), 0x111, 2, 0)
        a.join(5)

    a = Ask("")
    check(wait(dialog), "取消後可以再開")
    for n in range(1, 11):  # 視窗一消失就馬上再開，多試幾次才碰得到時間差
        a.c.sock.shutdown(2)
        gone = wait(lambda: not dialog(), 6)
        a = Ask("")
        if not (gone and wait(dialog)):
            break
    check(gone, "畫面關掉，視窗跟著關", f"第 {n} 次")
    check(dialog(), "關掉後馬上再開", f"第 {n} 次 {a.got or ''}")
    q = http.client.HTTPConnection("127.0.0.1", run["port"], timeout=10)
    q.request("POST", "/api/quit", "{}", {"X-Baizi-Token": run["token"], "Content-Type": "application/json"})
    q.getresponse().read()
    check(wait(lambda: not dialog() and not os.path.exists(os.path.join(work, "data", "run.json")), 8), "結束百子櫃時，視窗也跟著關")
finally:
    note.kill()
    subprocess.run(["taskkill", "/f", "/pid", str(run["pid"])], capture_output=True)
    print(open(os.path.join(work, "data", "service.log"), encoding="utf-8").read())
    time.sleep(1)
    shutil.rmtree(work, ignore_errors=True)
sys.exit(bool(bad))
