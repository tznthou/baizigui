// 用真的瀏覽器走一遍完整流程。用法：node e2e.cjs <網址> <假家目錄> <瀏覽器> <截圖資料夾>
const pw=require('playwright');const chromium=pw[process.argv[4]||'chromium'];const fs=require('fs');const win=process.platform==='win32';
const ok=(c,m)=>{console.log((c?'ok   ':'FAIL ')+m);if(!c)process.exitCode=1};
const D=process.argv[3]+'/Downloads',out=process.argv[5]||'.';const ls=()=>{const r=[];const w=(d,p)=>{for(const e of fs.readdirSync(d,{withFileTypes:true}))e.isDirectory()?w(d+'/'+e.name,p+e.name+'/'):r.push(p+e.name)};w(D,'');return r.sort().join('\n')};
let page;
(async()=>{const b=await chromium.launch(win?{channel:'msedge'}:{});const c=await b.newContext({viewport:{width:1360,height:820}});const p=page=await c.newPage();p.setDefaultTimeout(8000);
let dialogs=0;p.on('dialog',d=>{dialogs++;d.dismiss()});const errs=[];p.on('pageerror',e=>errs.push(e.message));p.on('console',m=>!shooting&&/Content Security|Refused/.test(m.text())&&errs.push(m.text()));
// Playwright 截圖時會插入自己的樣式，WebKit 會回報被 CSP 擋下；那不是 App 的錯，截圖期間不收集。
let shooting=false;const shot=async f=>{shooting=true;await p.screenshot({path:out+f});await p.waitForTimeout(100);shooting=false};
const before=ls();
await p.goto(process.argv[2]);await p.click('#places button');await p.waitForSelector('.tile');await p.waitForTimeout(300);await shot('/2map.png');
ok(!(await p.url()).includes('c=')&&(await c.cookies()).length===0,'網址不留入場券');
await p.click('#open-settings');await p.click('#s-own summary');await p.selectOption('#s-provider','deepseek');ok(await p.inputValue('#s-model')==='deepseek-flash'&&await p.inputValue('#s-base')==='https://api.deepseek.com'&&(await p.textContent('#s-key-hint')).includes('DeepSeek'),'選 DeepSeek 會帶出網址和型號');await shot('/3deepseek.png');await p.selectOption('#s-provider','custom');await p.fill('#s-base','http://127.0.0.1:9911/v1');await p.fill('#s-model','fake-1');await p.click('#s-list');await p.waitForSelector('#s-model-pick:not([hidden])');
// 欄位已經填好型號時，選單還是要列出全部
const opts=await p.$$eval('#s-model-pick option',o=>o.map(x=>x.textContent));ok(opts.join()==='fake-1,fake-2,自己填…'&&await p.inputValue('#s-model-pick')==='fake-1','填好型號後選單仍列出全部');await shot('/3models.png');
await p.selectOption('#s-model-pick','fake-2');ok(await p.inputValue('#s-model')==='fake-2','挑了就換成那個型號');await p.selectOption('#s-model-pick',{label:'自己填…'});ok(await p.isVisible('#s-model')&&await p.isHidden('#s-model-pick'),'可以改回自己填');
// 視窗矮的時候，設定要能捲到底，最下面的選項不能被按鈕列蓋住
await p.setViewportSize({width:1000,height:480});await p.evaluate(()=>document.querySelector('#d-settings').scrollTop=0);await p.mouse.move(500,200);await p.mouse.wheel(0,3000);await p.waitForTimeout(500);
ok(await p.evaluate(()=>{const d=document.querySelector('#d-settings'),l=document.querySelector('#s-peek-out-text').getBoundingClientRect(),f=document.querySelector('#set .foot').getBoundingClientRect();return d.scrollTop>0&&Math.abs(d.scrollTop+d.clientHeight-d.scrollHeight)<2&&l.bottom<=f.top}),'設定視窗可以捲到底');await shot('/3short.png');await p.setViewportSize({width:1360,height:820});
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
// 看內容、檔名建議
const before2=ls();await p.fill('#path','~/Downloads');await p.press('#path','Enter');await p.waitForSelector('#do-plan:not([disabled])');
ok((await p.textContent('#peek-who')).includes('不送檔案內容'),'平常不送內容');await p.check('#use-peek');ok(await p.isVisible('#peek-set'),'沒選型號時帶去設定');await p.click('#peek-set');
ok(await p.isChecked('#s-peek-here'),'預設只給本機看');await p.selectOption('#s-provider','ollama');await p.fill('#s-base','http://127.0.0.1:9911/v1');await p.fill('#s-peek-model','big:cloud');await p.click('#set button[type=submit]');await p.waitForSelector('#d-settings:not([open])',{state:'attached'});
await p.click('#open-settings');await p.click('#s-peek-test');await p.waitForFunction(()=>document.querySelector('#s-msg').className==='bad');ok((await p.textContent('#s-msg')).includes('雲端型號'),'擋下 Ollama 的雲端型號');
ok((await p.textContent('#s-peek-model-pick')).includes('big:cloud（不在清單裡）'),'原本填的型號不在清單也留著');await p.selectOption('#s-peek-model-pick',{label:'自己填…'});await p.fill('#s-peek-model','fake-eye');await p.click('#s-peek-test');await p.waitForFunction(()=>document.querySelector('#s-msg').textContent.includes('圖片和文字'));await shot('/12peekset.png');
await p.check('#s-peek-out');ok(await p.isHidden('#s-peek-model-row')&&(await p.textContent('#s-peek-out-text')).includes('會傳給它'),'要傳出去得自己選');await p.click('#s-own summary');await p.selectOption('#s-provider','custom');ok(await p.isChecked('#s-peek-here'),'換服務就回到只給本機');
await p.click('#set button[type=submit]');await p.waitForSelector('#d-settings:not([open])',{state:'attached'});await p.check('#use-peek');ok((await p.textContent('#peek-who')).includes('fake-eye'),'說明內容給誰看');await shot('/13peek.png');
await p.click('#do-plan');await p.waitForSelector('#enough:not([hidden])');await shot('/14reading.png');ok((await p.textContent('#flow-now')).includes('正在看'),'看得到正在看哪個檔案');
// 測試檔案的內容是亂數，Mac 的 Quick Look 每個都要試到放棄，所以等久一點
let at='';for(t0=Date.now();Date.now()-t0<180000&&await p.isHidden('#v-plan');await p.waitForTimeout(1000)){const n=await p.textContent('#flow-now');if(n!==at){at=n;console.log(`     ${Math.round((Date.now()-t0)/1000)} 秒 ${n}`)}}
await p.waitForSelector('#v-plan:not([hidden])');console.log('     '+await p.textContent('#plan-note'));ok((await p.textContent('#take-all')).includes('7 個'),'有 7 個檔名建議');await p.click('.drawer[data-drawer="京都旅行"]');await shot('/15ideas.png');
await p.locator('.file',{hasText:'IMG_4210'}).locator('.idea button').click();await p.fill('.newname','a/b');await p.press('.newname','Enter');await p.waitForSelector('#toast:not([hidden])');ok(await p.getAttribute('.newname','aria-invalid')==='true','擋掉不合格的檔名，打的字留著');await p.click('#toast-x');
await p.fill('.newname','金閣寺第一張');await p.press('.newname','Enter');await p.click('#take-all');ok(await p.locator('.newname').count()===7&&await p.locator('.newname').first().inputValue()==='金閣寺第一張','全部採用時保留自己改的');
await p.locator('.file',{hasText:'IMG_4211'}).locator('.idea button').click();await p.locator('.file',{hasText:'IMG_4212'}).locator('input[type=checkbox]').check();await p.selectOption('.trayhead select',{label:'留在原地'});await shot('/16named.png');ok((await p.textContent('#bar-text')).includes('改 6 個檔名'),'下方列出會改幾個檔名');
await p.click('#apply');await p.waitForSelector('#v-done:not([hidden])');await shot('/17renamed.png');ok(fs.existsSync(D+'/京都旅行/金閣寺第一張.png')&&fs.existsSync(D+'/京都旅行/IMG_4211.png')&&fs.existsSync(D+'/京都金閣寺 12.png'),'改名、沒改名、留在原地都對');
await p.click('#done-undo');await p.waitForFunction(()=>document.querySelector('#done-title').textContent.includes('回到原位'));ok(ls()===before2,'復原後檔名也回來了');await p.click('#done-map');await p.waitForSelector('.tile');
await p.fill('#path','~/沒有這個');await p.press('#path','Enter');await p.waitForSelector('#toast:not([hidden])');ok((await p.textContent('#toast-text')).includes('找不到'),'找不到資料夾有說明');
await p.fill('#path',win?'~\\AppData':'~/Library');await p.press('#path','Enter');await p.waitForSelector('#guard:not([hidden])');ok(await p.locator('#actions').isHidden(),'系統資料夾只能看');
ok(dialogs===0,'沒有彈出對話框');ok(errs.length===0,'沒有程式錯誤 '+errs.join('|'));
await p.click('#quit');await p.waitForFunction(()=>document.body.textContent.includes('已經結束'));await b.close()})().catch(async e=>{console.error('FAIL',e.message);if(page)console.error('畫面上寫著：',await page.evaluate(()=>['s-msg','toast-text','busy-text'].map(i=>document.getElementById(i)?.textContent).join('｜')).catch(()=>'讀不到'));process.exit(1)})
