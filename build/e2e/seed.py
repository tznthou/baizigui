"""在指定的假家目錄放測試檔案。"""
import os,sys,time,random,struct,zlib
win=os.name=="nt"; home=sys.argv[1]; d=home+'/Downloads'; random.seed(4)
os.makedirs(d+'/旅行照片/京都',exist_ok=True); os.makedirs(d+'/Screenshots',exist_ok=True); os.makedirs(d+'/my-app/src',exist_ok=True); os.makedirs(home+('/AppData/X' if win else '/Library/X'),exist_ok=True); os.makedirs(d+'/Demo.app/Contents',exist_ok=True)
for x in ['Desktop','Documents','Pictures']: os.makedirs(home+'/'+x,exist_ok=True)
def png(c,w=320,h=220):
    raw=b''.join(b'\0'+bytes([(c[0]+x//4)%256 if k==0 else (c[1]+y//3)%256 if k==1 else c[2] for x in range(w) for k in range(3)]) for y in range(h))
    ch=lambda t,b: struct.pack('>I',len(b))+t+b+struct.pack('>I',zlib.crc32(t+b))
    return b'\x89PNG\r\n\x1a\n'+ch(b'IHDR',struct.pack('>IIBBBBB',w,h,8,2,0,0,0))+ch(b'IDAT',zlib.compress(raw))+ch(b'IEND',b'')
def w(p,kb,age=5,data=None):
    with open(d+'/'+p,'wb') as f: f.write(data if data is not None else random.randbytes(kb*1024))
    t=time.time()-age*86400; os.utime(d+'/'+p,(t,t))
for i in range(9): w(f'螢幕截圖 2026-12-{i+10} 上午9.0{i}.12.png',0,i,png((i*25,80,160)))
for i in range(7): w(f'IMG_{4210+i}.png',0,40+i,png((200,i*30,90)))
for n,k in [('電費帳單 2026-11.pdf',420),('invoice_apple_1203.pdf',180),('Notion 發票.pdf',90),('租屋合約 掃描.pdf',5200),('設計課 第三週講義.pdf',8800),('設計課 第四週講義.pptx',12400),('設計課 作業.key',3300),('預算表 2027.xlsx',64),('Q4 報表.csv',22),('讀書筆記.md',6),('Figma-126.dmg',61000),('Rectangle0.87.dmg',9000),('node-v22.pkg',41000),('demo reel final.mp4',98000),('訪談錄音.m4a',21000),('assets.zip',34000),('logo 定稿.psd',26000),('NotoSerif.ttf',900),('config.json',2),('怪檔案',12),('未命名.xyz',30),('大檔.zip.crdownload',900)]: w(n,k,60 if n.endswith('dmg') else 8)
b=random.randbytes(7000*1024)
w('旅行照片/京都/金閣寺.jpg',0,300,b); w('金閣寺 (1).jpg',0,20,b); w('金閣寺 副本.jpg',0,10,b)
for i in range(6): w(f'旅行照片/京都/DSC_{i}.jpg',5200+i*400,300)
w('my-app/package.json',1); w('my-app/src/a.js',900); w('Demo.app/Contents/bin',15000); w('.DS_Store',6)
if win: # Windows 檔名不能有角括號；另外放捷徑檔、隱藏的 desktop.ini 和一套免安裝程式
    import ctypes
    w('&lt;img src=x onerror=alert(1)&gt;.txt',3); w('Word.lnk',1); w('desktop.ini',1); ctypes.windll.kernel32.SetFileAttributesW(d+'/desktop.ini',6)
    os.makedirs(d+'/小工具',exist_ok=True); w('小工具/tool.exe',300,90); w('小工具/tool.dll',300,90); w('舊版安裝程式.exe',300,90)
    os.remove(d+'/未命名.xyz') # 總數維持 40 個，假 AI 才會一批問完
else:
    if not os.path.lexists(d+'/hosts捷徑'): os.symlink('/etc/hosts',d+'/hosts捷徑')
    w('<img src=x onerror=alert(1)>.txt',3)
