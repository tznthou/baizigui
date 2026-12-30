"""對打包好的 Windows 執行檔做一輪真的操作。整理用假的資料夾，不碰使用者的檔案。"""
import ctypes, json, os, re, shutil, subprocess, sys, time, urllib.request

exe = os.path.abspath(sys.argv[1])
work = os.path.join(os.environ["USERPROFILE"], "baizigui-smoke")
data = os.path.join(os.environ["LOCALAPPDATA"], "Baizigui")
run = os.path.join(data, "run.json")
shutil.rmtree(work, ignore_errors=True)
d = os.path.join(work, "要整理 的資料夾")
os.makedirs(d)


def check(got, want, name):
    print("ok  " if got == want else "FAIL", name, "" if got == want else f"：得到 {got!r}，應該是 {want!r}")
    if got != want:
        sys.exit(1)


def api(method, path, body=None):
    with open(run, encoding="utf-8") as f:
        r = json.load(f)
    q = urllib.request.Request(f"http://127.0.0.1:{r['port']}/api/{path}", method=method,
                               headers={"X-Baizi-Token": r["token"], "Content-Type": "application/json"},
                               data=None if body is None else json.dumps(body).encode())
    with urllib.request.urlopen(q, timeout=20) as a:
        return json.load(a)


def write(name, text):
    with open(os.path.join(d, name), "w", encoding="utf-8") as f:
        f.write(text)


def alive(pid):
    out = subprocess.run(["tasklist", "/fi", f"PID eq {pid}", "/fo", "csv", "/nh"], capture_output=True).stdout
    return str(pid).encode() in out


for n in ["筆記.txt", "合約.docx", "報告.pdf", "使用中.pdf"]:
    write(n, n)

# 跟使用者連點兩下一樣：不帶參數，從要整理的資料夾裡啟動，會開預設瀏覽器。
start = time.time()
subprocess.run([exe], cwd=d, check=True, timeout=60)
print(f"啟動 {time.time() - start:.1f} 秒")
s = api("GET", "state")
check(s["os"], "windows", "服務啟動")
names = {p["name"]: p["path"] for p in s["places"]}
check(names.get("使用者資料夾", "").lower(), os.environ["USERPROFILE"].lower(), "常用資料夾")
print("    ", names)
pid = json.load(open(run))["pid"]
subprocess.run([exe, "-no-open"], check=True, timeout=60, stdout=subprocess.DEVNULL)
check(json.load(open(run))["pid"], pid, "再點一次沿用同一個服務")

check(api("POST", "scan", {"path": f'"{d}"'})["loose"], 4, "掃描（貼上帶引號的路徑）")
p = api("POST", "plan", {"path": d})["plan"]
# 真的用預設的程式打開，記事本要跑起來
note = next(i for i in p["items"] if i["name"] == "筆記.txt")
seen = lambda: "notepad" in subprocess.run(["tasklist"], capture_output=True, text=True, errors="replace").stdout.lower()
before = seen()
check(api("POST", "open", {"plan": p["id"], "id": note["id"]}), {"ok": True}, "從提案打開檔案")
for _ in range(40):
    if seen():
        break
    time.sleep(0.25)
check((before, seen()), (False, True), "記事本打開了")
subprocess.run(["taskkill", "/im", "notepad.exe", "/f"], capture_output=True)
q = api("GET", "find?" + urllib.parse.urlencode({"path": d, "q": "筆記"}))
check((q["total"], q["hits"][0]["rel"]), (1, "筆記.txt"), "找檔名")
for _ in range(20):
    if not seen():
        break
    time.sleep(0.25)
check(api("POST", "open", {"find": q["id"], "id": 0}), {"ok": True}, "從搜尋結果打開檔案")
for _ in range(40):
    if seen():
        break
    time.sleep(0.25)
check(seen(), True, "記事本又打開了")
subprocess.run(["taskkill", "/im", "notepad.exe", "/f"], capture_output=True)
u = api("POST", "update", {"now": True})
check(re.fullmatch(r"\d+\.\d+\.\d+", u["latest"]) is not None, True, f"真的問得到最新版（{u['latest']}）")
# 用不分享的方式開著一個檔案，模擬 Word、Acrobat 正在編輯。
k = ctypes.windll.kernel32
k.CreateFileW.restype = ctypes.c_void_p
h = k.CreateFileW(os.path.join(d, "使用中.pdf"), 0x80000000, 0, None, 3, 0, None)
r = api("POST", "apply", {"plan": p["id"], "moves": [{"id": i["id"], "drawer": "文件"} for i in p["items"]]})
k.CloseHandle(ctypes.c_void_p(h))
check(r["moved"], 3, "搬進抽屜")
check([f["name"] for f in r["failed"]], ["使用中.pdf"], "使用中的檔案不硬搬")
check("正在使用" in r["failed"][0]["reason"], True, "說得出原因")
check(sorted(os.listdir(os.path.join(d, "文件"))), sorted(["筆記.txt", "合約.docx", "報告.pdf"]), "檔案真的在抽屜裡")
check(api("POST", "reveal", {"path": os.path.join(d, "文件", "筆記.txt")}), {"ok": True}, "在檔案總管顯示")
check(api("POST", "undo", {"batch": r["batch"]})["moved"], 3, "復原")
check(sorted(os.listdir(d)), sorted(["筆記.txt", "合約.docx", "報告.pdf", "使用中.pdf"]), "復原後和原本一樣")

mem = subprocess.run(["powershell", "-NoProfile", "-Command", f"(Get-Process -Id {pid}).PrivateMemorySize64, (Get-Process -Id {pid}).WorkingSet64"],
                     capture_output=True, text=True).stdout.split()
print("記憶體 私有 %d MB，工作集 %d MB" % tuple(int(x) // 1048576 for x in mem))
api("POST", "quit", {})
for _ in range(40):
    if not alive(pid):
        break
    time.sleep(0.25)
check(alive(pid), False, "結束")
check(os.path.exists(run), False, "結束後收掉連線資訊")
