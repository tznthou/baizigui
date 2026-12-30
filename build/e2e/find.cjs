// 在打開的資料夾裡找檔名：打字、注音、鍵盤、很多結果、慢、出錯、找到一半去做別的。用法：node find.cjs <網址> <假家目錄> <瀏覽器> <截圖資料夾>
// 真的打開檔案由 build/smoke.sh 和 smoke-windows.py 測，這裡攔下來看送了什麼。
const pw=require('playwright'),fs=require('fs');const win=process.platform==='win32',eng=process.argv[4]||'chromium',H=process.argv[3],out=process.argv[5]||'.';
const ok=(c,m)=>{console.log((c?'ok   ':'FAIL ')+m);if(!c)process.exitCode=1};
const D=H+'/Find',S=win?'\\':'/';for(const d of ['工作/2026 報帳','工作/發票與收據','很多','別處'])fs.mkdirSync(`${D}/${d}`,{recursive:true});
for(const n of ['發票 冰箱.pdf','發票工具.exe','工作/2026 報帳/高鐵發票 臺北.PDF','工作/發票與收據/明細.xlsx','別處/ＡＢＣ.txt',...(win?[]:['別處/<img src=x>.txt'])])fs.writeFileSync(`${D}/${n}`,n);
for(let i=0;i<260;i++)fs.writeFileSync(`${D}/很多/照片 ${String(i).padStart(3,'0')} ${'很長的檔名'.repeat(i%9)}.jpg`,'x');
(async()=>{const b=await pw[eng].launch(win?{channel:'msedge'}:{});const c=await b.newContext({viewport:{width:1360,height:820}});const p=await c.newPage();p.setDefaultTimeout(8000);
const errs=[];p.on('pageerror',e=>errs.push(e.message));
const shot=n=>p.screenshot({path:`${out}/f-${n}.png`}),text=s=>p.textContent(s),names=()=>p.locator('#hits b').allTextContents();
const step=async(name,f)=>{if(process.env.ONLY&&!name.includes(process.env.ONLY))return;try{await f()}catch(e){ok(false,name+'：'+e.message.split('\n')[0]);await shot('fail').catch(()=>{})}};
const open=async n=>{await p.fill('#path','~/'+n);await p.press('#path','Enter');await p.waitForFunction(n=>st.view==='map'&&st.map.path.endsWith(n)&&!st.stale,n)};
// 上一次的標題可能一樣，要等到這一次的回覆才算
const look=async(q,title)=>{await Promise.all([p.waitForResponse(r=>new URL(r.url()).searchParams.get('q')===q),p.fill('#find',q)]);await p.waitForTimeout(30);await p.waitForFunction(t=>$('found-title').textContent.includes(t)&&!$('found').hidden,title)};
const map=()=>p.isVisible('#tiles');
const sent=[];let bad='';await p.route('**/api/open',r=>{sent.push(r.request().postDataJSON());return bad?r.fulfill({status:500,json:{error:bad}}):r.fulfill({json:{ok:true}})});
await p.goto(process.argv[2]);await p.waitForSelector('#places button');

await step('找得到',async()=>{await open('Find');await p.locator('#find').pressSequentially('發票',{delay:30});await p.waitForFunction(()=>$('found-title').textContent==='找到 4 個');
  ok(JSON.stringify(await names())===JSON.stringify(['發票 冰箱.pdf','發票工具.exe','發票與收據','高鐵發票 臺北.PDF']),'近的排前面 '+await names());ok(!await map()&&await p.getAttribute('#as-map','aria-pressed')==='false','結果換掉空間圖，切換鈕都不亮');
  ok((await p.locator('#hits mark').allTextContents()).every(x=>x==='發票'),'相符的字有標出來');ok((await p.locator('#hits li > .link').allTextContents()).join()==='打開,顯示位置,走進去,打開','文件打開、執行檔只顯示位置、資料夾走進去');await shot('hits');
  for(const i of [0,1])await p.locator('#hits li > .link').nth(i).click();await p.waitForTimeout(200);ok(sent.length===2&&sent.every(x=>x.find&&Number.isInteger(x.id)&&Object.keys(x).length===2),'只送編號，不送路徑');
  bad='打不開這個檔案，可能沒有能開它的程式';const k=p.locator('#hits li > .link').first();await k.focus();await p.keyboard.press('Enter');await p.waitForSelector('#toast:not([hidden])');ok((await text('#toast-text')).includes('打不開')&&await k.isEnabled(),'打不開會說，也能再按');bad='';await p.click('#toast-x');
  await look('台北','找到 1 個');ok((await text('#hits mark'))==='臺北','打台也找得到臺');await look('abc','找到 1 個');ok((await text('#hits mark'))==='ＡＢＣ','不分全形半形和大小寫');await look('pdf 冰箱','找到 1 個');ok(await p.locator('#hits mark').count()===2,'好幾個字用空白隔開');
  if(!win){await look('<img','找到 1 個');ok(await p.locator('#hits img').count()===0,'檔名裡的網頁語法不會被執行')}
  await look('沒有這個東西','沒有這個東西');ok((await text('#hits')).includes('少打幾個字'),'找不到有說明');await shot('none')});

await step('離開搜尋',async()=>{await look('發票','找到 4 個');await p.press('#find','Escape');ok(await map()&&await p.inputValue('#find')===''&&await p.getAttribute('#as-map','aria-pressed')==='true','按 Esc 回到空間圖');
  await p.click('#as-list');await look('發票','找到 4 個');ok(await p.isHidden('#table'),'清單也會換掉');await p.click('#find-x');ok(await p.isVisible('#table')&&await p.evaluate(()=>document.activeElement.id==='find'),'清掉後回到原本的清單，游標還在搜尋框');
  await look('發票','找到 4 個');await p.click('#as-map');ok(await map()&&await p.isHidden('#found'),'找到一半可以直接切回空間圖');await look('發票','找到 4 個');await p.fill('#find','');await p.waitForSelector('#tiles');ok(await p.isHidden('#found'),'把字刪光就回去');
  await look('高鐵','找到 1 個');await p.click('#hits .where .link');await p.waitForFunction(()=>st.map.path.endsWith('2026 報帳'));ok(await map()&&await p.inputValue('#find')==='','點位置走進那個資料夾');
  await look('高鐵','找到 1 個');ok((await text('#hits .where')).includes('這一層'),'只找目前這一層和底下');await p.click('#places button[data-path$="Desktop"]');await p.waitForFunction(()=>st.map.path.endsWith('Desktop'));ok(await p.isHidden('#found')&&await p.inputValue('#find')==='','換資料夾就清掉');
  await open('Find');await look('收據','找到 1 個');await p.click('#hits li > .link');await p.waitForFunction(()=>st.map.path.endsWith('發票與收據'));ok(await map(),'資料夾走得進去');await open('Find')});

await step('注音和鍵盤',async()=>{let n=0;const count=r=>{if(r.url().includes('/api/find'))n++};p.on('request',count);
  await p.evaluate(()=>{const f=$('find');f.focus();f.dispatchEvent(new CompositionEvent('compositionstart'));f.value='ㄈㄚ';f.dispatchEvent(new InputEvent('input',{isComposing:true,bubbles:true}));f.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',keyCode:229,bubbles:true}));f.dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',keyCode:229,bubbles:true}))});await p.waitForTimeout(350);
  ok(n===0&&await p.inputValue('#find')==='ㄈㄚ','注音還沒選字就不找，Esc 和 Enter 也不搶走');await p.evaluate(()=>{const f=$('find');f.value='發票';f.dispatchEvent(new CompositionEvent('compositionend'))});await p.waitForFunction(()=>$('found-title').textContent==='找到 4 個'&&!$('found').hidden);ok(n===1,'選好字馬上找一次');
  // Mac 的 Safari 預設按 Tab 只停在輸入框，要按 Option+Tab 才會走到按鈕
  const tab=process.platform==='darwin'&&eng==='webkit'?'Alt+Tab':'Tab';await p.focus('#find');for(let i=0;i<4;i++)await p.keyboard.press(tab);ok(await p.evaluate(()=>!!document.activeElement.closest('#hits')),'只用鍵盤走得到結果');await p.press('#find','Escape');p.off('request',count)});

await step('很多結果',async()=>{await look('照片','找到 260 個');ok((await text('#found-note')).includes('先列出 200 個')&&await p.locator('#hits li').count()===200,'太多時說明只列出一部分');ok(await p.evaluate(()=>{const h=$('hits');h.scrollTop=9999;return h.scrollTop>0&&document.documentElement.scrollWidth<=innerWidth}),'清單自己捲，不撐破畫面');await p.press('#find','Escape')});

await step('慢和出錯',async()=>{let free;const gate=new Promise(f=>free=f);await p.route('**/api/find*',async r=>{if(decodeURIComponent(r.request().url()).endsWith('發'))await gate;await r.continue().catch(()=>{})});
  await p.fill('#find','發');await p.waitForFunction(()=>$('found-title').textContent==='正在找…');ok(true,'慢的時候說正在找');await look('冰箱','找到 1 個');free();await p.waitForTimeout(400);ok((await names()).join()==='發票 冰箱.pdf','先前比較慢的結果不會蓋掉新的');await p.unroute('**/api/find*');
  await p.route('**/api/find*',r=>r.fulfill({status:400,json:{error:'測試用的錯誤'}}));await p.fill('#find','工具');await p.waitForSelector('#toast:not([hidden])');ok((await text('#toast-text')).includes('測試用的錯誤'),'出錯會說');await p.unroute('**/api/find*');await p.click('#toast-x');await look('工具','找到 1 個');ok(true,'之後照常能找');await p.press('#find','Escape')});

await step('找到一半去做別的',async()=>{await open('Desktop');await p.waitForTimeout(2200);await p.route('**/api/scan',async r=>{await new Promise(f=>setTimeout(f,900));await r.continue().catch(()=>{})});fs.writeFileSync(D+'/後來才有.txt','x'.repeat(9000));
  await p.fill('#path','~/Find');await p.press('#path','Enter');await p.waitForFunction(()=>st.map.path.endsWith('Find')&&st.stale);await look('後來','找到 1 個');await p.waitForFunction(()=>!st.stale);await p.waitForTimeout(100);ok(await p.isVisible('#found')&&!await map()&&await p.inputValue('#find')==='後來','背景更新完，搜尋結果還在');await p.unroute('**/api/scan');
  await p.click('#how-deep');await p.waitForSelector('#scope:not([hidden])');ok(await p.isHidden('#found'),'改選連子資料夾彙整，換成挑資料夾');await p.locator('#tree input').first().check();await look('發票','找到 4 個');ok(await p.isHidden('#scope'),'挑到一半也能找');await p.press('#find','Escape');ok(await p.isVisible('#scope')&&await p.locator('#tree input').first().isChecked(),'找完回來，勾好的還在');await p.click('#how-here');
  await look('發票','找到 4 個');await p.click('#do-plan');await p.click('#skip',{timeout:3000}).catch(()=>{});await p.waitForSelector('#v-plan:not([hidden])');await p.click('#apply');await p.waitForSelector('#v-done:not([hidden])',{timeout:15000});await p.click('#done-map');await p.waitForSelector('#v-map:not([hidden])');ok(await p.isHidden('#found')&&await map(),'搬完檔案，不會留著搬之前的結果');
  await look('冰箱','找到 1 個');ok(!(await text('#hits .where')).includes('這一層'),'馬上再找，是搬過之後的位置');await p.click('#open-history');await p.locator('.his .btn').first().click();await p.waitForFunction(()=>$('done-title').textContent.includes('原位'),null,{timeout:15000});await open('Find')});

for(const [w,h] of [[1100,620],[800,600],[390,700]])await step(`${w}×${h}`,async()=>{await p.setViewportSize({width:w,height:h});await look('照片','找到 260 個');ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),`${w}×${h} 不用左右捲`);
  ok(await p.evaluate(()=>{const a=$('find').getBoundingClientRect(),l=document.querySelector('#hits li > .link').getBoundingClientRect();return a.width>150&&a.right<=innerWidth&&l.right<=innerWidth}),`${w}×${h} 搜尋框和按鈕都在畫面裡`);await shot(String(w));await p.press('#find','Escape')});
ok(errs.length===0,'沒有程式錯誤 '+errs.join('|'));await b.close()})().catch(e=>{console.error('FAIL',e.message);process.exit(1)});
