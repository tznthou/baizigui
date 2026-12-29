// 用真的瀏覽器走一遍完整流程。用法：node e2e.cjs <網址> <假家目錄> <瀏覽器> <截圖資料夾>
const pw=require('playwright');const chromium=pw[process.argv[4]||'chromium'];const fs=require('fs');const win=process.platform==='win32';
const ok=(c,m)=>{console.log((c?'ok   ':'FAIL ')+m);if(!c)process.exitCode=1};
const D=process.argv[3]+'/Downloads',out=process.argv[5]||'.';const ls=()=>{const r=[];const w=(d,p)=>{for(const e of fs.readdirSync(d,{withFileTypes:true}))e.isDirectory()?w(d+'/'+e.name,p+e.name+'/'):r.push(p+e.name)};w(D,'');return r.sort().join('\n')};
(async()=>{const b=await chromium.launch(win?{channel:'msedge'}:{});const c=await b.newContext({viewport:{width:1360,height:820}});const p=await c.newPage();p.setDefaultTimeout(8000);
let dialogs=0;p.on('dialog',d=>{dialogs++;d.dismiss()});const errs=[];p.on('pageerror',e=>errs.push(e.message));p.on('console',m=>!shooting&&/Content Security|Refused/.test(m.text())&&errs.push(m.text()));
// Playwright 截圖時會插入自己的樣式，WebKit 會回報被 CSP 擋下；那不是 App 的錯，截圖期間不收集。
let shooting=false;const shot=async f=>{shooting=true;await p.screenshot({path:out+f});await p.waitForTimeout(100);shooting=false};
const before=ls();
await p.goto(process.argv[2]);await p.click('#places button');await p.waitForSelector('.tile');await p.waitForTimeout(300);await shot('/2map.png');
ok(!(await p.url()).includes('c=')&&(await c.cookies()).length===0,'網址不留入場券');
await p.click('#open-settings');await p.selectOption('#s-provider','deepseek');ok(await p.inputValue('#s-model')==='deepseek-flash'&&await p.inputValue('#s-base')==='https://api.deepseek.com'&&(await p.textContent('#s-key-hint')).includes('DeepSeek'),'選 DeepSeek 會帶出網址和型號');await shot('/3deepseek.png');await p.selectOption('#s-provider','custom');await p.fill('#s-base','http://127.0.0.1:9911/v1');await p.click('#s-list');await p.waitForFunction(()=>document.querySelectorAll('#s-models option').length===2);
await p.fill('#s-model','fake-1');await p.click('#s-test');await p.waitForFunction(()=>document.querySelector('#s-msg').textContent.includes('成功'));ok(true,'列型號與測試連線');
await p.check('#s-use');await p.click('#set button[type=submit]');await p.waitForSelector('#ai-more:not([hidden])');
// 動畫：記下最後看到的數字，跟真的結果比
await p.evaluate(()=>{const f=document.querySelector('#flow');new MutationObserver(()=>{const h=[...f.querySelectorAll('.drawer')].map(x=>[x.querySelector('.tag').textContent,+x.querySelector('.num').textContent.replace(/\D/g,'')]);if(h.length)window.flowEnd=Object.fromEntries(h)}).observe(f,{subtree:true,childList:true,characterData:true})});
await p.fill('#pref','課程放一起');await p.click('#do-plan');await p.waitForSelector('#skip:not([hidden])');await p.waitForTimeout(900);await shot('/7flow.png');ok(await p.locator('#flow .drawer.in').count()>0,'檔案流進抽屜的動畫');await p.waitForSelector('.drawer[data-drawer="設計課"]');await p.waitForSelector('.pic img');await p.waitForTimeout(600);await shot('/8ai.png');
ok((await p.textContent('#plan-note')).includes('1,840'),'顯示 AI 用量');
ok(await p.evaluate(()=>{const e=Object.entries(window.flowEnd||{});return e.length>1&&e.every(([n,c])=>parseInt(document.querySelector(`.drawer[data-drawer="${n}"] .num`).textContent.replace(/,/g,''))===c)}),'動畫裡的數量和提案一樣');
// 拖拉
await p.click('.drawer[data-drawer=""]');await p.waitForTimeout(300);
const n0=await p.locator('.drawer[data-drawer="帳務"] .num').textContent();
await p.locator('.file',{hasText:'讀書筆記'}).dragTo(p.locator('.drawer[data-drawer="帳務"]'));const n1=await p.locator('.drawer[data-drawer="帳務"] .num').textContent();ok(n0!==n1,`拖進抽屜 ${n0} -> ${n1}`);
// 勾選後移動、XSS 檔名
await p.locator('.file',{hasText:'onerror'}).locator('input').check();await p.selectOption('.trayhead select',{label:'設計課'});await p.click('.drawer[data-drawer="設計課"]');ok(await p.locator('.file',{hasText:win?'&lt;img src=x':'<img src=x'}).count()===1,'奇怪檔名照原樣顯示');
if(win){const names=(await p.locator('.file b').allTextContents()).concat(await p.locator('#cabinet').textContent());ok(!names.join().includes('desktop.ini')&&!names.join().includes('.lnk'),'隱藏檔和捷徑檔不列入')}
// 改名、不合格名稱
await p.fill('.trayhead input.name','../壞');await p.press('.trayhead input.name','Enter');await p.waitForSelector('#toast:not([hidden])');ok(await p.locator('.drawer[data-drawer="設計課"]').count()===1,'擋掉不合格名稱');await p.click('#toast-x');
await p.fill('.trayhead input.name','設計課 2026');await p.press('.trayhead input.name','Enter');await p.waitForSelector('.drawer[data-drawer="設計課 2026"]');
// 改成既有抽屜 = 合併
await p.click('.drawer[data-drawer="京都旅行"]');await p.fill('.trayhead input.name','旅行照片');await p.press('.trayhead input.name','Enter');await p.waitForSelector('.drawer[data-drawer="旅行照片"]');ok(await p.locator('.drawer[data-drawer="旅行照片"] .new').count()===0,'改成既有資料夾名稱就沿用');
await p.click('.drawer.add');ok(await p.evaluate(()=>document.activeElement.classList.contains('name')),'加抽屜後游標在名稱上');
// 提案後檔案被改
fs.appendFileSync(D+'/讀書筆記.md','改過');
await p.click('#apply');await p.waitForSelector('#v-done:not([hidden])');await shot('/9done.png');ok((await p.textContent('#done-fail')).includes('讀書筆記'),'變動過的檔案有說明沒搬');
ok(fs.existsSync(D+'/旅行照片/金閣寺 (1).jpg')&&fs.existsSync(D+'/設計課 2026/Figma-126.dmg'),'檔案真的進抽屜');
await p.click('#done-map');await p.waitForSelector('.tile');await p.click('#open-history');await p.waitForSelector('.his');await shot('/10his.png');await p.click('.his .btn');await p.waitForSelector('#v-done:not([hidden])');
ok(ls()===before,'復原後和一開始完全一樣');
await p.click('#done-map');await p.waitForSelector('.tile');await p.locator('.tile.dir').first().focus();await p.setViewportSize({width:1300,height:800});await p.waitForTimeout(200);await p.keyboard.press('Enter');await p.waitForFunction(()=>document.querySelectorAll('#crumbs li').length===2);ok(true,'改了視窗大小，鍵盤還是能走進資料夾');
// 關掉動畫、略過動畫
await p.fill('#path','~/Downloads');await p.press('#path','Enter');await p.waitForSelector('#do-plan:not([disabled])');
await p.click('#open-settings');await p.uncheck('#s-motion');await p.click('#set button[type=submit]');await p.waitForSelector('#d-settings:not([open])',{state:'attached'});let t0=Date.now();await p.click('#do-plan');await p.waitForSelector('#v-plan:not([hidden])');ok(Date.now()-t0<1500,`關掉動畫就不用等 ${Date.now()-t0}ms`);await p.click('#plan-back');
await p.click('#open-settings');ok(!await p.isChecked('#s-motion'),'記得關掉了動畫');await p.check('#s-motion');await p.click('#set button[type=submit]');await p.waitForSelector('#d-settings:not([open])',{state:'attached'});await p.click('#do-plan');await p.click('#skip');t0=Date.now();await p.waitForSelector('#v-plan:not([hidden])');ok(Date.now()-t0<800,'可以略過動畫');await p.click('#plan-back');
if(win){await p.fill('#path','"'+D.replaceAll('/','\\')+'"');await p.press('#path','Enter');await p.waitForFunction(()=>document.querySelectorAll('#crumbs li').length===1&&!document.querySelector('#v-map').hidden);await p.click('#do-clean');await p.waitForSelector('#v-plan:not([hidden])');const t=await p.textContent('#tray');ok(t.includes('舊版安裝程式.exe')&&t.includes('金閣寺')&&!t.includes('小工具'),'找重複檔不拆程式資料夾');await shot('/11clean.png');await p.click('#plan-back')}
await p.fill('#path','~/沒有這個');await p.press('#path','Enter');await p.waitForSelector('#toast:not([hidden])');ok((await p.textContent('#toast-text')).includes('找不到'),'找不到資料夾有說明');
await p.fill('#path',win?'~\\AppData':'~/Library');await p.press('#path','Enter');await p.waitForSelector('#guard:not([hidden])');ok(await p.locator('#actions').isHidden(),'系統資料夾只能看');
ok(dialogs===0,'沒有彈出對話框');ok(errs.length===0,'沒有程式錯誤 '+errs.join('|'));
await p.click('#quit');await p.waitForFunction(()=>document.body.textContent.includes('已經結束'));await b.close()})().catch(e=>{console.error('FAIL',e.message);process.exit(1)})
