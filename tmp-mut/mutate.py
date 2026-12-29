"""手動埋錯：一次改一處、跑測試、還原。用法：mutate.py <repo> <清單.json> [只跑哪幾個]"""
import json,subprocess,sys,re,time,concurrent.futures as cf,shutil,os
repo,lst=sys.argv[1],json.load(open(sys.argv[2],encoding='utf-8'));N=int(os.environ.get('J','1'))
def sh(d,*a,t=400): return subprocess.run(a,cwd=d,capture_output=True,text=True,encoding='utf-8',errors='replace',timeout=t)
def one(d,i,m):
    f=os.path.join(d,m['file']);s=open(f,encoding='utf-8',newline='').read();assert s.count(m['old'])==1,(i,m['file'],s.count(m['old']))
    open(f,'w',encoding='utf-8',newline='').write(s.replace(m['old'],m['new']));t=time.time()
    try:
        b=sh(d,'go','vet',*m['pkgs'])
        if b.returncode: r=('無效',b.stderr[-300:])
        else:
            try: x=sh(d,'go','test','-count=1','-timeout','120s',*m['pkgs']);r=('存活','') if x.returncode==0 else ('抓到','、'.join(sorted(set(re.findall(r'--- FAIL: (\S+)',x.stdout))))[:160] or x.stdout[-300:])
            except subprocess.TimeoutExpired: r=('抓到','逾時')
    finally: sh(d,'git','checkout','--',m['file'])
    return i,m,r,time.time()-t
dirs=[repo] if N==1 else [f'{os.environ.get("LANES","/tmp/mut")}/w{k}' for k in range(N)]
if N>1:
    for d in dirs: shutil.rmtree(d,ignore_errors=True);sh('/',*['git','clone','-q',repo,d])
def lane(k): return [one(dirs[k],i,m) for i,m in enumerate(lst,1) if (i-1)%N==k]
with cf.ThreadPoolExecutor(N) as ex: res=sorted(sum(ex.map(lane,range(N)),[]),key=lambda r:r[0])
for i,m,(s,w),t in res: print(f"{i:2d} {s} {t:4.0f}s {m['file']}：{m['what']} ← {w}",flush=True)
for d in dirs: print('還原',repr(sh(d,'git','status','--porcelain').stdout))
