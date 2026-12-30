"""測試用的假 AI 服務，回覆固定的分類。"""
import json,http.server,re,time
class H(http.server.BaseHTTPRequestHandler):
    def log_message(s,*a): pass
    # 網址帶 /many 會回很長的清單，帶 /slow 會慢半拍，用來測真的服務會有的狀況
    # /gpt 像 OpenAI 的清單，/none 沒有型號，/broke 沒有額度，/half 只答得出前 200 個；金鑰是 bad 就不收
    def bad(s):
        c=401 if s.headers['authorization']=='Bearer bad' else 402 if '/broke' in s.path and s.command=='POST' else 0
        if c: s.rfile.read(int(s.headers['content-length'] or 0));s.send_response(c);s.send_header('content-length','0');s.end_headers()
        return c
    def do_GET(s):
        if s.bad(): return
        if '/none' in s.path: return s.out({"data":[]})
        if '/gpt' in s.path: return s.out({"data":[{"id":x} for x in ['text-embedding-3-small','gpt-5.4-mini','gpt-5.6-luna','gpt-6-luna','gpt-6.3-astra','gpt-realtime-2.1-mini']]})
        if '/slow' in s.path: time.sleep(1.5)
        s.out({"data":[{"id":f"company/very-long-model-name-{i}-instruct-preview-2026-12-{i%28+1:02d}-with-extended-context"} for i in range(60)] if '/many' in s.path else [{"id":"fake-1"},{"id":"fake-2"}]})
    def do_POST(s):
        if s.bad(): return
        b=json.loads(s.rfile.read(int(s.headers['content-length'])))
        if s.path=='/api/show': return s.out({"capabilities":["completion","vision"]} if ':cloud' not in b['model'] else {"remote_host":"https://ollama.com"})
        c=b['messages'][1]['content'];q=json.loads(c if isinstance(c,str) else c[-1]['text'])
        if '好找的檔名' in b['messages'][0]['content']:
            time.sleep(.15);r=[]
            for f in q['files']:
                m=re.match(r'IMG_42(1\d)',f['name'])
                r.append({"id":f['id'],"about":"金閣寺的池塘和倒影" if m else "看過內容："+f['name'][:12],"name":f"京都金閣寺 {m[1]}" if m else ""})
            return s.out({"choices":[{"message":{"content":json.dumps({"files":r})},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}})
        if q.get('want'): # 跨資料夾彙整：只挑提到的，其他留在原地
            g={k:[f['id'] for f in q['files'] if k in f['name']] for k in ['發票','報價單'] if k in q['want']};used=sum(g.values(),[])
            a={"drawers":[{"name":k,"why":k+"收在一起","ids":v} for k,v in g.items() if v],"stay":[f['id'] for f in q['files'] if f['id'] not in used]}
            return s.out({"choices":[{"message":{"content":json.dumps(a)},"finish_reason":"stop"}],"usage":{"prompt_tokens":1840,"completion_tokens":310}})
        if '/half' in s.path and q['files'][0]['id']>200: s.send_response(500);s.send_header('content-length','0');return s.end_headers()
        g={}
        for f in q['files']:
            n=f['name'];k='設計課' if '設計' in n or 'Figma' in n else '京都旅行' if '金閣' in n or 'IMG' in n else '帳務' if re.search('發票|帳單|invoice|預算|報表',n) else 'Screenshots' if '截圖' in n else None
            g.setdefault(k,[]).append(f['id'])
        a={"drawers":[{"name":k,"why":k+"相關的檔案放一起","ids":v} for k,v in g.items() if k],"stay":g.get(None,[])}
        s.out({"choices":[{"message":{"content":json.dumps(a)},"finish_reason":"stop"}],"usage":{"prompt_tokens":1840,"completion_tokens":310}})
    def out(s,o):
        b=json.dumps(o).encode();s.send_response(200);s.send_header('content-length',str(len(b)));s.end_headers();s.wfile.write(b)
http.server.ThreadingHTTPServer(('127.0.0.1',9911),H).serve_forever()
