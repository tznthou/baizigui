// 跨資料夾彙整：挑資料夾、看提案、搬、復原，以及一路上的岔路。用法：node gather.cjs <網址> <假家目錄> <瀏覽器> <截圖資料夾>
const pw=require('playwright'),fs=require('fs'),path=require('path');const win=process.platform==='win32',eng=process.argv[4]||'chromium',H=process.argv[3],out=process.argv[5]||'.';
const ok=(c,m)=>{console.log((c?'ok   ':'FAIL ')+m);if(!c)process.exitCode=1};
const D=H+'/客戶資料',w=(p,d)=>{fs.mkdirSync(path.dirname(D+'/'+p),{recursive:true});fs.writeFileSync(D+'/'+p,d)};
for(const c of ['甲公司','乙公司','丙工作室']){for(const m of ['09','10','11'])w(`2026/${c}/發票 2026-${m}.pdf`,c+m);w(`2026/${c}/報價單.pdf`,c+'報價');w(`2026/${c}/合約.pdf`,c+'合約')}
w('2025/舊客戶/發票 2025-12.pdf','舊發票');w('2026/甲公司/發票 2025-12 副本.pdf','舊發票');w('2025/甲公司/報價單.pdf','去年的報價');
w('2026/總表.txt','總表');w('待辦.txt','待辦');w('發票/發票 2024.pdf','早就收好的');w('官網/package.json','{}');w('官網/發票範本.pdf','範本');w('.藏起來/發票.pdf','x');
w('深/一/二/三/四/發票 很深.pdf','深');
const ls=()=>{const r=[];const f=(d,p)=>{for(const e of fs.readdirSync(d,{withFileTypes:true}))e.isDirectory()?f(d+'/'+e.name,p+e.name+'/'):r.push(p+e.name)};f(D,'');return r.sort().join('\n')};
(async()=>{const b=await pw[eng].launch(win?{channel:'msedge'}:{});const c=await b.newContext({viewport:{width:1360,height:820}});const p=await c.newPage();p.setDefaultTimeout(8000);
const errs=[];p.on('pageerror',e=>errs.push(e.message));const shot=n=>p.screenshot({path:`${out}/g-${n}.png`});
const step=async(name,f)=>{try{await f()}catch(e){ok(false,name+'：'+e.message.split('\n')[0]);await shot('fail').catch(()=>{})}};
const open=async(x='~/客戶資料')=>{await p.fill('#path',x);await p.press('#path','Enter');await p.waitForFunction(n=>st.map&&!document.querySelector('#v-map').hidden&&st.map.path.endsWith(n),x.split('/').pop())};
const row=n=>p.locator('#tree li',{hasText:n}).first(),box=n=>row(n).locator('input'),deep=async()=>{await p.check('#how-deep');await p.waitForSelector('#scope:not([hidden])')};
// 調整過提案再重新分，會先問要不要留著
const sort=async()=>{await p.click('#do-plan');if(await p.isVisible('#d-again'))await p.click('#d-again [value=again]')};
const plan=async()=>{await sort();await p.waitForFunction(()=>!document.querySelector('#v-plan').hidden||!document.querySelector('#toast').hidden)};
const drawer=n=>p.locator(`.drawer[data-drawer="${n}"]`);
const before=ls();let sent=[];
await p.goto(process.argv[2]);await p.waitForSelector('#places button');
await p.click('#open-settings');await p.click('#s-own summary');await p.selectOption('#s-provider','custom');await p.fill('#s-base','http://127.0.0.1:9911/v1');await p.fill('#s-model','fake-1');await p.uncheck('#s-motion');await p.click('#set button[type=submit]');await p.waitForSelector('#d-settings:not([open])',{state:'attached'});
p.on('request',r=>{if(r.url().endsWith('/api/plan'))sent.push(r.postDataJSON())});

await step('挑範圍',async()=>{await open();ok(await p.isChecked('#how-here')&&await p.isHidden('#scope'),'預設還是只分這一層');
  await deep();await shot('scope');ok(await p.locator('#tree input:checked').count()===0&&await p.isDisabled('#do-plan'),'一開始都沒勾，不能按');
  ok(await row('官網').locator('input').count()===0&&(await row('官網').textContent()).includes('程式專案'),'程式專案不能勾，並說明原因');ok(!(await p.textContent('#tree')).includes('藏起來'),'隱藏資料夾不列出來');
  ok(await p.$$eval('#tree li',l=>l.every(e=>/^(rgba\(0, 0, 0, 0\)|transparent)$/.test(getComputedStyle(e).backgroundColor)&&e.getBoundingClientRect().height<60)),'每一列都是淺底深字，沒有套到別處的樣式');
  await box('2026').check();ok(await box('乙公司').isChecked()&&(await p.textContent('#scope-sum')).includes('17 個'),'勾上層會連底下一起勾 '+await p.textContent('#scope-sum'));
  await box('丙工作室').uncheck();ok(await box('2026').evaluate(e=>e.indeterminate&&!e.checked),'取消其中一個，上層變成部分勾選');await box('2026').click();ok(await box('丙工作室').isChecked(),'點部分勾選的上層會補滿');
  await p.click('#do-plan');ok((await p.textContent('#toast-text')).includes('先寫想把什麼')&&await p.evaluate(()=>document.activeElement.id==='want')&&sent.length===0,'沒寫想收什麼會提醒，不會白問 AI');await p.click('#toast-x')});

await step('挑到一半去別的地方',async()=>{await p.fill('#want','發票放一起，報價單也放一起');await p.click('#open-settings');await p.keyboard.press('Escape');ok(await box('甲公司').first().isVisible()&&await p.inputValue('#want')!=='','開設定再回來，勾好的和寫好的都還在');
  await p.route('**/api/pick',r=>r.fulfill({json:{path:''}}));await p.click('#pick');await p.waitForSelector('#v-map:not([hidden])');ok(await p.isVisible('#scope')&&await box('乙公司').isChecked()&&await p.inputValue('#want')!=='','按選擇資料夾又取消，勾好的和寫好的都還在');await p.unroute('**/api/pick');
  await p.check('#how-here');ok(await p.isVisible('#tiles')&&await p.isHidden('#scope')&&await p.isHidden('#want-row'),'切回只分這一層，畫面恢復');
  await deep();await p.click('#scope-all');ok(await p.locator('#tree input:not(:checked)').count()===0&&(await p.textContent('#scope-all'))==='全部不選','全選');
  await open('~/Downloads');ok(await p.isChecked('#how-here')&&await p.isVisible('#tiles'),'換資料夾就回到只分這一層');await open();
  await p.focus('#how-here');await p.keyboard.press('ArrowDown');await p.waitForSelector('#scope:not([hidden])');ok(await p.evaluate(()=>document.activeElement.id==='how-deep'),'只用鍵盤也能切換，焦點留在原處')});

await step('看提案',async()=>{for(const n of ['2025','2026','深'])await box(n).check();ok((await p.textContent('#peek-who')).includes('資料夾名稱會送給'),'說明資料夾名稱會送出去');await plan();await p.waitForSelector('#v-plan:not([hidden])');await shot('plan');
  const s=sent.at(-1);ok(s.picks.length>0&&!JSON.stringify(s.picks).includes('官網'),'只送出勾選的範圍');
  ok((await drawer('發票').textContent()).includes('11 個')&&(await drawer('發票').textContent()).includes('來自 5 個資料夾'),'不同資料夾的發票收到同一格 '+await drawer('發票').textContent());
  ok((await drawer('待清理').textContent()).includes('1 個')&&(await drawer('待清理').textContent()).includes('複本'),'內容相同的另外放');
  await drawer('發票').click();ok(await p.locator('.src').count()===5&&(await p.locator('.src').first().textContent()).includes('2025／舊客戶'),'照原本的資料夾分段');
  const names=await p.$$eval('.newname',e=>e.map(x=>x.value));ok(names.length===9&&names.includes('發票 2026-09（甲公司）')&&names.includes('發票 2026-09（乙公司）'),'同名的加上原資料夾名稱');
  await drawer('報價單').click();const q=await p.$$eval('.newname',e=>e.map(x=>x.value));ok(q.includes('報價單（2025 甲公司）')&&q.includes('報價單（2026 甲公司）')&&q.includes('報價單（乙公司）'),'資料夾也同名時再加上一層 '+q)});

await step('改提案',async()=>{await p.locator('.file').first().locator('.idea button').first().click();ok(await p.locator('.newname').count()===3&&await p.locator('.slip').count()===1,'可以用回原檔名，也可以反悔');await p.locator('.slip + button').click();ok(await p.locator('.newname').count()===4,'反悔後又加上名稱');
  await drawer('發票').click();await p.locator('.src',{hasText:'乙公司'}).locator('button').click();ok(await p.locator('.src',{hasText:'乙公司'}).count()===0&&(await drawer('發票').textContent()).includes('8 個'),'整個資料夾的不收');
  await p.locator('.file',{hasText:'2025-12'}).locator('.pic').dragTo(drawer(''));ok((await drawer('發票').textContent()).includes('7 個'),'拖回留在原地');
  await p.fill('.newname >> nth=0','a/b');await p.click('#apply');await p.waitForTimeout(300);ok(await p.isVisible('#v-plan'),'檔名不合格不會搬');await p.click('#toast-x').catch(()=>{});await p.fill('.newname >> nth=0','丙的發票');await p.press('.newname >> nth=0','Enter');
  await p.click('#plan-back');ok(await p.isVisible('#scope')&&await box('甲公司').isChecked(),'回去改範圍，勾好的還在');await sort();await p.waitForSelector('#v-plan:not([hidden])')});

for(const [x,y] of [[1100,620],[800,600],[390,700]])await step(`${x}×${y}`,async()=>{await p.setViewportSize({width:x,height:y});await p.waitForTimeout(200);const wide=()=>p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth);ok(await wide(),`${x}×${y} 提案不用左右捲`);await shot('plan-'+x);await p.click('#plan-back');ok(await wide(),`${x}×${y} 挑範圍不用左右捲`);await p.locator('#do-plan').scrollIntoViewIfNeeded();await shot('scope-'+x);ok(await p.evaluate(()=>document.querySelector('#tree').getBoundingClientRect().height>120),`${x}×${y} 清單還有空間`);await sort();await p.waitForSelector('#v-plan:not([hidden])')});
await p.setViewportSize({width:1360,height:820});

await step('搬和復原',async()=>{await p.click('#apply');await p.waitForSelector('#v-done:not([hidden])');await shot('done');const a=ls().split('\n');ok(await p.locator('#done-fail li').count()===0,'全部搬成功 '+await p.textContent('#done-fail'));
  ok(a.includes('發票/發票 2026-09（甲公司）.pdf')&&a.includes('發票/發票 很深.pdf')&&a.includes('報價單/報價單（2025 甲公司）.pdf')&&a.includes('待清理/發票 2025-12 副本.pdf')&&a.includes('發票/發票 2025-12.pdf'),'檔案真的收在一起');
  ok(a.includes('官網/發票範本.pdf')&&a.includes('2026/乙公司/合約.pdf')&&a.includes('發票/發票 2024.pdf')&&a.includes('待辦.txt'),'沒勾的、沒提到的都沒動');ok(a.length===before.split('\n').length,'檔案一個都沒少');
  await p.click('#done-undo');await p.waitForFunction(()=>document.querySelector('#done-title').textContent.includes('原位'));ok(ls()===before,'復原後和一開始完全一樣');
  await p.click('#done-map');await p.waitForSelector('#v-map:not([hidden])');ok(await p.isChecked('#how-here'),'搬完重新看時，範圍要重挑');await p.click('#open-history');await p.waitForSelector('.his');ok((await p.textContent('#his')).includes('跨資料夾彙整'),'紀錄寫得出是哪一種');await p.keyboard.press('Escape')});

await step('已經收好的、找不到的、AI 失敗',async()=>{await deep();await p.locator('#tree li',{hasText:/^發票/}).locator('input').check();await plan();ok((await p.textContent('#toast-text')).includes('沒有找到需要搬的')&&await p.isVisible('#scope'),'已經在抽屜裡的不用搬，留在挑範圍的畫面');await p.click('#toast-x');
  await p.route('**/api/plan',r=>r.fulfill({status:502,contentType:'application/json',body:'{"error":"AI 服務連不上"}'}));await box('2026').check();await plan();ok((await p.textContent('#toast-text')).includes('連不上')&&await box('乙公司').isChecked(),'AI 失敗會說原因，勾好的還在');await p.unroute('**/api/plan')});
ok(errs.length===0,'沒有程式錯誤 '+errs.join('|'));await b.close()})().catch(e=>{console.error('FAIL',e.message);process.exit(1)});
