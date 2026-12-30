// 照真的使用習慣操作：欄位已經有值、清單很長、改到一半去別的地方、視窗很小、只用鍵盤、用注音輸入。
// e2e.cjs 走的是順順的一條路，這裡專門走岔路。用法：node habits.cjs <網址> <假家目錄> <瀏覽器> <截圖資料夾>
const pw=require('playwright'),fs=require('fs');const win=process.platform==='win32',eng=process.argv[4]||'chromium',H=process.argv[3],out=process.argv[5]||'.';
const ok=(c,m)=>{console.log((c?'ok   ':'FAIL ')+m);if(!c)process.exitCode=1};
const D=H+'/Many';fs.mkdirSync(D,{recursive:true});
for(let i=0;i<300;i++)fs.writeFileSync(`${D}/IMG_${4210+i}.txt`,'第 '+i+' 份\n');
for(let i=0;i<40;i++)fs.writeFileSync(`${D}/發票 ${i} ${'很長的檔名'.repeat(i%8)}.pdf`,'x'+i);
for(let i=0;i<30;i++)fs.mkdirSync(`${D}/既有資料夾 ${i}`,{recursive:true});
(async()=>{const b=await pw[eng].launch(win?{channel:'msedge'}:{});const c=await b.newContext({viewport:{width:1360,height:820}});const p=await c.newPage();p.setDefaultTimeout(8000);
const errs=[];p.on('pageerror',e=>errs.push(e.message+(e.stack||'').split('\n')[1]));
// 只重跑某一段：ONLY=名稱的一部分
const step=async(name,f)=>{if(process.env.ONLY&&!name.includes(process.env.ONLY))return;try{await f()}catch(e){ok(false,name+'：'+e.message.split('\n')[0]);await p.screenshot({path:`${out}/h-fail.png`}).catch(()=>{});if(await p.isVisible('#d-settings'))await p.keyboard.press('Escape')}};
const shot=n=>p.screenshot({path:`${out}/h-${n}.png`});
const visible=s=>p.evaluate(s=>{const e=document.querySelector(s);if(!e)return false;const r=e.getBoundingClientRect(),t=document.elementFromPoint(r.x+r.width/2,r.y+r.height/2);return !!t&&(e===t||e.contains(t))},s);
const open=async()=>{await p.fill('#path','~/Many');await p.press('#path','Enter');await p.waitForSelector('#do-plan:not([disabled])')};
const settings=async()=>{await p.click('#open-settings');await p.waitForSelector('#d-settings[open]');if(!await p.isVisible('#s-provider'))await p.click('#s-own summary')};
// 調整過提案再重新分，會先問要不要留著
const sort=async()=>{await p.click('#do-plan');if(await p.isVisible('#d-again'))await p.click('#d-again [value=again]')};
const save=async()=>{await p.click('#set button[type=submit]');await p.waitForSelector('#d-settings:not([open])',{state:'attached'})};
await p.goto(process.argv[2]);await p.waitForSelector('#places button');

await step('不打路徑選資料夾',async()=>{
  // 真的視窗由 build/pick-mac.py 和 pick-windows.py 測，這裡用假的回覆測畫面
  let answer,sent;await p.route('**/api/pick',async r=>{sent=r.request().postDataJSON();const a=await answer;await r.fulfill({json:a}).catch(()=>{})});
  let give;const later=()=>{answer=new Promise(f=>give=f)};
  await shot('home');later();await p.focus('#pick-home');await p.keyboard.press('Enter');await p.waitForSelector('#v-busy:not([hidden])');await shot('picking');ok((await p.textContent('#busy-text')).includes('跳出來的視窗')&&await p.isDisabled('#pick')&&await p.isDisabled('#places button'),'等的時候說明要去哪裡選，也不能再按一次');
  give({path:''});await p.waitForSelector('#v-home:not([hidden])');ok(await p.evaluate(()=>document.activeElement.id==='pick-home')&&await p.isHidden('#toast'),'取消後回到原本的畫面，焦點還在按鈕上');
  later();await p.click('#pick');await p.waitForSelector('#v-busy:not([hidden])');await p.click('#cancel');await p.waitForSelector('#v-home:not([hidden])');ok(await p.isEnabled('#pick')&&await p.isHidden('#toast'),'找不到視窗時，畫面上也能取消');give({path:''});
  answer={error:'打不開選擇資料夾的視窗。可以從左邊挑，或在上面貼上路徑。'};await p.click('#pick');await p.waitForSelector('#toast:not([hidden])');ok((await p.textContent('#toast-text')).includes('打不開')&&await p.isVisible('#v-home'),'打不開時有說明');
  answer={path:await p.evaluate(()=>st.info.places[0].path)};await p.click('#pick-home');await p.waitForSelector('#v-map:not([hidden])');ok(await p.evaluate(()=>st.map.path===st.info.places[0].path)&&await p.isHidden('#toast'),'選好就直接打開');
  answer={path:H+'/已經不見'};await p.click('#pick');await p.waitForSelector('#toast:not([hidden])');ok(await p.isVisible('#v-map')&&await p.evaluate(()=>st.map.path===st.info.places[0].path),'選到的資料夾打不開，留在原本的資料夾');ok(sent.path===await p.evaluate(()=>st.map.path),'從正在看的資料夾開始選');
  // 分到一半去選資料夾又取消，改好的提案要還在
  await sort();await p.click('#skip',{timeout:3000}).catch(()=>{});await p.waitForSelector('#v-plan:not([hidden])');await p.click('.drawer.add');await p.fill('.trayhead input.name','我加的');await p.press('.trayhead input.name','Enter');answer={path:''};await p.click('#pick');await p.waitForSelector('#v-plan:not([hidden])');ok(await p.locator('.drawer[data-drawer="我加的"]').count()===1,'取消選擇後，改到一半的提案還在');
  await p.unroute('**/api/pick')});

await step('讀到一半改選別的',async()=>{const go=n=>p.click(`#places button[data-path$="${n}"]`),path=()=>p.evaluate(()=>st.map.path);
  const hold=ms=>p.route('**/api/scan',async r=>{const q=r.request().postDataJSON().path;await new Promise(f=>setTimeout(f,q.endsWith('Pictures')||q.endsWith('Many')?ms:0));await r.continue().catch(()=>{})});
  await hold(3000);await go('Pictures');await p.waitForSelector('#v-busy:not([hidden])');ok((await p.textContent('#busy-text')).includes('Pictures')&&await p.isEnabled('#pick'),'讀取時寫出正在看哪一個，也能改選');let t=Date.now();await go('Documents');await p.waitForFunction(()=>st.view==='map'&&st.map.path.endsWith('Documents'));ok(Date.now()-t<1500,`點別的馬上換過去 ${Date.now()-t}ms`);
  await p.waitForTimeout(3200);ok((await path()).endsWith('Documents')&&await p.isVisible('#v-map'),'慢的那個後來讀完，也不會把畫面搶回去');
  // 0.15 秒內就改點，等待畫面還沒出現
  await p.evaluate(()=>{const b=n=>[...document.querySelectorAll('#places button')].find(x=>x.dataset.path.endsWith(n));b('Pictures').click();setTimeout(()=>b('Desktop').click(),40)});await p.waitForFunction(()=>st.view==='map'&&st.map.path.endsWith('Desktop'),null,{timeout:2000});ok(true,'剛點下去就改點別的，也有反應');
  await p.evaluate(()=>{for(const n of ['Pictures','Downloads','Pictures','Documents'])[...document.querySelectorAll('#places button')].find(x=>x.dataset.path.endsWith(n)).click()});await p.waitForFunction(()=>st.view==='map'&&st.map.path.endsWith('Documents'));await p.waitForTimeout(400);ok((await path()).endsWith('Documents')&&await p.isHidden('#v-busy')&&await p.isEnabled('#open-history'),'連點好幾個，打開的是最後一個');
  await p.fill('#path','~/Many');await p.press('#path','Enter');await p.waitForSelector('#v-busy:not([hidden])');await go('Pictures');await p.waitForFunction(()=>document.querySelector('#busy-text').textContent.includes('Pictures'));await p.click('#cancel');await p.waitForSelector('#v-map:not([hidden])');ok((await path()).endsWith('Documents'),'換了兩次再取消，回到一開始的資料夾');
  await p.unroute('**/api/scan')});

await step('設定到一半',async()=>{await settings();
  await p.selectOption('#s-provider','openai');await p.fill('#s-key','sk-typed');await p.selectOption('#s-provider','gemini');ok(await p.inputValue('#s-key')==='','換服務不會把金鑰帶到別家');await p.selectOption('#s-provider','openai');ok(await p.inputValue('#s-key')==='sk-typed','切去看別的服務再回來，打好的金鑰還在');
  await p.keyboard.press('Escape');await settings();await p.selectOption('#s-provider','openai');ok(await p.inputValue('#s-key')==='','沒儲存就關掉，下次打開是原本的設定');
  await p.selectOption('#s-provider','custom');await p.fill('#s-base','http://127.0.0.1:9911/slow/v1');await p.click('#s-list');await p.selectOption('#s-provider','deepseek');await p.waitForTimeout(2200);
  ok(await p.isVisible('#s-model')&&!(await p.textContent('#s-msg')).includes('2 個'),'換了服務，晚到的清單不會塞進來');
  await p.selectOption('#s-provider','custom');await p.fill('#s-base','http://127.0.0.1:9911/many/v1');await p.click('#s-list');await p.waitForSelector('#s-model-pick:not([hidden])');await shot('long');
  ok(await p.evaluate(()=>{const d=document.querySelector('#d-settings'),l=document.querySelector('#s-list').getBoundingClientRect();return d.scrollWidth<=d.clientWidth&&l.right<=d.getBoundingClientRect().right-10}),'60 個很長的型號不會撐破視窗');
  await p.fill('#s-base','http://127.0.0.1:9911/v1');await p.click('#s-list');await p.waitForFunction(()=>document.querySelector('#s-msg').textContent.includes('2 個'));await p.selectOption('#s-model-pick','fake-1');await p.click('#s-test');await p.waitForFunction(()=>document.querySelector('#s-msg').textContent.includes('成功'));
  await p.fill('#s-key','changed');ok(!(await p.textContent('#s-msg')).includes('成功'),'改了金鑰，「連線成功」就不能還留著');await p.fill('#s-key','');
  await p.setViewportSize({width:1000,height:480});await p.evaluate(()=>document.querySelector('#d-settings').scrollTop=9999);ok(await visible('#d-settings [data-close]'),'捲到底也看得到關閉鈕');await p.setViewportSize({width:1360,height:820});
  await p.selectOption('#s-provider','gemini');await p.fill('#s-key','sk-gemini');await p.selectOption('#s-provider','custom');await save();await settings();await p.selectOption('#s-provider','gemini');ok((await p.getAttribute('#s-key','placeholder')).includes('已存好')&&await p.inputValue('#s-key')==='','兩家都填了金鑰，儲存時兩家都存');await p.keyboard.press('Escape')});

await step('勾到一半去設定',async()=>{await open();await p.check('#use-ai');await p.check('#use-peek');await p.fill('#pref','照年份分');await p.click('#peek-set');ok(await p.evaluate(()=>document.activeElement.id==='s-peek-model'),'去設定時游標在該填的欄位');await p.fill('#s-peek-model','fake-eye');await save();
  ok(await p.isChecked('#use-ai')&&await p.isChecked('#use-peek')&&await p.inputValue('#pref')==='照年份分','從設定回來，勾好的和填好的都還在')});

await step('切來切去',async()=>{const go=n=>p.click(`#places button[data-path$="${n}"]`),files=()=>p.textContent('#count');
  await go('Downloads');await p.waitForFunction(()=>st.map&&st.map.path.endsWith('Downloads')&&!st.stale);const a=await files();await go('Desktop');await p.waitForFunction(()=>st.map.path.endsWith('Desktop'));
  fs.writeFileSync(H+'/Downloads/後來才有.txt','x'.repeat(9000));await p.waitForTimeout(2200);
  // 掃描先卡住，才看得出來畫面是用記住的結果
  let free;const gate=new Promise(r=>free=r);await p.route('**/api/scan',async r=>{await gate;await r.continue()});
  await go('Downloads');await p.waitForFunction(()=>st.map.path.endsWith('Downloads'));ok(await files()===a&&await p.isHidden('#v-busy'),'切回看過的資料夾，不用等掃描');
  await p.waitForSelector('#fresh:not([hidden])');ok(true,'畫面說正在更新');await p.fill('#path','~/打到一半');await p.focus('#path');free();
  await p.waitForFunction(o=>document.querySelector('#count').textContent!==o,a);ok(await p.isHidden('#fresh')&&(await files())!==a,`背景更新完會換成最新的 ${a} -> ${await files()}`);ok(await p.inputValue('#path')==='~/打到一半','更新時不會蓋掉正在打的路徑');await p.unroute('**/api/scan');
  await go('Desktop');await p.waitForFunction(()=>st.map.path.endsWith('Desktop'));await p.waitForTimeout(2200);fs.unlinkSync(H+'/Downloads/後來才有.txt');
  // 更新到一半走進子資料夾、焦點停在色塊上
  await p.route('**/api/scan',async r=>{await new Promise(f=>setTimeout(f,900));await r.continue().catch(()=>{})});await go('Downloads');await p.waitForSelector('.tile.dir');const name=await p.evaluate(()=>{const t=document.querySelector('.tile.dir');t.focus();return t.dataset.name});
  await p.waitForFunction(()=>!st.stale);await p.waitForTimeout(100);ok(await p.evaluate(()=>document.activeElement.dataset.name)===name,'背景更新後，焦點還在同一塊');
  await go('Desktop');await p.waitForFunction(()=>st.map.path.endsWith('Desktop'));await p.waitForTimeout(2200);await go('Downloads');await p.waitForSelector('.tile.dir');await p.click('.tile.dir');await p.waitForFunction(()=>st.map.path!==st.root);const at=await p.evaluate(()=>st.map.path);await p.waitForFunction(()=>!st.stale);ok(await p.evaluate(()=>st.map.path)===at,'更新到一半走進子資料夾，不會被拉回上層');
  // 更新到一半就去分抽屜
  await go('Desktop');await p.waitForFunction(()=>st.map.path.endsWith('Desktop'));await p.waitForTimeout(2200);await go('Downloads');await p.waitForFunction(()=>st.map.path.endsWith('Downloads')&&st.stale);if(await p.isChecked('#use-ai'))await p.uncheck('#use-ai');await sort();await p.click('#skip',{timeout:3000}).catch(()=>{});await p.waitForSelector('#v-plan:not([hidden])');ok(await p.isHidden('#toast'),'更新到一半就能去分抽屜');await p.click('#plan-back');await p.waitForFunction(()=>!st.stale);await p.unroute('**/api/scan');await open()});

await step('忙的時候',async()=>{if(!await p.isChecked('#use-ai'))await p.check('#use-ai');await p.uncheck('#use-peek');const w=sort();await p.waitForSelector('#v-busy:not([hidden])');ok(await p.isDisabled('#open-history')&&await p.isDisabled('#places button')&&await p.isDisabled('#go button'),'忙的時候不能按的按鈕會變灰');await w;await p.click('#skip');await p.waitForSelector('#v-plan:not([hidden])');ok(await p.isEnabled('#open-history'),'忙完就恢復')});
if(!process.env.ONLY){await p.click('#plan-back').catch(()=>{});await p.uncheck('#use-ai').catch(()=>{});await sort();await p.click('#skip',{timeout:3000}).catch(()=>{});await p.waitForSelector('#v-plan:not([hidden])');}

await step('很長的清單',async()=>{
  const big=await p.evaluate(()=>st.plan.items.reduce((m,i)=>(m[i.drawer]=(m[i.drawer]||0)+1,m),{}));const name=Object.entries(big).sort((a,b)=>b[1]-a[1])[0][0];await p.click(`.drawer[data-drawer="${name}"]`);
  await p.click('.more button');await p.click('.more button').catch(()=>{});const n=await p.locator('.file').count();
  await p.evaluate(()=>{const l=document.querySelector('.files');l.scrollTop=l.scrollHeight*.7});const at=await p.evaluate(()=>document.querySelector('.files').scrollTop);
  const id=await p.evaluate(()=>{const l=document.querySelector('.files').getBoundingClientRect();return [...document.querySelectorAll('.file input[type=checkbox]')].find(x=>x.getBoundingClientRect().y>l.y+80).value});
  await p.check(`.file input[value="${id}"]`);await p.selectOption('.trayhead select',{label:'既有資料夾 3'});const now=await p.evaluate(()=>document.querySelector('.files').scrollTop);
  ok(n>=240&&Math.abs(now-at)<120,`在第 200 個附近移走一個檔案，清單停在原處 ${Math.round(at)} -> ${Math.round(now)}`);await shot('list')});

await step('抽屜名稱',async()=>{
  await p.click('.drawer.add');await p.fill('.trayhead input.name','旅行');const other=await p.evaluate(()=>[...document.querySelectorAll('.drawer[data-drawer]')].find(x=>x.getAttribute('aria-pressed')==='false').dataset.drawer);await p.click(`.drawer[data-drawer="${other}"]`);
  ok(await p.getAttribute(`.drawer[data-drawer="${other}"]`,'aria-pressed')==='true'&&await p.locator('.drawer[data-drawer="旅行"]').count()===1,'改完名稱直接點別的抽屜，點一次就會打開');
  await p.click('.drawer[data-drawer="旅行"]');await p.focus('.trayhead input.name');await p.evaluate(()=>{const e=new KeyboardEvent('keydown',{key:'Enter',keyCode:229,bubbles:true});document.activeElement.dispatchEvent(e)});ok(await p.evaluate(()=>document.activeElement.classList.contains('name')),'用注音選字按 Enter，游標不會跳走');
  await p.click(`.drawer[data-drawer="${other}"]`);await p.fill('.trayhead input.name','a/b');await p.click('#apply');await p.waitForTimeout(600);ok(await p.isVisible('#v-plan')&&await p.isVisible('#toast'),'名稱不合格時，按「收進抽屜」不會照舊名稱搬下去');
  ok(await p.inputValue('.trayhead input.name')==='a/b','打錯的名稱留著讓人改');await p.click('#toast-x').catch(()=>{});await p.click('.drawer[data-drawer="旅行"]');ok((await p.textContent('#toast-text')).includes('「a/b」不能用，先沿用原本的名稱'),'名稱打錯就去開別的抽屜，會說明換回原本的名稱');await p.click(`.drawer[data-drawer="${other}"]`);await p.fill('.trayhead input.name','帳單');await p.press('.trayhead input.name','Enter');await p.waitForSelector('.drawer[data-drawer="帳單"]');
  await p.focus(`.drawer[data-drawer="旅行"]`);await p.keyboard.press('Enter');ok(await p.evaluate(()=>document.activeElement.dataset.drawer==='旅行'),'用鍵盤開抽屜，焦點留在那一格')});

for(const [w,h] of [[1100,620],[800,600],[390,700]])await step(`${w}×${h}`,async()=>{await p.setViewportSize({width:w,height:h});await p.waitForTimeout(200);
  const wide=()=>p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth);
  ok(await wide(),`${w}×${h} 提案不用左右捲`);await p.locator('#apply').scrollIntoViewIfNeeded();ok(await visible('#apply'),`${w}×${h} 按得到「收進抽屜」`);await shot('plan-'+w);
  if(w>900)ok(await p.evaluate(()=>document.querySelector('.files, #tray .empty').getBoundingClientRect().height>150),`${w}×${h} 檔案清單還有空間`);
  await p.locator('#plan-back').scrollIntoViewIfNeeded();await p.click('#plan-back');ok(await wide(),`${w}×${h} 空間圖不用左右捲`);await p.locator('#do-clean').scrollIntoViewIfNeeded();ok(await visible('#do-clean'),`${w}×${h} 捲得到「找找看」`);await shot('map-'+w);
  await p.locator('#open-settings').scrollIntoViewIfNeeded();await settings();ok(await visible('#d-settings [data-close]')&&await visible('#set button[type=submit]'),`${w}×${h} 設定的關閉和儲存都看得到`);await shot('set-'+w);await p.keyboard.press('Escape');
  await p.locator('#do-plan').scrollIntoViewIfNeeded();await sort();await p.click('#skip',{timeout:3000}).catch(()=>{});await p.waitForSelector('#v-plan:not([hidden])')});
await p.setViewportSize({width:1000,height:480});

await step('很多筆紀錄',async()=>{for(let i=0;i<9;i++){await p.click('#apply');await p.waitForSelector('#v-done:not([hidden])',{timeout:15000});await p.click('#done-undo');await p.waitForFunction(()=>document.querySelector('#done-title').textContent.includes('原位'),null,{timeout:15000});await open();await sort();await p.click('#skip',{timeout:3000}).catch(()=>{});await p.waitForSelector('#v-plan:not([hidden])')}
  await p.click('#open-history');await p.waitForSelector('#d-history[open]');ok(await p.evaluate(()=>{const d=document.querySelector('#d-history');d.scrollTop=9999;return d.scrollTop>0}),'紀錄很多時可以往下捲');ok(await visible('#d-history [data-close]'),'紀錄捲到底也看得到關閉鈕');await shot('history');await p.keyboard.press('Escape')});
await step('更早的紀錄',async()=>{
  // 直接放 35 筆去年的紀錄，最早那筆真的有檔案可以復原
  const J=H+'/data/history',R=await p.evaluate(()=>st.info.home)+(win?'\\':'/')+'Old',S=win?'\\':'/';fs.mkdirSync(H+'/Old/文件',{recursive:true});fs.writeFileSync(H+'/Old/文件/最早.txt','x');
  for(let i=0;i<35;i++){const n=i?`f${i}.txt`:'最早.txt',from=R+S+n,to=R+S+'文件'+S+n;fs.writeFileSync(`${J}/20250101-0000${String(i).padStart(2,'0')}-000.jsonl`,[{op:'head',root:R,kind:'sort',time:'2025-01-01T00:00:00Z'},{op:'mkdir',to:R+S+'文件'},{op:'try',n:1,from,to,size:1},{op:'done',n:1,from,to,size:1}].map(x=>JSON.stringify(x)).join('\n')+'\n')}
  await p.click('#open-history');await p.waitForSelector('#d-history[open]');ok(await p.locator('.his').count()===30&&await p.isVisible('#his-more'),'先列 30 筆，並且可以往前翻');
  await p.route('**/api/history?before=*',r=>r.abort(),{times:1});await p.click('#his-more');await p.waitForFunction(()=>document.querySelector('#his-more').textContent.includes('再按一次'));ok(await p.isEnabled('#his-more'),'讀不到時寫在按鈕上，可以再按');
  await p.focus('#his-more');await p.keyboard.press('Enter');await p.waitForFunction(()=>document.querySelectorAll('.his').length>30);ok(await p.evaluate(()=>document.activeElement===document.querySelectorAll('.his')[30]),'焦點接到新的第一筆');await shot('history-more');
  while(await p.locator('#his-more').count()){const n=await p.locator('.his').count();await p.click('#his-more');await p.waitForFunction(n=>document.querySelectorAll('.his').length>n,n)}
  await p.locator('.his').last().locator('button').click();await p.waitForSelector('#v-done:not([hidden])',{timeout:15000});ok(fs.existsSync(H+'/Old/最早.txt')&&!fs.existsSync(H+'/Old/文件'),'最早的那一筆也能復原')});

await step('程式專案不能當抽屜',async()=>{await p.setViewportSize({width:1360,height:820});await p.fill('#path','~/Downloads');await p.press('#path','Enter');await p.waitForSelector('#do-plan:not([disabled])');await p.waitForFunction(()=>st.map.path.endsWith('Downloads'));await p.uncheck('#use-ai');await sort();await p.click('#skip',{timeout:3000}).catch(()=>{});await p.waitForSelector('#v-plan:not([hidden])');
  await p.locator('#cabinet .drawer:not([data-drawer=""]):not(.add)').first().click();const was=await p.inputValue('.trayhead input.name');await p.fill('.trayhead input.name','My-App');await p.press('.trayhead input.name','Enter');await p.waitForSelector('#toast:not([hidden])');ok((await p.textContent('#toast-text')).includes('不能放東西進去')&&await p.locator('.drawer[data-drawer="my-app"]').count()===0,'抽屜改成程式專案的名稱會被擋');await shot('shut');
  ok(!(await p.locator('.trayhead select option').allTextContents()).includes('my-app'),'移到的清單裡沒有程式專案');await p.fill('.trayhead input.name',was);await p.press('.trayhead input.name','Enter')});
ok(errs.length===0,'沒有程式錯誤 '+errs.join('|'));await b.close()})().catch(e=>{console.error('FAIL',e.message);process.exit(1)});
