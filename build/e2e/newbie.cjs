// 第一次用的人會走的路：一步一步設定 AI、AI 沒設好或失敗、調整過的提案要接得回去。用法：node newbie.cjs <網址> <假家目錄> <瀏覽器> <截圖資料夾>
const pw=require('playwright'),fs=require('fs');const win=process.platform==='win32',eng=process.argv[4]||'chromium',H=process.argv[3],out=process.argv[5]||'.';
const ok=(c,m)=>{console.log((c?'ok   ':'FAIL ')+m);if(!c)process.exitCode=1};
const D=H+'/Mix',AI='http://127.0.0.1:9911';fs.mkdirSync(D,{recursive:true});
for(let i=0;i<150;i++){fs.writeFileSync(`${D}/a發票 ${i}.pdf`,'x'+i);fs.writeFileSync(`${D}/b設計 ${i}.txt`,'y'+i)}
for(const c of ['甲','乙']){fs.mkdirSync(`${H}/客戶/${c}`,{recursive:true});fs.writeFileSync(`${H}/客戶/${c}/發票.pdf`,c);fs.writeFileSync(`${H}/客戶/${c}/報價單.pdf`,c+'價')}
const ls=()=>{const r=[];const w=(d,p)=>{for(const e of fs.readdirSync(d,{withFileTypes:true}))e.isDirectory()?w(d+'/'+e.name,p+e.name+'/'):r.push(p+e.name)};w(D,'');return r.sort().join('\n')};
(async()=>{const b=await pw[eng].launch(win?{channel:'msedge'}:{});const c=await b.newContext({viewport:{width:1360,height:820}});let p=await c.newPage();
const errs=[],sent=[],watch=p=>{p.setDefaultTimeout(8000);p.on('pageerror',e=>errs.push(e.message));p.on('request',r=>{if(r.url().endsWith('/api/plan'))sent.push(r.postDataJSON())})};watch(p);
const step=async(name,f)=>{if(process.env.ONLY&&!name.includes(process.env.ONLY))return;try{await f()}catch(e){ok(false,name+'：'+e.message.split('\n')[0]);await shot('fail').catch(()=>{});await p.evaluate(()=>document.querySelectorAll('dialog[open]').forEach(d=>d.close())).catch(()=>{})}};
const shot=n=>p.screenshot({path:`${out}/n-${n}.png`}),text=s=>p.textContent(s),msg=t=>p.waitForFunction(t=>document.querySelector('#w-msg').textContent.includes(t),t);
const open=async n=>{await p.fill('#path','~/'+n);await p.press('#path','Enter');await p.waitForFunction(n=>st.view==='map'&&st.map.path.endsWith(n),n)};
const plan=async()=>{await p.click('#do-plan');if(await p.isVisible('#d-again'))await p.click('#d-again [value=again]');await p.waitForSelector('#v-plan:not([hidden])',{timeout:20000})};
const drawer=n=>p.locator(`.drawer[data-drawer="${n}"]`),many=async n=>parseInt((await drawer(n).locator('.num').textContent()).replace(/,/g,''));
// 換成假服務的網址。走的是同一個儲存設定的入口，只是畫面上不會有人這樣填
const point=(who,path,model='',key='')=>p.evaluate(async([who,baseURL,model,key])=>{const s=st.info.settings;st.info.settings=await api('settings',{provider:who,baseURL,model,key,useAI:false,still:true,peekOut:false,peekModel:'',others:[]});syncAI(s)},[who,AI+path,model,key]);
const settled=()=>p.waitForFunction(()=>!saving&&!unsaved);
await p.goto(process.argv[2]);await p.waitForSelector('#places button');

await step('還沒設定 AI',async()=>{await p.evaluate(async()=>{const s=st.info.settings;st.info.settings=await api('settings',{provider:'anthropic',useAI:false,still:true,others:[]});syncAI(s)});
  await p.click('#open-settings');ok((await text('#s-state')).includes('還沒設定好')&&await p.isHidden('#s-provider')&&await p.isVisible('#s-guide'),'設定裡先看到一步一步，不是一整排欄位');await shot('set');await p.keyboard.press('Escape');
  await open('Mix');ok((await text('#ai-name'))==='還沒設定'&&await p.isHidden('#ai-need'),'沒勾 AI 時不吵人，但看得出還沒設定');await p.check('#use-ai');ok(await p.isVisible('#ai-need')&&(await text('#ai-need-text')).includes('還沒有填 API 金鑰'),'一勾就說 AI 還不能用');await shot('need');
  await p.click('#do-plan');ok(await p.isVisible('#d-ai')&&sent.length===0&&await p.isHidden('#v-busy'),'硬按也不會偷偷用內建規則分');await p.click('#w-skip');ok(!await p.isChecked('#use-ai')&&await p.isHidden('#ai-need')&&await p.evaluate(()=>document.activeElement.id==='do-plan'),'可以選先不用 AI');
  await plan();ok((await text('#plan-sub')).includes('沒有請 AI')&&await p.isHidden('#plan-ai')&&sent.at(-1).useAI===false,'提案寫明是內建規則分的');await p.click('#plan-back');
  await open('客戶');await p.check('#how-deep');await p.waitForSelector('#scope:not([hidden])');ok((await text('#ai-need-text')).includes('要先設定'),'彙整一定要 AI，也先說');await p.click('#scope-all');await p.fill('#want','發票');await p.click('#do-plan');ok(await p.isVisible('#d-ai')&&await p.isHidden('#w-skip'),'彙整沒有「先不用 AI」可以選');await p.keyboard.press('Escape')});

await step('一步一步設定',async()=>{await point('openai','/gpt/v1');await point('gemini','/slow/v1');await point('ollama','/none/v1');await point('anthropic','');
  await p.click('#open-settings');await p.click('#s-guide');ok(await p.isHidden('#d-settings')&&await p.locator('#w-list input').count()===5,'從設定進得來');await shot('w1');
  // 只用鍵盤：方向鍵選、Enter 往下
  await p.keyboard.press('ArrowDown');await p.keyboard.press('Enter');ok((await text('#w2-title')).includes('OpenAI')&&await p.evaluate(()=>document.activeElement.id==='w-key'),'只用鍵盤也能走，游標在金鑰欄位');await shot('w2');
  const a=p.locator('#w-link');ok((await a.getAttribute('href')).startsWith('https://platform.openai.com/')&&await a.getAttribute('target')==='_blank'&&(await a.getAttribute('rel')).includes('noopener'),'金鑰頁面開在新分頁');
  await p.keyboard.press('Enter');await msg('還沒有填 API 金鑰');ok(await p.getAttribute('#w-msg','class')==='bad','沒貼金鑰會說');
  await p.fill('#w-key','bad');ok(await text('#w-msg')==='','一改就清掉舊的訊息');await p.keyboard.press('Enter');await msg('不接受這組金鑰');ok(await p.isVisible('#w2'),'金鑰不對，留在這一步');
  await p.click('#w-back');await p.check('#w-list input[value=gemini]');await p.click('#w-next');ok(await p.inputValue('#w-key')==='','換服務不會把金鑰帶到別家');
  // 慢的服務回來之前就回上一步
  await p.fill('#w-key','sk-g');await p.click('#w-next');await msg('連線中');ok(await p.isDisabled('#w-next'),'連線中不能重複按');await p.click('#w-back');await p.waitForTimeout(1900);ok(await p.isVisible('#w1')&&await text('#w-msg')===''&&await p.isEnabled('#w-next'),'回上一步後，晚到的回覆不會把畫面搶走');
  await p.check('#w-list input[value=openai]');await p.click('#w-next');await p.fill('#w-key',' sk-good ');await p.click('#w-next');await p.waitForSelector('#w3:not([hidden])');await shot('w3');
  ok(await p.inputValue('#w-model')==='gpt-6-luna'&&await p.locator('#w-model option').count()===6,'先幫忙選好便宜又新的型號 '+await p.inputValue('#w-model'));
  ok(await p.evaluate(()=>st.info.settings.provider)==='anthropic','還沒試成功之前不存');
  await p.click('#w-next');await p.waitForSelector('#d-ai:not([open])',{state:'attached'});ok((await text('#toast-text')).includes('OpenAI')&&await p.getAttribute('#toast','class')==='good','好了會說');
  ok(await p.evaluate(()=>{const s=st.info.settings;return s.provider==='openai'&&s.useAI&&s.profiles.openai.hasKey&&s.profiles.openai.model==='gpt-6-luna'&&s.still&&!s.peekTo&&$('use-ai').checked&&$('w-key').value===''&&!JSON.stringify(s).includes('sk-good')}),'存好、預設請 AI，金鑰不留在畫面上');
  await p.click('#open-settings');ok((await text('#s-state')).includes('gpt-6-luna')&&await p.inputValue('#s-provider')==='openai'&&await p.isVisible('#s-provider'),'設定好的人打開設定，看得到現在用哪個');await p.keyboard.press('Escape')});

await step('設定失敗、改到一半離開',async()=>{await point('deepseek','/broke/v1');await point('openai','/gpt/v1','gpt-6-luna');
  const go=async(who,key)=>{await p.click('#open-settings');await p.click('#s-guide');await p.check(`#w-list input[value=${who}]`);await p.click('#w-next');if(key)await p.fill('#w-key',key);await p.click('#w-next')};
  await go('deepseek','sk-d');await p.waitForSelector('#w3:not([hidden])');await p.selectOption('#w-model','fake-1');await p.click('#w-next');await msg('額度用完');ok(await p.evaluate(()=>st.info.settings.provider)==='openai','沒有額度就說出來，也不會存');
  await p.keyboard.press('Escape');await p.click('#open-settings');await p.click('#s-guide');ok(await p.isChecked('#w-list input[value=openai]')&&await p.evaluate(()=>$('w-key').value==='')&&await p.isVisible('#w1'),'關掉再打開，從頭開始，不留金鑰');await p.keyboard.press('Escape');
  await go('ollama');await msg('還沒有型號');ok(await p.isHidden('#w-key-row')&&(await p.getAttribute('#w-link','href'))==='https://ollama.com/download','Ollama 不用金鑰，沒型號時會說');await shot('ollama');await p.keyboard.press('Escape');
  await point('ollama','/v1','fake-2');await point('openai','/gpt/v1','gpt-6-luna');await go('ollama');await p.waitForSelector('#w3:not([hidden])');ok((await text('#w-model-hint')).includes('cloud'),'提醒雲端型號會傳出去');await p.click('#w-next');await p.waitForSelector('#d-ai:not([open])',{state:'attached'});ok(await p.evaluate(()=>st.info.settings.peekModel==='fake-2'&&!st.info.settings.peekTo),'選 Ollama 就順便拿來看內容，只留在本機');
  await p.evaluate(async()=>{await api('settings',{provider:'ollama',baseURL:'http://127.0.0.1:1/v1',model:'',still:true,others:[]}).then(s=>{st.info.settings=s})});await go('ollama');await msg('連不上 Ollama');ok(true,'Ollama 沒開會說');await p.click('#w-back');await p.click('#w-own');ok(await p.isVisible('#d-settings')&&await p.inputValue('#s-provider')==='custom','用別的服務就帶去自己填');await p.keyboard.press('Escape');
  for(const [w,h] of [[1000,480],[390,700]]){await p.setViewportSize({width:w,height:h});await p.click('#open-settings');await p.click('#s-guide');ok(await p.evaluate(()=>{const v=s=>{const e=document.querySelector(s),r=e.getBoundingClientRect(),t=document.elementFromPoint(r.x+r.width/2,r.y+r.height/2);return e.contains(t)};return v('#w-next')&&v('#d-ai [data-close]')&&$('d-ai').scrollWidth<=$('d-ai').clientWidth}),`${w}×${h} 看得到下一步和關閉`);await shot('w1-'+w);await p.keyboard.press('Escape')}
  await p.setViewportSize({width:1360,height:820})});

await step('AI 失敗',async()=>{await point('openai','/broke/v1','gpt-6-luna','sk-x');await open('Mix');await p.check('#use-ai');await plan();
  ok(await p.isVisible('#plan-ai')&&(await text('#plan-ai')).includes('這次不是 AI 分的')&&(await text('#plan-ai')).includes('額度用完'),'AI 失敗時大聲說，並寫原因');ok(!(await text('#plan-sub')).includes('OpenAI'),'不會掛 AI 的名字');await shot('failed');
  await p.click('#plan-ai-set');ok(await p.isVisible('#d-ai'),'可以直接去設定');await p.keyboard.press('Escape');ok(await p.isVisible('#v-plan'),'看完設定，提案還在');
  await point('openai','/half/v1','gpt-6-luna','sk-x');await p.click('#plan-ai-again');await p.waitForFunction(()=>st.view==='plan'&&document.querySelector('#plan-ai-head').textContent.includes('只判斷了 200 個'));ok((await text('#plan-ai-why')).includes('另外 100 個是內建規則'),'分到一半失敗，寫清楚各分了幾個');await shot('half');
  await point('openai','/v1','gpt-6-luna','sk-x');await p.click('#plan-ai-again');await p.waitForFunction(()=>st.view==='plan'&&document.querySelector('#plan-ai').hidden);ok((await text('#plan-sub')).includes('OpenAI 分的'),'再試一次成功，提醒就收掉');await p.click('#plan-back')});

await step('提案還在',async()=>{await point('openai','/v1','gpt-6-luna','sk-x');await open('Mix');await p.check('#use-ai');await plan();
  await drawer('設計課').click();for(let i=0;i<3;i++)await p.locator('.file input[type=checkbox]').nth(i).check();await p.selectOption('.trayhead select',{label:'帳務'});ok(await many('帳務')===153,'先調整 3 個');
  await p.click('#plan-back');ok((await text('#resume-text')).includes('「Mix」')&&(await text('#resume-text')).includes('調整過 3 個'),'回空間圖，看得到還有一份沒收 '+await text('#resume-text'));await shot('resume');
  await open('客戶');ok(await p.isVisible('#resume'),'換了資料夾也還在');await p.click('#resume-go');ok(await many('帳務')===153,'回去後調整還在');await p.click('#plan-back');await p.waitForFunction(()=>st.view==='map'&&st.map.path.endsWith('Mix'));ok(true,'再按回空間圖，回到提案的那個資料夾');
  await p.click('#do-plan');ok(await p.isVisible('#d-again')&&(await text('#again-text')).includes('3 個'),'要重新分之前先問');await shot('again');const n=sent.length;await p.click('#d-again [value=back]');await p.waitForSelector('#v-plan:not([hidden])');ok(sent.length===n&&await many('帳務')===153,'選回去，就不會重新分');
  // 名稱打到一半、還沒按 Enter 就重新整理
  await drawer('帳務').click();await p.fill('.trayhead input.name','2026 帳務');await p.reload();await p.waitForSelector('#v-plan:not([hidden])');ok(await many('2026 帳務')===153&&(await text('#plan-sub')).includes('OpenAI 分的'),'重新整理後直接接回來，打到一半的名稱也在');
  await p.click('.drawer.add');await p.press('.trayhead input.name','Enter');await settled();const url=await p.evaluate(async()=>(await api('launch',{})).url);await p.close();p=await c.newPage();watch(p);await p.goto(url);await p.waitForSelector('#v-plan:not([hidden])');ok(await many('2026 帳務')===153&&await drawer('新抽屜').count()===1,'關掉分頁再打開 App，也接得回來');
  await p.click('#plan-back');await p.waitForSelector('#resume:not([hidden])');await settled();await p.reload();await p.waitForSelector('#resume:not([hidden])');ok(await p.isVisible('#v-map'),'離開提案後才重新整理，就停在空間圖');await p.click('#resume-go');
  const before=ls();await p.click('#apply');await p.waitForSelector('#v-done:not([hidden])',{timeout:20000});ok(fs.readdirSync(D+'/2026 帳務').length===153&&fs.readdirSync(D+'/設計課').length===147,'接回來的提案照調整後的樣子收');await p.click('#done-map');await p.waitForSelector('.tile');ok(await p.isHidden('#resume'),'收完就不再提醒');await p.reload();await p.waitForSelector('#places button');await p.waitForTimeout(300);ok(await p.isVisible('#v-home')&&await p.isHidden('#resume'),'收完的提案重新整理也不會跑回來');
  await p.click('#open-history');await p.locator('.his button').first().click();await p.waitForSelector('#v-done:not([hidden])',{timeout:20000});ok(ls()===before,'復原後和原本一樣')});

await step('丟掉、兩個分頁',async()=>{await open('Mix');await p.check('#use-ai');await plan();await p.click('#plan-back');await p.click('#resume-drop');ok(await p.isHidden('#resume'),'不要了可以丟掉');await p.reload();await p.waitForSelector('#places button');await p.waitForTimeout(300);ok(await p.isVisible('#v-home'),'丟掉的不會再出現');
  await open('Mix');await plan();const url=await p.evaluate(async()=>(await api('launch',{})).url),old=p;p=await c.newPage();watch(p);await p.goto(url);await p.waitForSelector('#v-plan:not([hidden])');await p.click('#plan-back');await p.waitForFunction(()=>st.view==='map');await plan();await settled();
  await old.bringToFront();await old.locator('.drawer[aria-pressed=false]').first().click();await old.waitForSelector('#toast:not([hidden])');ok((await old.textContent('#toast-text')).includes('換掉'),'另一個分頁換了新的，舊的這份會說不能收');await old.click('#plan-back');ok(await old.isHidden('#resume'),'過期的不再提醒');await old.close();ok(await p.evaluate(async()=>(await api('draft')).plan.id===st.plan.id),'舊分頁蓋不掉新的那份');await p.click('#plan-back');await p.click('#resume-drop')});

await step('彙整到一半重新整理',async()=>{await open('客戶');await p.check('#how-deep');await p.waitForSelector('#scope:not([hidden])');await p.locator('#tree li',{hasText:'甲'}).locator('input').check();await p.fill('#want','發票放一起');await plan();await settled();await p.reload();await p.waitForSelector('#v-plan:not([hidden])');ok((await text('#plan-title')).includes('1 個檔案'),'彙整的提案也接得回來');
  await p.click('#plan-back');await p.waitForSelector('#scope:not([hidden])');ok(await p.locator('#tree li',{hasText:'甲'}).locator('input').isChecked()&&!await p.locator('#tree li',{hasText:'乙'}).locator('input').isChecked()&&await p.inputValue('#want')==='發票放一起','回去改範圍，勾的和寫的都在')});
for(const [w,h] of [[800,600],[390,700]])await step(`${w}×${h}`,async()=>{await p.setViewportSize({width:w,height:h});await p.waitForTimeout(200);ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)&&await p.isVisible('#resume'),`${w}×${h} 提醒列不會撐破畫面`);await shot('resume-'+w)});
ok(errs.length===0,'沒有程式錯誤 '+errs.join('|'));await b.close()})().catch(e=>{console.error('FAIL',e.message);process.exit(1)});
