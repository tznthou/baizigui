// 量「點下去到畫面出來」要多久，包含瀏覽器畫圖。
// 每一頁都等首頁畫出來再過一秒才點，像人在用一樣；太早點會把瀏覽器啟動的時間也算進來。
// 用法：node speed.cjs <瀏覽器> <名稱=網址>…，家目錄要先用 bench.py 建好測試檔案。
const pw=require('playwright');
const [,,engine,...apps]=process.argv,places=['Documents','Pictures','Downloads'];
const median=a=>a.sort((x,y)=>x-y)[a.length>>1];
(async()=>{
  const b=await pw[engine].launch(process.platform==='win32'?{channel:'msedge'}:{}),pages=[];
  for(const a of apps){const i=a.indexOf('='),p=await b.newPage({viewport:{width:1280,height:800}});await p.goto(a.slice(i+1));await p.waitForSelector('#places button');
    await p.evaluate(()=>new Promise(f=>requestAnimationFrame(()=>requestAnimationFrame(f))));await p.waitForTimeout(1000);pages.push({name:a.slice(0,i),p,first:{},back:{}})}
  const go=({p},n)=>p.evaluate(n=>new Promise((done,no)=>{const t=performance.now(),end=t+60000;document.querySelector(`#places button[data-path$="${n}"]`).click();
    const look=()=>{const now=performance.now();if(now>end)return no(new Error('等不到 '+n));
      if(st.map&&st.map.path.endsWith(n)&&!document.querySelector('#v-map').hidden)return requestAnimationFrame(()=>done(performance.now()-t));requestAnimationFrame(look)};requestAnimationFrame(look)}),n);
  for(const x of pages)for(const n of places)x.first[n]=await go(x,n);
  for(let r=0;r<7;r++)for(const n of places)for(const x of pages){(x.back[n]||=[]).push(await go(x,n));await x.p.waitForFunction(()=>!st.stale);await x.p.waitForTimeout(150)}
  for(const n of places)console.log(`${n}　`+pages.map(x=>`${x.name}：第一次 ${x.first[n].toFixed(0)} ms、切回來 ${median(x.back[n]).toFixed(0)} ms`).join('；'));
  await b.close();
})().catch(e=>{console.error(e);process.exit(1)});
