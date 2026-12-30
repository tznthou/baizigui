"""比較幾個版本打開資料夾的速度和記憶體。

用法：python build/bench.py <工作資料夾> <名稱=執行檔>… [額外的真實資料夾…]
會在工作資料夾建 13 萬個測試檔案。能清掉系統快取的話，也量「沒讀過」的速度（Linux 和 Mac 要有 sudo）。
"""
import json, os, re, statistics, subprocess, sys, time, urllib.parse, urllib.request
sys.stdout.reconfigure(encoding="utf-8")
WIN, MAC = os.name == "nt", sys.platform == "darwin"
ROUNDS = 5


def seed(home):
    for top, folders, files in [("Downloads", 200, 50), ("Documents", 1000, 100), ("Pictures", 200, 100)]:
        for i in range(folders):
            p = os.path.join(home, top, f"g{i % 20}", f"資料夾 {i}")
            if os.path.isdir(p):
                continue
            os.makedirs(p)
            for j in range(files):
                with open(os.path.join(p, f"檔案 {j}.{('pdf', 'jpg', 'txt', 'zip')[j % 4]}"), "wb") as f:
                    f.write(b"x" * (j * 37))


def forget():
    """清掉作業系統的檔案快取。回傳能不能清。"""
    cmd = ["sudo", "-n", "purge"] if MAC else ["sudo", "-n", "sh", "-c", "sync; echo 3 > /proc/sys/vm/drop_caches"]
    if WIN:
        return False
    try:
        return subprocess.run(cmd, capture_output=True, timeout=120).returncode == 0
    except (OSError, subprocess.TimeoutExpired):
        return False


class App:
    def __init__(self, exe, home, data):
        env = {**os.environ, "HOME": home, "USERPROFILE": home, "BAIZIGUI_DATA": data}
        url = subprocess.run([exe, "-no-open", "-idle", "10m"], env=env, stdout=subprocess.PIPE, text=True).stdout.strip()
        self.base, code = url.split("/#c=")
        self.open = urllib.request.build_opener(urllib.request.ProxyHandler({})).open
        self.token = ""
        self.token = self.call("enter", {"code": code})[0]["token"]
        try:
            self.call("update", {})  # 畫面一打開就會問有沒有新版，連線用掉的記憶體也要算
        except OSError:
            pass  # 0.7.0 以前沒有
        self.pid = json.load(open(os.path.join(data, "run.json"), encoding="utf-8")).get("pid")

    def call(self, path, body=None):
        r = urllib.request.Request(self.base + "/api/" + path, data=None if body is None else json.dumps(body).encode(),
                                   headers={"Content-Type": "application/json", "X-Baizi-Token": self.token})
        t = time.perf_counter()
        b = self.open(r, timeout=600).read()
        return json.loads(b or b"{}"), (time.perf_counter() - t) * 1000

    def first(self, path):
        return self.call("scan", {"path": path})

    def again(self, path):
        """切回看過的資料夾：新版先拿記住的結果，舊版只能重掃。"""
        r, ms = self.call("map?cached=1&path=" + urllib.parse.quote(path)) if self.remembers else (None, 0)
        return (r, ms) if r and r.get("tiles") is not None else self.first(path)

    def find(self, path):
        """找檔名：找得到很多的、找不到的都算進去，取比較慢的。0.8.0 以前沒有。"""
        try:
            return None, max(self.call("find?" + urllib.parse.urlencode({"path": path, "q": q}))[1] for q in ("檔案", "找不到的 名稱"))
        except urllib.error.HTTPError:
            return None, float("nan")

    @property
    def remembers(self):
        if not hasattr(self, "_r"):
            try:
                self._r = "stale" in self.call("map?cached=1&path=" + urllib.parse.quote(self.probe))[0]
            except Exception:
                self._r = False
        return self._r

    def memory(self):
        """回傳兩個數字：全部占用，和扣掉程式檔本身、真正屬於它自己的（Mac 的活動監視器和 Windows 的工作管理員看的是這個）。"""
        time.sleep(3)
        run = lambda *c: subprocess.run(c, capture_output=True, text=True, errors="replace").stdout
        if WIN:
            all_ = int(re.sub(r"\D", "", run("tasklist", "/fi", f"PID eq {self.pid}", "/fo", "csv", "/nh").strip().split('","')[-1])) / 1024
            q = f"(Get-CimInstance Win32_PerfFormattedData_PerfProc_Process -Filter 'IDProcess={self.pid}').WorkingSetPrivate"
            return all_, int(run("powershell", "-NoProfile", "-Command", q)) / 1048576
        all_ = int(run("ps", "-o", "rss=", "-p", str(self.pid))) / 1024
        if MAC:
            n, unit = re.search(r"Physical footprint:\s+([\d.]+)([KMG])", run("vmmap", "-summary", str(self.pid))).groups()
            return all_, float(n) * {"K": 1 / 1024, "M": 1, "G": 1024}[unit]
        with open(f"/proc/{self.pid}/smaps_rollup") as f:
            return all_, int(re.search(r"Anonymous:\s+(\d+)", f.read())[1]) / 1024


def main():
    work, rest = os.path.abspath(sys.argv[1]), sys.argv[2:]
    exes = [a.split("=", 1) for a in rest if "=" in a]
    names, real = [n for n, _ in exes], [a for a in rest if "=" not in a]
    home = os.path.join(work, "home")
    seed(home)
    places = [os.path.join(home, n) for n in ("Downloads", "Documents", "Pictures")] + [os.path.realpath(p) for p in real if os.path.isdir(p)]
    cold = forget()
    res, apps = {}, {}
    for i, (name, exe) in enumerate(exes):
        apps[name] = a = App(exe, home, os.path.join(work, f"data-{i}"))
        a.probe = places[0]
        res[name, "idle"] = a.memory()
        for p in places:  # 暖機，順便核對結果
            r = a.first(p)[0]
            res[name, p, "sum"] = (r["files"], r["size"])
    if MAC:  # 剛建好的檔案，Spotlight 會忙著編索引，等它安靜下來
        time.sleep(60)
    # 各版輪流量，機器忽快忽慢時才不會只影響其中一邊
    def measure(kind, fn, rounds, before=lambda: None):
        got = {}
        for i in range(rounds):
            for p in places:
                for name in names[::-1] if i % 2 else names:
                    before()
                    got.setdefault((name, p, kind), []).append(fn(apps[name], p))
        res.update({k: statistics.median(v) for k, v in got.items()})
    if cold:
        measure("cold", lambda a, p: a.first(p)[1], 3, forget)
    measure("first", lambda a, p: a.first(p)[1], ROUNDS)
    for a in apps.values():
        for p in places:
            a.first(p)
    measure("again", lambda a, p: a.again(p)[1], ROUNDS)
    measure("find", lambda a, p: a.find(p)[1], ROUNDS)
    for name, a in apps.items():
        res[name, "mem"] = a.memory()
        try:
            a.call("quit", {})
        except OSError:
            pass
    print(f"{os.cpu_count()} 核心，每項取 {ROUNDS} 次的中位數（沒讀過的量 3 次）。順序：{' -> '.join(names)}")
    for p in places:
        sums = {res[n, p, "sum"] for n in names}
        f, s = res[names[-1], p, "sum"]
        print(f"\n{os.path.basename(p)}：{f:,} 個檔案，{s / 1e6:,.0f} MB，各版結果{'一致' if len(sums) == 1 else f'不一致！{sums}'}")
        for kind, label in (("cold", "沒讀過"), ("first", "重新掃描"), ("again", "切回來"), ("find", "找檔名")):
            if (names[0], p, kind) in res:
                print(f"  {label}\t" + " -> ".join(f"{res[n, p, kind]:.1f}" for n in names) + " ms")
    for i, label in enumerate(("全部占用", "自己用的")):
        print(f"\n記憶體，{label}：剛打開 " + " -> ".join(f"{res[n, 'idle'][i]:.1f}" for n in names) + " MB；看完之後 " + " -> ".join(f"{res[n, 'mem'][i]:.1f}" for n in names) + " MB")


main()
