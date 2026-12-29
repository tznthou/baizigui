"""測試用的假 AI 服務，回覆固定的分類。"""
import json,http.server,re
class H(http.server.BaseHTTPRequestHandler):
    def log_message(s,*a): pass
    def do_GET(s): s.out({"data":[{"id":"fake-1"},{"id":"fake-2"}]})
    def do_POST(s):
        b=json.loads(s.rfile.read(int(s.headers['content-length'])));q=json.loads(b['messages'][1]['content'])
        g={}
        for f in q['files']:
            n=f['name'];k='設計課' if '設計' in n or 'Figma' in n else '京都旅行' if '金閣' in n or 'IMG' in n else '帳務' if re.search('發票|帳單|invoice|預算|報表',n) else 'Screenshots' if '截圖' in n else None
            g.setdefault(k,[]).append(f['id'])
        a={"drawers":[{"name":k,"why":k+"相關的檔案放一起","ids":v} for k,v in g.items() if k],"stay":g.get(None,[])}
        s.out({"choices":[{"message":{"content":json.dumps(a)},"finish_reason":"stop"}],"usage":{"prompt_tokens":1840,"completion_tokens":310}})
    def out(s,o):
        b=json.dumps(o).encode();s.send_response(200);s.send_header('content-length',str(len(b)));s.end_headers();s.wfile.write(b)
http.server.ThreadingHTTPServer(('127.0.0.1',9911),H).serve_forever()
