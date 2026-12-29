"""比較兩個版本打開資料夾的速度和記憶體。

用法：python build/bench.py <舊版執行檔> <新版執行檔> <工作資料夾> [額外的真實資料夾…]
會在工作資料夾建 13 萬個測試檔案。能清掉系統快取的話，也量「沒讀過」的速度（Linux 和 Mac 要有 sudo）。
"""
import json, os, re, statistics, subprocess, sys, time, urllib.parse, urllib.request
sys.stdout.reconfigure(encoding="utf-8")
WIN, MAC = os.name == "nt", sys.platform == "darwin"
ROUNDS = 7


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

    @property
    def remembers(self):
        if not hasattr(self, "_r"):
            try:
                self._r = "stale" in self.call("map?cached=1&path=" + urllib.parse.quote(self.probe))[0]
            except Exception:
                self._r = False
        return self._r

    def memory(self):
        time.sleep(3)
        if WIN:
            out = subprocess.run(["tasklist", "/fi", f"PID eq {self.pid}", "/fo", "csv", "/nh"], capture_output=True, text=True, errors="replace").stdout
            return int(re.sub(r"\D", "", out.strip().split('","')[-1])) / 1024
        return int(subprocess.run(["ps", "-o", "rss=", "-p", str(self.pid)], capture_output=True, text=True).stdout) / 1024


def main():
    old, new, work, real = sys.argv[1], sys.argv[2], os.path.abspath(sys.argv[3]), sys.argv[4:]
    home = os.path.join(work, "home")
    seed(home)
    places = [os.path.join(home, n) for n in ("Downloads", "Documents", "Pictures")] + [os.path.realpath(p) for p in real if os.path.isdir(p)]
    cold = forget()
    res, apps = {}, {}
    for name, exe in (("舊", old), ("新", new)):
        apps[name] = a = App(exe, home, os.path.join(work, "data-" + ("old" if name == "舊" else "new")))
        a.probe = places[0]
        for p in places:  # 暖機，順便核對結果
            r = a.first(p)[0]
            res[name, p, "sum"] = (r["files"], r["size"])
    if MAC:  # 剛建好的檔案，Spotlight 會忙著編索引，等它安靜下來
        time.sleep(60)
    # 新舊輪流量，機器忽快忽慢時才不會只影響其中一邊
    def measure(kind, fn, rounds, before=lambda: None):
        got = {}
        for i in range(rounds):
            for p in places:
                for name in ("舊新", "新舊")[i % 2]:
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
    for name, a in apps.items():
        res[name, "mem"] = a.memory()
        try:
            a.call("quit", {})
        except OSError:
            pass
    print(f"{os.cpu_count()} 核心，每項取 {ROUNDS} 次的中位數（沒讀過的量 3 次）")
    for p in places:
        f, s = res["新", p, "sum"]
        same = "一致" if res["舊", p, "sum"] == (f, s) else f"不一致！舊版 {res['舊', p, 'sum']}"
        print(f"\n{os.path.basename(p)}：{f:,} 個檔案，{s / 1e6:,.0f} MB，新舊結果{same}")
        for kind, label in (("cold", "沒讀過"), ("first", "重新掃描"), ("again", "切回來")):
            if ("舊", p, kind) in res:
                o, n = res["舊", p, kind], res["新", p, kind]
                print(f"  {label}\t{o:8.1f} ms -> {n:8.1f} ms\t{o / n:.1f} 倍")
    print(f"\n記憶體：{res['舊', 'mem']:.0f} MB -> {res['新', 'mem']:.0f} MB")


main()
