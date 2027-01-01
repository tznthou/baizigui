'use strict';
const $ = (id) => document.getElementById(id);
const KINDS = { image: '圖片與設計', media: '影片與音訊', document: '文件', archive: '壓縮與安裝', code: '程式與設定', other: '其他' };
const PROVIDER = { anthropic: 'Claude', openai: 'OpenAI', gemini: 'Gemini', deepseek: 'DeepSeek', ollama: 'Ollama', custom: '自訂服務' };
const VIEWS = ['home', 'busy', 'map', 'plan', 'done'];

const st = { info: null, root: '', map: null, plan: null, open: null, picked: new Set(), extra: [], batch: null, abort: null, view: 'home', back: 'home', swap: null, yielding: false, scope: null, notes: [], at: '', dead: false };

/* ---------- 通行碼 ---------- */
// 放在這個分頁自己的 sessionStorage，不用 cookie：cookie 會一起送給 127.0.0.1 上其他連接埠的網站。
let token = sessionStorage.getItem('token') || '';
async function redeem() {
  const code = new URLSearchParams(location.hash.slice(1)).get('c');
  if (!code) return;
  history.replaceState(null, '', '/');
  const r = await fetch('/api/enter', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ code }) });
  if (r.ok) { token = (await r.json()).token; sessionStorage.setItem('token', token); }
}

/* ---------- 小工具 ---------- */
const onMac = () => st.info.os === 'darwin';
const onWin = () => st.info.os === 'windows';
const finder = () => (onWin() ? '檔案總管' : ' Finder ');
const join = (dir, name) => (dir.endsWith(st.info.sep) ? dir : dir + st.info.sep) + name;
// 檔名裡的方向控制字元會讓 gpj.exe 看起來像 exe.jpg，換行也會把版面弄亂；顯示時換成看得見的記號。
const vis = (s) => s.replace(/[\u0000-\u001f\u007f-\u009f\u202a-\u202e\u2066-\u2069]/g, '\u2327');
function el(tag, props, ...kids) {
  const n = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (k === 'class') n.className = v;
    else if (k === 'style') n.style.cssText = v; // CSP 擋 style 屬性，走 CSSOM
    else if (k.startsWith('on')) n.addEventListener(k.slice(2), v);
    else if (k in n && typeof v !== 'string') n[k] = v;
    else n.setAttribute(k, k === 'title' || k === 'aria-label' ? vis(v) : v);
  }
  n.append(...kids.filter((x) => x !== null && x !== undefined).map((x) => (typeof x === 'string' ? vis(x) : x)));
  return n;
}
function size(b) {
  if (b < 1000) return b + ' B';
  const u = ['KB', 'MB', 'GB', 'TB'];
  let i = -1;
  do { b /= 1000; i++; } while (b >= 999.5 && i < 3);
  return (b < 10 ? b.toFixed(1) : Math.round(b)) + ' ' + u[i];
}
const num = (n) => n.toLocaleString('zh-TW');
function toast(msg, good = false) { $('toast-text').textContent = vis(msg); $('toast').className = good ? 'good' : ''; $('toast').hidden = false; }
const done = (msg) => toast(msg, true);
// 用注音這類輸入法時，Enter 是在選字。Safari 選完字才送 Enter，要靠 229 分辨。
const isEnter = (e) => e.key === 'Enter' && !e.isComposing && e.keyCode !== 229;
$('toast-x').onclick = () => { $('toast').hidden = true; };

async function api(path, body, signal, job = '') {
  let r;
  try {
    r = await fetch('/api/' + path, body === undefined ? { signal, headers: { 'X-Baizi-Token': token } } : {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Baizi-Token': token, 'X-Baizi-Job': job }, body: JSON.stringify(body), signal,
    });
  } catch (e) {
    if (e.name === 'AbortError') throw e;
    throw new Error('百子櫃已經結束了，請重新打開 App。');
  }
  if (r.status === 401) throw new Error('連線已經失效，請重新打開 App。');
  const data = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error(data.error || '出了點問題，請再試一次'), { status: r.status });
  return data;
}

function show(v) {
  st.view = v;
  for (const x of VIEWS) $('v-' + x).hidden = x !== v;
  if (v === 'map') { drawTiles(); refresh(); }
  drawResume(); drawNewer();
  if (v === 'home') drawHome();
  if (v !== 'busy' && v !== 'done') saveDraft(); // 連在哪個畫面也記，重新整理後才回得到原處
}

/* 長工作：顯示進度、可取消，失敗就回到原本的畫面。
   flow 有值時同時播放檔案流動的動畫，工作做完會等它播完；隨時可以略過。 */
let jobs = 0;
function busy(on, swap) {
  $('open-history').disabled = on;
  for (const b of [$('pick'), $('go').querySelector('button'), ...$('places').children]) b.disabled = on && !swap;
}
// 還在讀資料夾時又選了別的：停掉手上這個，換成新的。其他工作不能中途換，回傳 false。
async function takeOver() {
  if (!st.abort) return true;
  if (!st.swap) return false;
  st.yielding = true;
  st.abort.abort();
  await st.swap;
  return true;
}
async function work(text, fn, { cancel = true, flow = null, calm = false, swap = false, sub = '' } = {}) {
  if (st.abort) return null;
  stopRefresh();
  // 還停在等待畫面，表示是從上一件換過來的，要回去的地方不變
  const back = st.back = st.view === 'busy' ? st.back : st.view;
  let over;
  st.swap = swap ? new Promise((f) => { over = f; }) : null;
  st.yielding = false;
  const job = `${Date.now()}-${++jobs}`;
  $('toast').hidden = true;
  $('busy-text').textContent = text;
  $('busy-sub').textContent = sub;
  $('cancel').hidden = !cancel;
  $('skip').hidden = true;
  $('enough').hidden = true;
  $('enough').disabled = false;
  $('enough').onclick = () => { $('enough').disabled = true; api('enough', { job }).catch(() => {}); };
  $('pulls').hidden = !!flow;
  $('flow-now').hidden = !flow;
  st.abort = new AbortController();
  // 很快就做完的，不要閃一下等待畫面
  const cover = () => { busy(true, swap); show('busy'); };
  const soon = calm ? setTimeout(cover, 150) : cover();
  if (flow) Flow.open({ ...flow, still: st.info.settings.still });
  let seen = 0, asking = null, first = null;
  // 用實際的速度估還要多久；看得太少時不準，先不說
  const left = (a, b) => {
    if (!first && a) first = { a, t: Date.now() };
    if (!first || a - first.a < 3) return '';
    const s = ((Date.now() - first.t) / (a - first.a) / 1000) * (b - a);
    return s > 90 ? `，大約還要 ${num(Math.round(s / 60))} 分鐘` : s > 10 ? '，剩不到 2 分鐘' : '';
  };
  const ask = async () => {
    try {
      const p = await api(`progress?job=${job}&after=${seen}`);
      const reading = p.phase === 'read' && !p.done;
      $('enough').hidden = !reading || !p.a;
      if (reading) {
        $('busy-text').textContent = '正在看檔案內容';
        $('busy-sub').textContent = `看過 ${num(p.a)} / ${num(p.b)} 個${left(p.a, p.b)}`;
        $('flow-now').textContent = p.now ? vis(`正在看「${p.now}」`) : '';
      } else if (p.phase === 'plan' && $('busy-text').textContent !== text) { $('busy-text').textContent = text; $('flow-now').textContent = ''; }
      if (p.phase === 'plan' && p.b > 0) $('busy-sub').textContent = `AI 已判斷 ${num(p.a)} / ${num(p.b)} 個檔案`;
      else if (p.phase === 'scan' && p.a) $('busy-sub').textContent = `${num(p.a)} 個檔案，${size(p.b)}`;
      else if (p.phase === 'clean' && p.a) $('busy-sub').textContent = `看過 ${num(p.a)} 個檔案，比對了 ${size(p.b)}`;
      if (flow && p.flow) {
        if (p.kinds) Flow.pile(p.kinds);
        seen += p.flow.length;
        Flow.add(p.flow);
      }
    } catch { /* 進度讀不到不影響工作 */ }
  };
  // 上一次還沒問完就不問，免得同一批檔案收到兩次
  const timer = setInterval(() => { asking = asking || ask().finally(() => { asking = null; }); }, flow ? 200 : 500);
  try {
    const r = await fn(st.abort.signal, job);
    if (flow) {
      clearInterval(timer);
      $('cancel').hidden = true;
      $('enough').hidden = true;
      await asking;
      await ask();
      $('skip').hidden = false;
      await Flow.finish();
    }
    return r;
  } catch (e) {
    clearTimeout(soon);
    if (!st.yielding) show(back);
    if (e.name !== 'AbortError') toast(e.message);
    return null;
  } finally {
    clearTimeout(soon);
    clearInterval(timer);
    if (flow) Flow.close();
    st.abort = st.swap = null;
    busy(false);
    over?.();
    if (st.view === 'map') refresh();
  }
}
$('skip').onclick = () => Flow.skip();
$('cancel').onclick = () => { if (st.abort) st.abort.abort(); else { turn++; show(st.back); } };

/* ---------- 空間圖 ---------- */
let turn = 0;
async function openFolder(path) {
  const mine = ++turn;
  if (!await takeOver() || mine !== turn) return;
  stopRefresh();
  // 看過的先拿上次的結果來顯示，再到背景更新
  let m = await api('map?cached=1&path=' + encodeURIComponent(path)).catch(() => null);
  if (mine !== turn || st.abort) return;
  const name = path.trim().split(st.info.sep).filter(Boolean).pop() || path;
  if (!m || !m.tiles) m = await work(`正在看「${vis(name)}」`, (s, job) => api('scan', { path }, s, job), { calm: true, swap: true });
  if (!m || mine !== turn) return;
  st.root = m.path; st.stale = !!m.stale;
  st.map = m; endFind(); // 重新打開就從頭看，不留著搬檔前的結果
  setMap(m);
  show('map');
}
// 用系統的選擇視窗挑，不用知道路徑怎麼寫
async function chooseFolder() {
  const mine = ++turn, from = document.activeElement;
  if (!await takeOver() || mine !== turn) return;
  const r = await work('在跳出來的視窗裡選一個資料夾', async (s, job) => {
    const a = await api('pick', { path: st.map ? st.map.path : '' }, s, job);
    if (a.error) throw new Error(a.error);
    return a;
  }, { sub: '沒看到的話，它可能被別的視窗蓋住了。' });
  if (r && r.path) { openFolder(r.path); return; }
  if (r) show(st.back);
  from.focus();
}
$('pick').onclick = $('pick-home').onclick = chooseFolder;
let live = null, slow = 0;
function stopRefresh() { if (live) live.abort(); live = null; clearTimeout(slow); $('fresh').hidden = true; }
async function refresh() {
  if (!st.stale || live || st.abort) return;
  const c = live = new AbortController(), root = st.root;
  slow = setTimeout(() => { $('fresh').hidden = false; }, 300);
  try {
    let m = await api('scan', { path: root }, c.signal);
    // 等的時候可能已經走進子資料夾，要拿的是現在這一層
    if (live === c && st.map.path !== root) m = await api('map?path=' + encodeURIComponent(st.map.path), undefined, c.signal);
    if (live !== c) return;
    stopRefresh(); st.stale = false;
    if (m.path !== st.map.path) { st.stale = true; refresh(); return; }
    const same = (a, b) => ['size', 'files', 'loose', 'guard', 'tiles'].every((k) => JSON.stringify(a[k]) === JSON.stringify(b[k]));
    if (!same(m, st.map)) whenFree(() => { if (st.view === 'map' && st.map.path === m.path) { setMap(m); drawTiles(); } });
  } catch (e) {
    if (live !== c) return;
    stopRefresh(); st.stale = false;
    toast(e.message);
  }
}
async function enter(path) {
  const mine = ++turn;
  if (!await takeOver() || mine !== turn) return;
  try {
    const m = await api('map?path=' + encodeURIComponent(path));
    if (mine !== turn || st.view !== 'map') return; // 等的時候已經點了別的
    endFind();
    setMap(m); drawTiles();
  } catch (e) {
    if (mine !== turn || st.view !== 'map') return;
    // 另一個分頁掃了別的資料夾，這裡的掃描結果就沒了，重掃一次。
    if (e.status === 400 || e.status === 409) openFolder(path); else toast(e.message);
  }
}
// Windows 的人不用 ~ 代表家目錄，所以顯示完整路徑。
function pretty(p) { const h = st.info.home; if (onWin()) return p; return p === h ? '~' : p.startsWith(h + '/') ? '~' + p.slice(h.length) : p; }

function setMap(m) {
  st.map = m;
  if (document.activeElement !== $('path') || $('path').dataset.typed === undefined) $('path').value = pretty(m.path);
  for (const b of $('places').children) b.setAttribute('aria-current', String(b.dataset.path === st.root));
  const sep = st.info.sep, base = st.root.endsWith(sep) ? st.root.slice(0, -1) : st.root; // 磁碟最上層（/ 或 C:\）自己就帶分隔字元
  const parts = m.path === st.root ? [] : m.path.slice(base.length + 1).split(sep);
  // Windows 的完整路徑很長，放在這裡會被截掉尾巴；上面的輸入框已經有完整的，這裡只留資料夾名稱。
  const top = onWin() ? base.split(sep).pop() : pretty(st.root);
  const crumbs = [el('li', {}, crumb(top, st.root, !parts.length))];
  let p = base;
  parts.forEach((x, i) => { p += sep + x; crumbs.push(el('li', {}, crumb(x, p, i === parts.length - 1))); });
  $('crumbs').replaceChildren(...crumbs);
  $('total').textContent = size(m.size);
  $('count').textContent = num(m.files) + ' 個檔案';
  $('legend').replaceChildren(...Object.keys(KINDS).filter((k) => m.kinds[k] > 0).sort((a, b) => m.kinds[b] - m.kinds[a])
    .map((k) => el('li', {}, el('i', { class: 'k-' + k }), el('span', {}, KINDS[k]), el('span', {}, size(m.kinds[k])))));
  $('guard').hidden = !m.guard;
  $('guard').textContent = m.guard;
  $('actions').hidden = !!m.guard;
  if (st.scope && st.scope.path !== m.path) st.scope = null; // 換了資料夾，勾好的範圍就不算數
  drawScope();
  $('readout').textContent = m.tiles.length ? '把游標移到色塊上看完整名稱，點資料夾可以走進去，點兩下檔案會在' + finder() + '裡顯示。' : '';
  drawTable();
}
function crumb(text, path, now) {
  return now ? el('button', { 'aria-current': 'location', disabled: true }, text) : el('button', { onclick: () => enter(path) }, text);
}

/* squarified treemap */
function layout(items, W, H) {
  const total = items.reduce((s, t) => s + t.size, 0);
  const out = [];
  if (!total || W <= 0 || H <= 0) return out;
  const areas = items.map((t) => (t.size / total) * W * H);
  let x = 0, y = 0, w = W, h = H, i = 0;
  while (i < areas.length) {
    const side = Math.min(w, h);
    let sum = 0, best = Infinity, j = i;
    while (j < areas.length) {
      const s = sum + areas[j];
      const thick = s / side;
      const worst = Math.max((areas[i] / thick) / thick, thick / (areas[j] / thick));
      if (worst > best) break;
      best = worst; sum = s; j++;
    }
    const thick = sum / side;
    let at = 0;
    for (let k = i; k < j; k++) {
      const len = areas[k] / thick;
      out.push(w >= h ? [x, y + at, thick, len] : [x + at, y, len, thick]);
      at += len;
    }
    if (w >= h) { x += thick; w -= thick; } else { y += thick; h -= thick; }
    i = j;
  }
  return out;
}
function label(t) { return t.name + (t.pkg ? '（套件）' : ''); }
let drawn = null;
function drawTiles() {
  const box = $('tiles'), m = st.map;
  if (!m || box.hidden || st.view !== 'map') return;
  const items = m.tiles.filter((t) => t.size > 0);
  if (!items.length) {
    box.replaceChildren(el('div', { class: 'empty' }, el('h3', {}, m.files ? '這裡的檔案沒有占用本機空間' : '這個資料夾是空的'),
      el('p', {}, m.files ? '內容可能只存在雲端。' : '換一個資料夾看看。')));
    return;
  }
  // 視窗大小一變就會重畫，鍵盤停在哪一塊要留著
  const at = drawn && drawn.path === m.path ? document.activeElement.closest('.tile')?.dataset.name : undefined;
  drawn = m;
  const rects = layout(items, box.clientWidth, box.clientHeight);
  box.replaceChildren(...rects.map(([x, y, w, h], i) => {
    const t = items[i], open = t.dir && !t.pkg && !t.lock;
    const share = `${label(t)}，${size(t.size)}，占 ${Math.round((t.size / m.size) * 100)}%` + (t.dir ? `，${num(t.files || 0)} 個檔案` : '');
    const b = el('button', { class: `tile k-${t.kind}${open ? ' dir' : ''}${h < 64 || w < 60 ? ' small' : ''}`, 'aria-label': share });
    b.style.cssText = `left:${x + 1}px;top:${y + 1}px;width:${Math.max(0, w - 2)}px;height:${Math.max(0, h - 2)}px`;
    b.dataset.name = t.name;
    if (w < 24 || h < 24) b.style.padding = '0';
    if (w > 58 && h > 34) b.append(el('b', {}, t.name));
    if (w > 70 && h > 62) b.append(el('span', {}, size(t.size)));
    const tell = () => { $('readout').textContent = vis(share) + (t.dir || !t.path ? '' : `。點兩下在${finder()}裡顯示。`); };
    b.addEventListener('mouseenter', tell);
    b.addEventListener('focus', tell);
    b.addEventListener('click', () => (open ? enter(t.path) : tell()));
    if (t.path) b.addEventListener('dblclick', () => open || reveal(t.path));
    return b;
  }));
  if (at !== undefined) [...box.children].find((b) => b.dataset.name === at)?.focus({ preventScroll: true });
}
function drawTable() {
  const m = st.map;
  $('table').replaceChildren(el('table', {}, el('thead', {}, el('tr', {}, el('th', {}, '名稱'), el('th', {}, '種類'), el('th', { class: 'n' }, '檔案數'), el('th', { class: 'n' }, '大小'))),
    el('tbody', {}, ...m.tiles.map((t) => el('tr', {},
      el('td', {}, t.dir && !t.pkg && !t.lock ? el('button', { onclick: () => enter(t.path) }, t.name) : t.path && !t.lock ? el('button', { class: 'plain', title: `在${finder()}裡顯示`, onclick: () => reveal(t.path) }, label(t)) : label(t) + (t.lock ? '（沒有權限讀）' : '')),
      el('td', {}, t.dir ? '資料夾' : KINDS[t.kind]), el('td', { class: 'n' }, t.dir || t.rest ? num(t.files || 0) : ''), el('td', { class: 'n' }, size(t.size)))))));
}
// 找到一半按這兩個，就是不找了，回去看
$('as-map').onclick = () => { st.list = false; endFind(); };
$('as-list').onclick = () => { st.list = true; endFind(); };
let raf = 0;
new ResizeObserver(() => { cancelAnimationFrame(raf); raf = requestAnimationFrame(drawTiles); }).observe($('tiles'));
async function reveal(path) { try { await api('reveal', { path }); } catch (e) { toast(e.message); } }

/* ---------- 找檔名 ---------- */
// 在正在看的資料夾和底下找。每次都直接讀磁碟，不必先等索引，看到的也一定是現在的樣子。
const hunt = { on: false, turn: 0, wait: 0, slow: 0, ctl: null };
// 和伺服器比對時用同一套規則：不分大小寫、全形半形、台和臺
const same = (t) => t.normalize('NFKC').toLowerCase().replaceAll('臺', '台');
// 把相符的字標出來。一個字換算後長度可能會變（像 ﬁ 變成 fi），所以要記得每一段是從哪個字來的
function lit(name, q) {
  const chars = name.match(/\P{M}\p{M}*|\p{M}+/gu) || [], from = [], on = new Set(), out = [];
  let flat = '';
  chars.forEach((c, i) => { for (const x of same(c)) { flat += x; for (let k = 0; k < x.length; k++) from.push(i); } });
  for (const w of same(q).split(/\s+/).filter(Boolean)) for (let i = flat.indexOf(w); i >= 0; i = flat.indexOf(w, i + 1)) for (let k = i; k < i + w.length; k++) on.add(from[k]);
  for (let i = 0; i < chars.length;) {
    let j = i;
    while (j < chars.length && on.has(j) === on.has(i)) j++;
    const t = chars.slice(i, j).join('');
    out.push(on.has(i) ? el('mark', {}, t) : t);
    i = j;
  }
  return out;
}
function halt() { hunt.turn++; clearTimeout(hunt.wait); clearTimeout(hunt.slow); if (hunt.ctl) hunt.ctl.abort(); hunt.ctl = null; }
function endFind() {
  halt();
  hunt.on = false;
  $('find').value = ''; $('find-x').hidden = true;
  $('hits').replaceChildren();
  if (st.map) drawScope();
  drawTiles();
}
function hit(h, id, q) {
  const parts = h.rel.split(st.info.sep), name = parts.pop(), open = h.dir && !h.pkg, base = st.map.path;
  const go = (rel) => { endFind(); enter(join(base, rel)); };
  const does = open ? '走進去' : h.view ? '打開' : '顯示位置';
  return el('li', {}, open ? icon('i-folder') : el('i', { class: 'k-' + h.kind }),
    el('div', {}, el('b', {}, ...lit(name, q)),
      el('span', { class: 'where' }, open ? '資料夾，在' : `${h.pkg ? '套件' : KINDS[h.kind]}，在`, parts.length ? el('button', { class: 'link', 'aria-label': `走進 ${parts.join('／')}`, onclick: () => go(parts.join(st.info.sep)) }, parts.join('／')) : '這一層')),
    el('span', { class: 'n' }, h.dir ? '' : size(h.size)),
    el('button', { class: 'link', 'aria-label': `${does} ${name}`, title: open ? '' : h.view ? '用平常的程式打開' : `在${finder()}裡顯示，不會執行它`, onclick: async (e) => {
      if (open) { go(h.rel); return; }
      const b = e.currentTarget;
      b.disabled = true;
      try { await api('open', { find: id, id: h.id }); } catch (err) { toast(err.message); } finally { b.disabled = false; }
    } }, does));
}
async function find() {
  halt();
  const q = $('find').value.trim(), mine = hunt.turn;
  $('find-x').hidden = !$('find').value;
  if (!q) { if (hunt.on) { const typed = $('find').value; endFind(); $('find').value = typed; } return; }
  const face = (title, note) => { hunt.on = true; drawScope(); $('found-title').textContent = vis(title); $('found-note').textContent = note; };
  hunt.ctl = new AbortController();
  hunt.slow = setTimeout(() => { $('hits').replaceChildren(); face('正在找…', ''); }, 400);
  try {
    const r = await api(`find?path=${encodeURIComponent(st.map.path)}&q=${encodeURIComponent(q)}`, undefined, hunt.ctl.signal);
    if (mine !== hunt.turn) return;
    clearTimeout(hunt.slow);
    face(r.total ? `找到 ${num(r.total)} 個` : `這裡沒有名稱含「${q}」的檔案或資料夾`,
      [r.total > r.hits.length ? `先列出 ${num(r.hits.length)} 個，多打幾個字會更準。` : '', r.denied ? `有 ${num(r.denied)} 個資料夾沒有權限看。` : ''].join(''));
    $('hits').replaceChildren(...(r.hits.length ? r.hits.map((h) => hit(h, r.id, q)) : [el('li', { class: 'none' }, '少打幾個字試試，或回到上一層再找。')]));
    $('hits').scrollTop = 0;
  } catch (e) {
    if (mine !== hunt.turn) return;
    clearTimeout(hunt.slow);
    if (hunt.on) face('沒有找成', '');
    toast(e.message);
  }
}
$('find').oninput = (e) => { clearTimeout(hunt.wait); $('find-x').hidden = !$('find').value; if (!e.isComposing) hunt.wait = setTimeout(find, 150); };
$('find').addEventListener('compositionend', () => { clearTimeout(hunt.wait); hunt.wait = setTimeout(find, 0); });
$('find').onkeydown = (e) => { if (isEnter(e)) find(); else if (e.key === 'Escape' && !e.isComposing && e.keyCode !== 229) endFind(); };
$('find-x').onclick = () => { endFind(); $('find').focus(); };

/* ---------- 跨資料夾彙整：挑範圍 ---------- */
// st.scope 有值就是「連子資料夾一起彙整」。rows 是由上往下的資料夾，on 是勾起來的列。
// 只記最底下的列；上層打勾等於底下全勾，才不會說不清楚勾了什麼。
const below = (rows, i) => { let j = i + 1; while (j < rows.length && rows[j].depth > rows[i].depth) j++; return rows.slice(i + 1, j); };
const under = (rows, i) => below(rows, i).filter((r) => r.leaf);
async function openScope(picks) {
  const path = st.map.path;
  const r = await work('正在看有哪些資料夾', (s, job) => api('folders', { path }, s, job), { calm: true });
  if (r) {
    r.folders.forEach((x, i) => { x.i = i; x.leaf = !x.lock && !below(r.folders, i).some((y) => !y.lock); });
    st.scope = { path, rows: r.folders, more: r.more, max: r.max, on: new Set() };
    // 重新整理後回來改範圍：照提案當時勾的補回去
    if (picks) for (const x of r.folders) if (x.leaf && picks.some((k) => (k.deep ? x.rel === k.rel && !x.own : x.own && x.rel === k.rel))) st.scope.on.add(x.i);
    show('map');
  }
  drawScope();
  $(st.scope ? 'how-deep' : 'how-here').focus({ preventScroll: true });
}
$('how-deep').onchange = () => { if (hunt.on) { endFind(); $('how-deep').checked = true; } openScope(); };
$('how-here').onchange = () => { st.scope = null; drawScope(); drawTiles(); };
function drawScope() {
  const s = st.scope, m = st.map, off = (list) => hunt.on || !!s || !!st.list !== list;
  $('how-deep').checked = !!s; $('how-here').checked = !s;
  $('found').hidden = !hunt.on; $('scope').hidden = !s || hunt.on; $('seg').hidden = !!s;
  $('tiles').hidden = $('readout').hidden = off(false); $('table').hidden = off(true);
  $('as-map').setAttribute('aria-pressed', String(!hunt.on && !st.list)); $('as-list').setAttribute('aria-pressed', String(!hunt.on && !!st.list));
  $('loose').hidden = !!s; $('use-ai-row').hidden = !!s; $('scope-sum').hidden = !s;
  $('pref-row').hidden = !!s; $('want-row').hidden = !s;
  $('ai-more').hidden = !s && !$('use-ai').checked;
  $('do-plan').textContent = s ? '看看怎麼彙整' : '看看怎麼分';
  syncPeek();
  if (!s) {
    $('loose').textContent = m.loose ? `這一層有 ${num(m.loose)} 個散落的檔案。子資料夾不會被動到。` : '這一層沒有散落的檔案，不用分了。想整理子資料夾裡的檔案，選「連子資料夾一起彙整」。';
    $('do-plan').disabled = !m.loose;
    return;
  }
  if (s.drawn) return; // 只是背景更新，勾選和捲動位置都留著
  s.drawn = true;
  $('scope-foot').textContent = s.more ? `資料夾太多，還有 ${num(s.more)} 個沒列出來。可以先走進其中一個資料夾再彙整。` : '沒勾的資料夾不會交給 AI，也不會被搬動。';
  $('scope-all').hidden = !s.rows.some((r) => r.leaf);
  $('tree').replaceChildren(...(s.rows.length ? s.rows.map((r) => {
    const cls = `d${r.depth}${r.depth ? '' : ' first'}${r.own ? ' own' : ''}${r.lock ? ' lock' : ''}`;
    if (r.lock) return el('li', { class: cls }, el('div', { class: 'check' }, icon('i-lock'), el('span', {}, `${r.name}（${r.lock}，不能選）`)));
    return el('li', { class: cls }, el('label', { class: 'check' }, el('input', { type: 'checkbox', value: String(r.i), 'aria-label': `${r.own && r.rel !== '.' ? r.rel + ' ' : ''}${r.name}，${num(r.files)} 個檔案`, onchange: (e) => {
      for (const x of r.leaf ? [r] : under(s.rows, r.i)) e.target.checked ? s.on.add(x.i) : s.on.delete(x.i);
      sumScope();
    } }), el('span', {}, r.name)), el('span', { class: 'n' }, `${num(r.files)} 個檔案`), el('span', { class: 'n' }, size(r.bytes)));
  }) : [el('li', { class: 'lock' }, el('div', { class: 'check' }, el('span', {}, '這裡沒有可以搬的檔案。')))]));
  sumScope();
}
function icon(id) {
  const ns = 'http://www.w3.org/2000/svg', v = document.createElementNS(ns, 'svg'), u = document.createElementNS(ns, 'use');
  u.setAttribute('href', '#' + id); v.append(u); return v;
}
$('scope-all').onclick = () => {
  const s = st.scope, leaves = s.rows.filter((r) => r.leaf), all = s.on.size < leaves.length;
  s.on = new Set(all ? leaves.map((r) => r.i) : []);
  sumScope();
};
function sumScope() {
  const s = st.scope, leaves = s.rows.filter((r) => r.leaf);
  for (const box of $('tree').querySelectorAll('input')) {
    const r = s.rows[Number(box.value)], part = r.leaf ? [r] : under(s.rows, r.i), n = part.filter((x) => s.on.has(x.i)).length;
    box.checked = n > 0 && n === part.length; box.indeterminate = n > 0 && n < part.length;
  }
  $('scope-all').textContent = s.on.size && s.on.size === leaves.length ? '全部不選' : '全選';
  const files = leaves.reduce((a, r) => a + (s.on.has(r.i) ? r.files : 0), 0), over = files > s.max;
  $('scope-sum').className = over ? 'warn' : 'muted';
  $('scope-sum').textContent = !leaves.length ? '' : !files ? '先勾要一起看的資料夾。' : over ? `勾了 ${num(files)} 個檔案，一次最多 ${num(s.max)} 個，請少勾幾個資料夾。` : `勾了 ${num(files)} 個檔案。你沒提到的會留在原地。`;
  $('do-plan').disabled = !files || over;
  drawCost();
}

/* ---------- 提案 ---------- */
const STAY = '';
// AI 還缺什麼設定；空字串表示可以用。內容交給本機型號看的時候，分抽屜也是它做，不用另外設定服務。
function lacking() {
  const s = st.info.settings, here = $('use-peek').checked && s.peekTo !== s.provider && s.peekModel;
  return here ? '' : s.profiles[s.provider].need;
}
async function makePlan(kind, again = false) {
  const path = again ? st.plan.root : st.map.path, scope = kind === 'sort' && !again ? st.scope : null, useAI = kind === 'sort' && (!!scope || again || $('use-ai').checked), want = $('want').value;
  if (useAI && lacking()) { Setup.open({ from: scope || again ? null : () => { $('use-ai').checked = false; syncAI(st.info.settings); $('do-plan').focus(); } }); return; }
  if (scope && !want.trim()) { toast('先寫想把什麼收在一起，AI 才知道要挑哪些檔案。'); $('want').focus(); return; }
  if (!await mayReplace()) return;
  const picks = scope ? scope.rows.filter((r) => scope.on.has(r.i)).map((r) => ({ rel: r.rel, deep: !r.own })) : undefined;
  const text = kind === 'clean' ? '正在比對檔案內容' : useAI ? '正在請 AI 判斷' : '正在分類';
  const r = await work(text, (s, job) => (kind === 'clean' ? api('clean', { path }, s, job) : api('plan', { path, useAI, peek: useAI && $('use-peek').checked, preference: $('pref').value, want, picks }, s, job)), { flow: {} });
  if (r) takePlan(r, null, picks);
}
/* 把伺服器給的提案放到畫面上。edit 是上次調整到一半留下來的（重新整理或重新打開）。 */
function takePlan(r, edit, picks) {
  st.plan = r.plan; st.picked.clear(); st.extra = []; st.dead = false; st.open = null;
  st.plan.picks = edit ? edit.picks : picks;
  st.said = r;
  for (const it of r.plan.items) it.was = it.drawer; // 記住原本的建議，才知道哪些是使用者改的
  const scope = r.plan.kind === 'gather', kind = r.plan.kind, notes = [...r.plan.notes];
  if (r.peekError) notes.unshift(`內容沒有看完：${r.peekError}。沒看到的檔案只看檔名。`);
  if (r.usage && r.usage.in) {
    const usd = Setup.dollars(r.who, r.model, r.usage);
    notes.push(`AI 用量：讀 ${num(r.usage.in)}、寫 ${num(r.usage.out)} 個 token${usd === null ? '' : `，${usd < 0.01 ? '' : '大約 '}${Setup.money(usd)}`}。`);
  }
  if (r.plan.truncated) notes.push(`一次最多處理 ${num(st.info.limits.items)} 個檔案，還有 ${num(r.plan.truncated)} 個這次沒列出。`);
  if (r.plan.skipped) notes.push(`略過 ${num(r.plan.skipped)} 個還在下載、是捷徑或讀不到的項目。`);
  st.notes = notes;
  const none = !r.plan.items.length ? (kind === 'clean' ? '沒有找到重複的檔案或放很久的安裝檔，這裡很乾淨。' : '這一層沒有可以分的檔案。')
    : scope && !edit && !r.plan.items.some((i) => i.drawer !== STAY) ? (r.aiError ? `${r.aiError}。沒有挑到要收的檔案。` : '沒有找到需要搬的檔案。換個說法，或多勾幾個資料夾試試。') : '';
  if (none) {
    dropDraft();
    show(st.map ? 'map' : 'home');
    toast(none);
    return;
  }
  if (edit) {
    st.extra = edit.extra; st.open = edit.open;
    for (const it of r.plan.items) { const e = edit.items[it.id]; if (e) { [it.drawer, it.rename, it.plain] = [e[0] ?? it.drawer, e[1], e[2]]; } }
  }
  st.open ??= groups()[0].name;
  drawPlan();
  show(edit && edit.away ? (st.map ? 'map' : 'home') : 'plan');
}
/* ---------- 還沒收的提案 ---------- */
// 每次調整都交給伺服器記著（只放記憶體），重新整理、關掉分頁再打開都能接著做。
const changed = (it) => it.drawer !== it.was || !!it.rename || !!it.plain;
const touched = () => (st.plan ? st.plan.items.filter(changed).length : 0);
const folderName = (p) => p.split(st.info.sep).filter(Boolean).pop() || p;
let saving = false, unsaved = false;
async function sendDraft() {
  const p = st.plan, items = {};
  for (const it of p.items) if (changed(it)) items[it.id] = [it.drawer === it.was ? null : it.drawer, it.rename || '', !!it.plain];
  const body = JSON.stringify({ plan: p.id, seq: performance.timeOrigin + performance.now(), edit: { away: st.view === 'map' || st.view === 'home', open: st.open, extra: st.extra, picks: p.picks, items } });
  // keepalive 讓分頁關掉時也送得完，但瀏覽器規定總共不能超過 64 KB
  const r = await fetch('/api/draft', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Baizi-Token': token }, body, keepalive: body.length < 15000 });
  if (r.status !== 409 || st.plan !== p) return;
  st.dead = true; drawResume();
  if (st.view === 'plan' && $('toast').hidden) toast('這份提案已經被新的一份換掉了，不能再收。請回去重新分一次。');
}
async function saveDraft() {
  if (!st.plan || st.dead) return;
  unsaved = true;
  if (saving) return;
  saving = true;
  while (unsaved && st.plan && !st.dead) { unsaved = false; try { await sendDraft(); } catch { /* 服務不在了，watch 會說 */ } }
  saving = false;
}
// 名稱打到一半就重新整理：先算數再走
addEventListener('pagehide', () => {
  if (!st.plan || st.dead || st.view !== 'plan') return;
  if (document.activeElement.matches('#tray input')) document.activeElement.blur();
  sendDraft().catch(() => {});
});
function dropDraft() {
  const p = st.plan;
  st.plan = null;
  if (p && !st.dead) api('draft', { plan: p.id, drop: true }).catch(() => {});
  drawResume();
}
function drawResume() {
  $('resume').hidden = !st.plan || st.dead || (st.view !== 'map' && st.view !== 'home');
  if ($('resume').hidden) return;
  const n = touched();
  $('resume-text').textContent = vis(`「${folderName(st.plan.root)}」有一份還沒收的提案${n ? `，你調整過 ${num(n)} 個檔案` : ''}。`);
}
$('resume-go').onclick = () => { drawPlan(); show('plan'); $('cabinet').querySelector('[aria-pressed=true]')?.focus({ preventScroll: true }); };
$('resume-drop').onclick = () => { dropDraft(); $('pick').focus(); };
// 要重新分之前，先確認調整過的那份可以不要
function mayReplace() {
  const n = st.dead ? 0 : touched(), box = $('d-again');
  if (!n) return true;
  $('again-text').textContent = vis(`你在「${folderName(st.plan.root)}」調整過 ${num(n)} 個檔案。重新分一份的話，這些調整不會留著。`);
  box.returnValue = '';
  box.showModal();
  return new Promise((f) => { box.onclose = () => { if (box.returnValue === 'back' && st.view !== 'plan') $('resume-go').click(); f(box.returnValue === 'again'); }; });
}
async function restore() {
  const mine = turn, r = await api('draft').catch(() => null);
  if (!r || !r.plan || !r.plan.items) return;
  const m = await api('map?cached=1&path=' + encodeURIComponent(r.plan.root)).catch(() => null);
  if (mine !== turn || st.abort || st.plan || st.view !== 'home') return; // 等的時候已經在做別的
  if (m && m.tiles) { st.root = m.path; st.stale = !!m.stale; setMap(m); }
  takePlan(r, r.edit || null);
}
$('do-plan').onclick = () => makePlan('sort');
$('do-clean').onclick = () => makePlan('clean');
$('plan-ai-again').onclick = () => makePlan('sort', true);
$('plan-ai-set').onclick = $('ai-need-go').onclick = () => Setup.open();
$('plan-back').onclick = async () => {
  const { root, picks } = st.plan, gather = isGather();
  if (!st.map || st.map.path !== root) await openFolder(root); else show('map');
  if (gather && st.view === 'map' && st.map.path === root && !st.scope) openScope(picks || []);
};

const tray = { plan: null, name: '', shown: 0 };
function groups() {
  const m = new Map();
  for (const it of st.plan.items) {
    if (!m.has(it.drawer)) m.set(it.drawer, { name: it.drawer, items: [], bytes: 0 });
    const g = m.get(it.drawer);
    g.items.push(it); g.bytes += it.alloc;
  }
  for (const n of st.extra) if (!m.has(n)) m.set(n, { name: n, items: [], bytes: 0 });
  if (!m.has(STAY)) m.set(STAY, { name: STAY, items: [], bytes: 0 });
  return [...m.values()].sort((a, b) => (a.name === STAY) - (b.name === STAY) || b.items.length - a.items.length || a.name.localeCompare(b.name, 'zh-Hant'));
}
const HOLD = '待清理';
const isGather = () => st.plan.kind === 'gather';
const dirOf = (it) => it.rel.slice(0, Math.max(0, it.rel.length - it.name.length - 1)); // 原本的資料夾；放在最外層時是空字串
const place = (d) => (d ? d.split(st.info.sep).join('／') : '最外層');
const newName = (it) => it.rename || (it.auto && !it.plain ? it.auto : '');
/* 不同資料夾的同名檔案收到同一格，只編號的話看不出是誰的，所以加上原資料夾的名稱。
   名稱還是一樣就再往上加一層。使用者改過或說要用原檔名的不動。 */
function autoNames() {
  if (!isGather()) return;
  const cells = new Map();
  for (const it of st.plan.items) {
    it.auto = '';
    if (it.drawer === STAY) continue;
    const k = it.drawer + '\n' + fold(it.rename || it.name);
    cells.set(k, [...(cells.get(k) || []), it]);
  }
  for (const same of cells.values()) {
    if (same.length < 2) continue;
    let todo = same.filter((it) => !it.rename && dirOf(it));
    for (let up = 1; todo.length && up <= 4; up++) {
      const tag = (it) => dirOf(it).split(st.info.sep).slice(-up).join(' ');
      const seen = new Map();
      for (const it of todo) seen.set(fold(tag(it)), (seen.get(fold(tag(it))) || 0) + 1);
      const again = [];
      for (const it of todo) {
        if (seen.get(fold(tag(it))) > 1 && up < 4 && dirOf(it).split(st.info.sep).length > up) { again.push(it); continue; }
        const ext = extOf(it.name), stem = ext ? it.name.slice(0, -ext.length) : it.name;
        it.auto = checkFile(`${stem}（${tag(it)}）`, it.name)[0] || ''; // 太長或不合格就讓搬的時候編號
      }
      todo = again;
    }
  }
}
const title = (n) => (n === STAY ? '留在原地' : n);
const fold = (s) => s.normalize('NFC').toLowerCase();

// 名稱欄位在滑鼠按下去的瞬間就會收到 change。這時重畫，正要點的按鈕會被換掉，那一下就白點了，
// 所以等滑鼠放開再畫。
let held = false, late = null;
addEventListener('pointerdown', () => { held = true; }, true);
addEventListener('keydown', () => { held = false; }, true);
for (const t of ['pointerup', 'pointercancel']) addEventListener(t, () => { held = false; if (late) setTimeout(() => { const f = late; late = null; if (f) f(); }); }, true);
function whenFree(f) { if (held) late = f; else f(); }
function redraw() { whenFree(drawPlan); }
// 重畫會換掉所有按鈕。記住鍵盤停在哪裡，畫完放回去。
function holdFocus() {
  const a = document.activeElement, id = a.closest('.file')?.querySelector('input[type=checkbox]')?.value;
  const part = ['.idea button', '.newname', 'input[type=checkbox]'].find((s) => a.matches(s));
  if (a.closest('#cabinet') && a.dataset.drawer !== undefined) { const d = a.dataset.drawer; return () => [...$('cabinet').children].find((b) => b.dataset.drawer === d); }
  if (id && part) return () => [...document.querySelectorAll('.file')].find((f) => f.querySelector('input[type=checkbox]')?.value === id)?.querySelector(part);
  if (a.closest('.trayhead')) return () => document.querySelector('.trayhead select:enabled, .trayhead input[type=checkbox]');
  return () => null;
}

// 誰分的要講清楚，不讓人把內建規則的結果當成 AI 的
function drawSaid() {
  const r = st.said, items = st.plan.items, n = items.filter((i) => i.source === 'ai').length, rest = items.length - n;
  $('plan-ai').hidden = !r.aiError;
  if (r.aiError) {
    $('plan-ai-head').textContent = n ? `AI 只判斷了 ${num(n)} 個檔案。` : '這次不是 AI 分的。';
    $('plan-ai-why').textContent = vis(`${r.aiError}。${isGather() ? `另外 ${num(rest)} 個先留在原地。` : n ? `另外 ${num(rest)} 個是內建規則照檔名分的。` : '下面是內建規則照檔名和副檔名分的。'}`);
    $('plan-ai-again').hidden = isGather();
  }
  if (st.plan.kind !== 'sort' || r.aiError) return '';
  return !r.by ? '內建規則照檔名和副檔名分的，沒有請 AI。' : rest ? `${r.by} 分了 ${num(n)} 個，另外 ${num(rest)} 個它沒提到，照內建規則分。` : `${r.by} 分的。`;
}

function drawPlan() {
  late = null;
  if (!st.plan) return;
  // 名稱打錯還沒改就去做別的，重畫後會換回原本的，要講清楚
  const wrong = tray.plan === st.plan && $('tray').querySelector('[aria-invalid]');
  const back = holdFocus();
  const gs = groups(), clean = st.plan.kind === 'clean';
  if (!gs.some((g) => g.name === st.open)) st.open = gs[0].name;
  autoNames();
  const gather = isGather(), notes = [...st.notes];
  const moving = st.plan.items.filter((i) => i.drawer !== STAY), named = st.plan.items.filter(newName).length, own = st.plan.items.filter((i) => i.rename).length, bytes = moving.reduce((s, i) => s + i.alloc, 0);
  const tagged = st.plan.items.filter((i) => i.auto && !i.plain && !i.rename).length;
  if (tagged) notes.unshift(`有 ${num(tagged)} 個檔案和別的資料夾裡的同名，已經加上原資料夾的名稱，搬完才分得出來。`);
  $('plan-note').textContent = vis(notes.join(' '));
  $('plan-note').hidden = !notes.length;
  $('plan-back').textContent = gather ? '回去改範圍' : '回空間圖';
  $('cabinet').classList.toggle('gather', gather);
  const said = drawSaid();
  $('plan-title').textContent = gather ? `${num(moving.length)} 個檔案，這樣彙整好嗎？` : clean ? `找到 ${num(st.plan.items.length)} 個可以清掉的檔案` : `${num(st.plan.items.length)} 個檔案，這樣分好嗎？`;
  $('plan-sub').textContent = clean ? `會先移到「待清理」，不會刪除。確認用不到後，由你在${onWin() ? '檔案總管' : ' Finder '}刪掉。` : (gather ? `抽屜會開在「${vis(st.plan.root.split(st.info.sep).filter(Boolean).pop() || st.plan.root)}」底下。` : said) + '點抽屜看內容，把檔案拖到別的抽屜就能改。';
  $('cabinet').replaceChildren(...gs.map((g) => {
    const isNew = g.name !== STAY && !st.plan.folders.includes(g.name) && !clean;
    const b = el('button', { class: 'drawer' + (g.name === STAY ? ' stay' : ''), 'aria-pressed': String(g.name === st.open), title: title(g.name), onclick: () => { st.open = b.dataset.drawer; st.picked.clear(); drawPlan(); } },
      el('span', { class: 'tag' }, title(g.name)), el('span', { class: 'num' }, `${num(g.items.length)} 個・${size(g.bytes)}`),
      gather && g.name !== STAY && g.items.length ? el('span', { class: 'from' }, g.items.every((i) => i.keep) ? '內容相同的複本' : `來自 ${num(new Set(g.items.map(dirOf)).size)} 個資料夾`) : null, isNew ? el('span', { class: 'new' }, '新抽屜') : null);
    b.dataset.drawer = g.name;
    b.addEventListener('dragover', (e) => { e.preventDefault(); b.classList.add('over'); });
    b.addEventListener('dragleave', () => b.classList.remove('over'));
    b.addEventListener('drop', (e) => { e.preventDefault(); b.classList.remove('over'); moveTo(dragIds(e), b.dataset.drawer); });
    return b;
  }), ...(clean ? [] : [el('button', { class: 'drawer add', onclick: addDrawer }, '＋ 加一個抽屜')]));
  drawTray(gs.find((g) => g.name === st.open));
  const n = new Set(moving.map((i) => i.drawer)).size;
  const ideas = st.plan.items.filter((i) => i.suggest && !i.rename).length;
  $('take-all').hidden = !ideas && !own;
  $('take-all').textContent = ideas ? `採用全部 ${num(ideas)} 個檔名建議` : '全部用回原檔名';
  $('take-all').onclick = () => { take(st.plan.items, ideas > 0); };
  $('bar-text').textContent = moving.length ? (clean ? `會移動 ${num(moving.length)} 個檔案，刪掉後最多騰出 ${size(bytes)}。` : `${gather ? `會從 ${num(new Set(moving.map(dirOf)).size)} 個資料夾搬出` : '會移動'} ${num(moving.length)} 個檔案${named ? `，改 ${num(named)} 個檔名` : ''}，其他留在原地。${gather ? '不會刪除任何檔案，' : ''}搬完可以復原。`) : named ? `會改 ${num(named)} 個檔名，檔案留在原地。改完可以復原。` : '目前沒有要移動的檔案。';
  $('apply').textContent = clean ? '移到待清理' : n ? `收進 ${num(n)} 個抽屜` : named ? '改檔名' : '收進抽屜';
  $('apply').disabled = !moving.length && !named;
  back()?.focus({ preventScroll: true });
  if (wrong) toast(`「${wrong.value.trim()}」不能用，先沿用原本的名稱。${wrong.dataset.why}。`);
  saveDraft();
}
function dragIds(e) { return e.dataTransfer.getData('text/plain').split(',').map(Number).filter(Boolean); }
function moveTo(ids, drawer) {
  const set = new Set(ids);
  // 本來就在那個資料夾裡的，留著就好，不用搬
  for (const it of st.plan.items) if (set.has(it.id)) it.drawer = isGather() && drawer && fold(dirOf(it)) === fold(drawer) ? STAY : drawer;
  st.picked.clear();
  drawPlan();
}
// 搬之前先看看是什麼。伺服器說可以看的才打開，其他的（安裝檔、程式）只顯示在哪裡
function look(it) {
  const where = it.view ? '打開' : '顯示位置';
  return el('button', { class: 'link', 'aria-label': `${where} ${it.name}`, title: it.view ? '用平常的程式打開' : `在${finder()}裡顯示，不會執行它`, onclick: async (e) => {
    const b = e.currentTarget;
    b.disabled = true;
    try { await api('open', { plan: st.plan.id, id: it.id }); } catch (err) { toast(err.message); } finally { b.disabled = false; }
  } }, where);
}
/* 檔名建議：使用者採用了才會改。rename 是要用的新檔名，沒有就用原本的。 */
const extOf = (n) => { const i = n.lastIndexOf('.'); return i > 0 ? n.slice(i) : ''; };
function take(items, yes) {
  for (const it of items) { if (!yes) it.rename = ''; else if (it.suggest && !it.rename) it.rename = it.suggest; }
  redraw();
}
// 名稱不合格時留著打的字讓人改，並標記起來；還沒改好就不能往下搬
function flag(box, bad) {
  if (bad) { box.setAttribute('aria-invalid', 'true'); box.dataset.why = bad; toast(bad); } else box.removeAttribute('aria-invalid');
}
function commit(e, then) {
  if (!isEnter(e)) return;
  e.target.blur();
  if (e.target.getAttribute('aria-invalid')) e.target.focus(); else then?.();
}
// 回傳可以用的檔名，或說明哪裡不行。伺服器搬的時候還會再檢查一次。
function checkFile(stem, old) {
  const n = stem.trim().normalize('NFC');
  if (!n) return [null, '檔案要有名稱'];
  if (/^[.~]/.test(n) || /[/\\:]/.test(n)) return [null, '檔名不能用句點或 ~ 開頭，也不能有斜線、反斜線或冒號'];
  if (onWin() && (/[<>"|?*]/.test(n) || /^(con|prn|aux|nul|(com|lpt)[0-9])\s*(\.|$)/i.test(n))) return [null, 'Windows 不准這個檔名：不能有 < > " | ? *，也不能是 CON、NUL 這類保留名稱'];
  const full = n + extOf(old);
  if (new TextEncoder().encode(full).length > 240) return [null, '檔名太長了'];
  if (extOf(full) !== extOf(old)) return [null, '檔名裡的句點會被當成副檔名，換個寫法'];
  return [full, null];
}
function naming(it, li) {
  const now = newName(it), idea = it.suggest && !it.rename ? it.suggest : it.auto && !now ? it.auto : '';
  // 採用的是自動加的名稱時，記成「不要用原檔名」就好，換抽屜後才會跟著重算
  const slip = idea ? el('p', { class: 'idea' }, el('span', { class: 'slip' }, idea), el('button', { class: 'link', 'aria-label': `採用檔名 ${idea}`, onclick: () => { it.plain = false; if (idea === it.suggest) take([it], true); else redraw(); } }, '採用')) : null;
  if (!now) return slip;
  const ext = extOf(it.name), undo = () => { it.plain = true; take([it], false); };
  const box = el('input', { class: 'newname', value: ext ? now.slice(0, -ext.length) : now, 'aria-label': `${it.name} 的新檔名`, maxlength: '80',
    // 在框裡選字時不要變成拖動整列
    onfocus: () => { li().draggable = false; }, onblur: () => { li().draggable = true; },
    onkeydown: commit,
    onchange: (e) => {
      const [n, bad] = checkFile(e.target.value, it.name);
      flag(e.target, bad);
      if (bad) return;
      if (fold(n) === fold(it.name)) { undo(); return; }
      it.rename = n;
      saveDraft();
      if (isGather()) redraw(); // 別的檔案可能因此不再同名，或變成同名
    } });
  return el('div', {}, el('p', { class: 'idea' }, box, el('span', {}, ext), el('button', { class: 'link', 'aria-label': `${it.name} 用回原檔名`, onclick: undo }, '用原檔名')), slip);
}
function checkName(raw, self) {
  const n = raw.trim().normalize('NFC');
  if (!n) return [null, '抽屜要有名稱'];
  if (n.startsWith('.') || /[/\\:]/.test(n)) return [null, '抽屜名稱不能用句點開頭，也不能有斜線、反斜線或冒號'];
  if (n.startsWith('~')) return [null, '抽屜名稱不能用 ~ 開頭'];
  if (onWin() && (/[<>"|?*]/.test(n) || n.endsWith('.') || /^(con|prn|aux|nul|(com|lpt)[0-9])\s*(\.|$)/i.test(n))) return [null, 'Windows 不准這個名稱：不能有 < > " | ? *，結尾不能是句點，也不能是 CON、NUL 這類保留名稱'];
  if (n === title(STAY)) return [null, '「留在原地」是保留名稱，換一個吧'];
  if ((st.plan.shut || []).some((x) => fold(x) === fold(n))) return [null, `「${n}」是程式或 App 的資料夾，不能放東西進去，換一個名稱`];
  const known = [...st.plan.folders, ...groups().map((g) => g.name)].filter((x) => x && x !== self);
  return [known.find((x) => fold(x) === fold(n)) || n, null];
}
function addDrawer() {
  let name = '新抽屜';
  for (let i = 2; groups().some((g) => fold(g.name) === fold(name)) || st.plan.folders.some((f) => fold(f) === fold(name)); i++) name = '新抽屜 ' + i;
  st.extra.push(name); st.open = name; st.picked.clear();
  drawPlan();
  const i = document.querySelector('.trayhead input.name');
  if (i) { i.focus(); i.select(); }
}
function rename(from, box) {
  const [to, bad] = checkName(box.value, from);
  flag(box, bad);
  if (bad) return;
  if (to === from) return;
  for (const it of st.plan.items) if (it.drawer === from) it.drawer = to;
  st.extra = st.extra.map((x) => (x === from ? to : x));
  for (const b of $('cabinet').children) if (b.dataset.drawer === from) b.dataset.drawer = to;
  st.open = tray.name = to;
  redraw();
}

/* 縮圖捲到才載，一次兩張：瀏覽器對同一主機的連線有限，不能讓縮圖把其他操作擋在後面 */
const thumbs = {
  queue: [], busy: 0,
  see: new IntersectionObserver((es) => {
    for (const e of es) if (e.isIntersecting) { thumbs.see.unobserve(e.target); thumbs.queue.push(e.target); }
    thumbs.next();
  }, { rootMargin: '200px' }),
  next() {
    while (thumbs.busy < 2 && thumbs.queue.length) {
      const pic = thumbs.queue.shift();
      if (!pic.isConnected) continue;
      const img = new Image();
      img.alt = ''; img.draggable = false;
      const end = () => { thumbs.busy--; thumbs.next(); };
      const url = { v: '' };
      const free = () => { if (url.v) URL.revokeObjectURL(url.v); end(); };
      img.onload = () => { pic.replaceChildren(img); free(); };
      img.onerror = free;
      thumbs.busy++;
      fetch(pic.dataset.src, { headers: { 'X-Baizi-Token': token } })
        .then((r) => (r.ok ? r.blob() : Promise.reject(new Error('沒有預覽'))))
        .then((b) => { img.src = url.v = URL.createObjectURL(b); })
        .catch(end);
    }
  },
  reset() { thumbs.see.disconnect(); thumbs.queue = []; },
};

const PAGE = 120;
function drawTray(g) {
  // 還是同一格的話，清單要停在原來的位置，已經載好的縮圖也接著用
  const old = document.querySelector('.files'), same = !!old && tray.plan === st.plan && tray.name === g.name;
  const at = same ? old.scrollTop : 0, first = same ? Math.max(PAGE, tray.shown) : PAGE, pics = new Map();
  if (same) for (const f of old.querySelectorAll('.file')) if (f.querySelector('.pic img')) pics.set(Number(f.querySelector('input[type=checkbox]').value), f.querySelector('.pic'));
  tray.plan = st.plan; tray.name = g.name;
  thumbs.reset();
  const clean = st.plan.kind === 'clean';
  const others = [...new Set([...groups().map((x) => x.name), ...(clean ? [] : st.plan.folders)])].filter((n) => n !== g.name);
  const sel = el('select', { 'aria-label': '把勾選的檔案移到', onchange: (e) => { const v = e.target.value; if (v) moveTo([...st.picked], v === '-' ? STAY : v.slice(1)); } },
    el('option', { value: '' }, '移到…'), ...others.map((n) => el('option', { value: n === STAY ? '-' : '=' + n }, title(n))));
  const all = el('input', { type: 'checkbox', 'aria-label': '全選', onchange: (e) => { st.picked = new Set(e.target.checked ? g.items.map((i) => i.id) : []); sync(); } });
  const cnt = el('span', { class: 'muted' });
  const list = el('ul', { class: 'files' });
  const sync = () => {
    cnt.textContent = st.picked.size ? `勾了 ${num(st.picked.size)} 個` : '全選';
    sel.disabled = !st.picked.size;
    all.checked = g.items.length > 0 && st.picked.size === g.items.length;
    all.indeterminate = st.picked.size > 0 && !all.checked;
    for (const c of list.querySelectorAll('input')) c.checked = st.picked.has(Number(c.value));
  };
  const gather = isGather(), lock = g.name === STAY || clean || (gather && g.name === HOLD);
  const name = lock ? el('h3', {}, title(g.name))
    : el('input', { class: 'name', value: g.name, 'aria-label': '抽屜名稱', maxlength: '40', onchange: (e) => rename(g.name, e.target), onkeydown: (e) => commit(e, () => $('cabinet').querySelector('[aria-pressed=true]')?.focus()) });
  const drop = lock || !g.items.length ? null : el('button', { class: 'btn', onclick: () => moveTo(g.items.map((i) => i.id), STAY) }, '這格不收');
  const row = (it) => {
    const ext = it.name.includes('.') ? it.name.split('.').pop().slice(0, 5).toUpperCase() : '檔案';
    const pic = pics.get(it.id) || el('div', { class: 'pic k-' + it.kind }, ext);
    if (!pics.has(it.id) && (it.kind === 'image' || (onMac() && it.kind !== 'archive' && it.kind !== 'other'))) {
      pic.dataset.src = `/api/thumb?plan=${st.plan.id}&id=${it.id}`;
      thumbs.see.observe(pic);
    }
    const li = el('li', { class: 'file', draggable: true },
      el('input', { type: 'checkbox', value: String(it.id), 'aria-label': '勾選 ' + it.name, onchange: (e) => { e.target.checked ? st.picked.add(it.id) : st.picked.delete(it.id); sync(); } }),
      pic, el('div', {}, el('b', { class: newName(it) ? 'old' : '' }, clean ? it.rel : it.name), naming(it, () => li), it.about ? el('span', { class: 'why' }, '內容：' + it.about) : null, el('span', { class: 'why' }, (it.source === 'ai' ? 'AI：' : '') + it.reason)), el('div', { class: 'end' }, el('span', { class: 'size' }, size(it.size)), look(it)));
    li.addEventListener('dragstart', (e) => { e.dataTransfer.setData('text/plain', (st.picked.has(it.id) ? [...st.picked] : [it.id]).join(',')); e.dataTransfer.effectAllowed = 'move'; });
    return li;
  };
  // 彙整時照原本的資料夾分段，一眼看出是從哪裡收來的
  const head = (d) => {
    const part = g.items.filter((i) => dirOf(i) === d);
    return el('li', { class: 'src' }, el('b', {}, place(d)), el('span', { class: 'muted' }, `${num(part.length)} 個`),
      g.name === STAY ? null : el('button', { class: 'link', 'aria-label': `${place(d)} 的不收`, onclick: () => moveTo(part.map((i) => i.id), STAY) }, '這個資料夾的不收'));
  };
  let shown = 0, last = null;
  const more = (n) => {
    const part = g.items.slice(shown, shown + n);
    shown += part.length; tray.shown = shown;
    list.querySelector('.more')?.remove();
    for (const it of part) {
      if (gather && dirOf(it) !== last) { last = dirOf(it); list.append(head(last)); }
      list.append(row(it));
    }
    if (shown < g.items.length) list.append(el('li', { class: 'more file' }, el('button', { class: 'btn', style: 'grid-column:1/-1', onclick: () => more(PAGE) }, `再看 ${num(Math.min(PAGE, g.items.length - shown))} 個`)));
    sync();
  };
  const body = g.items.length ? list : el('div', { class: 'empty' }, el('p', {}, g.name === STAY ? '每個檔案都有抽屜了。' : '這格還是空的，把檔案拖進來。'));
  $('tray').replaceChildren(el('div', { class: 'trayhead' }, el('div', { class: 'row' }, name, drop), g.items.length ? el('div', { class: 'row' }, el('label', { class: 'check' }, all, cnt), sel) : null), body);
  if (g.items.length) more(first);
  list.scrollTop = at;
}

$('apply').onclick = async () => {
  const wrong = $('tray').querySelector('[aria-invalid]');
  if (wrong) { wrong.focus(); toast(wrong.dataset.why); return; }
  const moves = st.plan.items.filter((i) => i.drawer !== STAY || i.rename).map((i) => ({ id: i.id, drawer: i.drawer, name: newName(i) }));
  const kind = st.plan.kind, root = st.plan.root;
  const r = await work('正在收進抽屜', (_, job) => api('apply', { plan: st.plan.id, moves }, undefined, job), { cancel: false, flow: {} });
  if (r) { st.plan = null; st.at = root; finish(r, kind); }
};
function finish(r, kind) {
  st.batch = r.batch;
  st.scope = null; // 檔案換位置了，勾好的範圍要重新看
  $('done-title').textContent = r.moved ? (kind === 'clean' ? `${num(r.moved)} 個檔案移到「待清理」了` : kind === 'undo' ? `${num(r.moved)} 個檔案回到原位了` : r.drawers ? `${num(r.moved - r.stayed)} 個檔案收進 ${num(r.drawers)} 個抽屜了` : `改好 ${num(r.renamed)} 個檔名了`) : '沒有移動任何檔案';
  $('done-sub').textContent = kind === 'clean' && r.moved ? `確認用不到後，${onWin() ? '到檔案總管把「待清理」丟進資源回收筒並清空' : '到 Finder 把「待清理」丟進垃圾桶'}，最多騰出 ${size(r.bytes)}。` : kind === 'undo' || !r.moved ? '' : (r.renamed && r.drawers ? `改了 ${num(r.renamed)} 個檔名。` : '') + (kind === 'gather' ? '原本的資料夾都還在，搬空了也不會刪。' : '') + '不滿意的話可以全部復原，之後也能在「紀錄」裡復原。';
  $('done-fail').replaceChildren(...(r.failed.length ? [el('p', {}, `有 ${num(r.failed.length)} 個沒有搬：`), el('ul', { class: 'fails' }, ...r.failed.map((f) => el('li', {}, `${f.name}：${f.reason}`)))] : []));
  $('done-hold').hidden = kind !== 'clean' || !r.moved;
  $('done-hold').textContent = `在${finder()}顯示「待清理」`;
  $('done-undo').hidden = kind === 'undo' || !r.moved;
  show('done');
}
async function undo(batch) {
  const r = await work('正在放回原位', (_, job) => api('undo', { batch }, undefined, job), { cancel: false, flow: { back: true } });
  if (r) finish(r, 'undo');
}
$('done-hold').onclick = () => reveal(join(st.at, HOLD));
$('done-undo').onclick = () => undo(st.batch);
$('done-map').onclick = () => { const p = st.at || (st.map && st.map.path); if (p) openFolder(p); else show('home'); };

/* ---------- 紀錄 ---------- */
$('open-history').onclick = async () => {
  if (st.abort) return;
  let h;
  try { h = await api('history'); } catch (e) { toast(e.message); return; }
  $('his').replaceChildren(...(h.batches.length ? hisRows(h) : [el('p', {}, '還沒有整理過。每次搬動都會記在這裡，隨時可以復原。')]));
  $('d-history').showModal();
};
function hisRows({ batches, more }) {
  const rows = batches.map((b) => el('div', { class: 'his' },
    el('div', {}, el('p', {}, pretty(b.root)), el('p', { class: 'muted' }, `${new Date(b.time).toLocaleString('zh-TW', { dateStyle: 'medium', timeStyle: 'short' })}，${{ clean: '移到待清理', gather: '跨資料夾彙整' }[b.kind] || '整理'} ${num(b.moved)} 個`)),
    b.undone || !b.pending ? el('span', { class: 'muted' }, '已復原') : el('button', { class: 'btn', onclick: () => { $('d-history').close(); st.at = st.map ? st.map.path : ''; undo(b.id); } }, b.pending < b.moved ? `復原剩下 ${num(b.pending)} 個` : '復原'),
    b.kind === 'clean' && !b.undone && b.pending ? el('button', { class: 'link', onclick: async (e) => { const t = e.currentTarget; try { await api('reveal', { path: join(b.root, HOLD) }); } catch { t.textContent = '「待清理」已經不在那裡了'; } } }, `在${finder()}顯示「待清理」`) : null,
  ));
  if (more) rows.push(el('button', { class: 'btn', id: 'his-more', onclick: async (e) => {
    const btn = e.currentTarget;
    btn.disabled = true;
    try {
      const next = hisRows(await api('history?before=' + batches.at(-1).id));
      if (!btn.isConnected) return; // 等的時候關掉又重開了
      btn.replaceWith(...next);
      next[0].tabIndex = -1; next[0].focus(); // 按鈕不見了，焦點接到新的第一筆
    } catch (err) { btn.disabled = false; btn.textContent = `${err.message} 再按一次`; } // 對話框會蓋住提示列，所以寫在按鈕上
  } }, '看更早的紀錄'));
  return rows;
}

/* ---------- 設定 ---------- */
// drafts 記住每個服務打到一半的內容，切去看別的服務再回來還在，儲存時一起存。
// rev 用來丟掉過期的回覆：等清單或測試的時候，欄位已經改掉了。
let drafts = {}, cur = '';
const rev = { service: 0, any: 0 };
function stash() {
  const { baseURL, model, key, clearKey } = form(), f = st.info.settings.profiles[cur];
  if (baseURL !== f.baseURL || model !== f.model || key || clearKey) drafts[cur] = { provider: cur, baseURL, model, key, clearKey }; else delete drafts[cur];
}
function fillSettings(p) {
  const s = st.info.settings, f = s.profiles[p], d = drafts[p] || { ...f, key: '', clearKey: false };
  cur = p; rev.service++; rev.any++;
  $('s-provider').value = p;
  $('s-base-row').hidden = p === 'anthropic';
  $('s-base').value = d.baseURL; $('s-model').value = d.model; $('s-key').value = d.key;
  $('s-key').placeholder = f.hasKey ? '已存好，留空就沿用' : '';
  $('s-key-hint').textContent = p === 'anthropic' ? '用 ant auth login 登入過的話可以留空。金鑰只存在這台電腦。' : p === 'ollama' ? '本機模型通常不用填。' : p === 'deepseek' ? '金鑰只存在這台電腦。檔名會送到 DeepSeek，他們的隱私政策說資料存放在中國。' : '金鑰只存在這台電腦。換了服務網址就要重新填。';
  $('s-clear').checked = d.clearKey; $('s-clear-row').hidden = !f.hasKey;
  unpick('s-model'); fillPeek(p); say('');
}
// 型號欄位平常可以自己打字，拿到清單後換成選單。
// 不用 datalist：它會拿欄位裡的字去篩選，已經填好型號時，展開只剩那一個。
function unpick(id) { $(id + '-pick').hidden = true; $(id).hidden = false; $(id + '-label').htmlFor = id; }
function pick(id, models) {
  const box = $(id), sel = $(id + '-pick'), now = box.value.trim();
  sel.replaceChildren(
    ...(now ? [] : [el('option', { value: '' }, '請選一個')]),
    ...(now && !models.includes(now) ? [el('option', { value: now }, `${now}（不在清單裡）`)] : []),
    ...models.map((m) => el('option', { value: m }, m)),
    el('option', { value: '\n' }, '自己填…'));
  sel.value = now; box.hidden = true; sel.hidden = false; $(id + '-label').htmlFor = sel.id;
  sel.onchange = () => { if (sel.value === '\n') { unpick(id); box.focus(); box.select(); } else box.value = sel.value; };
}
function say(t, bad) { $('s-msg').textContent = t; $('s-msg').className = bad ? 'bad' : 'muted'; }
const form = () => ({ useAI: $('s-use').checked, still: !$('s-motion').checked, provider: $('s-provider').value, baseURL: $('s-base').value, model: $('s-model').value, key: $('s-key').value, clearKey: $('s-clear').checked, peekOut: $('s-peek-out').checked, peekModel: $('s-peek-model').value, noNews: !$('s-tell').checked });
// 內容給誰看：換了服務就回到只給本機，要傳出去得重新選
function fillPeek(p) {
  const s = st.info.settings, out = s.peekTo === p;
  $('s-peek-out').checked = out; $('s-peek-here').checked = !out;
  $('s-peek-out-text').textContent = `給上面選的服務（${PROVIDER[p]}）看，檔案開頭的文字和縮小的圖片會傳給它`;
  $('s-peek-model-row').hidden = out;
}
for (const r of document.getElementsByName('s-peek')) r.onchange = () => { $('s-peek-model-row').hidden = $('s-peek-out').checked; };
function syncPeek() {
  const s = st.info.settings, on = $('use-peek').checked, out = s.peekTo && s.peekTo === s.provider;
  $('peek-who').className = on && out ? 'warn' : 'muted';
  $('peek-who').textContent = !on ? (st.scope ? `勾選範圍裡的檔名、大小、日期和資料夾名稱會送給${s.provider === 'custom' ? '自訂服務' : ` ${PROVIDER[s.provider]}`}，不送檔案內容。` : '會送出檔名、大小、日期和子資料夾名稱，不送檔案內容。')
    : out ? `檔案開頭的文字和縮小的圖片${st.scope ? '，還有資料夾名稱，' : ''}會傳給 ${PROVIDER[s.provider]}。密碼、金鑰和設定檔不看。`
    : s.peekModel ? `由這台電腦上的 ${s.peekModel} 看內容和分抽屜，什麼都不會傳出去。一個檔案可能要好幾秒。密碼、金鑰和設定檔不看。`
    : '內容只給這台電腦上的模型看，但還沒選型號。';
  $('peek-set').hidden = !on || !!out || !!s.peekModel;
  syncNeed(); drawCost();
}
$('use-peek').onchange = syncPeek;
// 從設定回來時，畫面上已經勾好的要留著；只有剛在設定裡改過預設值才跟著變
function syncAI(was) {
  const s = st.info.settings;
  if (!was || was.useAI !== s.useAI) $('use-ai').checked = s.useAI;
  if (!was) $('use-peek').checked = s.peek;
  $('ai-more').hidden = !st.scope && !$('use-ai').checked; syncPeek();
  const f = s.profiles[s.provider];
  $('ai-name').textContent = f.need ? '還沒設定' : f.model || PROVIDER[s.provider];
  drawHome();
}
// 按下去之前就說會送出多少、大約多少錢。估不出來就老實說，不寫猜的金額
function drawCost() {
  const s = st.info.settings, m = st.map, on = (!!st.scope || $('use-ai').checked) && !lacking();
  const files = !m ? 0 : st.scope ? st.scope.rows.reduce((a, r) => a + (r.leaf && st.scope.on.has(r.i) ? r.files : 0), 0) : Math.min(m.loose, st.info.limits.items);
  $('cost').hidden = !on || !files;
  if ($('cost').hidden) return;
  // 內容給本機型號看的時候，分抽屜也是它做，什麼都不用付
  const out = $('use-peek').checked && s.peekTo === s.provider, local = $('use-peek').checked && !out && !!s.peekModel;
  const who = local ? 'ollama' : s.provider, model = local ? s.peekModel : s.profiles[who].model, x = Setup.info(who);
  const free = x?.free && !/cloud/i.test(model), usd = Setup.dollars(who, model, Setup.guess(files, out ? Math.min(files, st.info.limits.peek) : 0));
  $('cost-text').textContent = free ? '在這台電腦上跑，不用付錢。'
    : `這次會送出 ${num(files)} 個檔名，` + (usd === null ? `費用由${s.provider === 'custom' ? '你填的服務' : ` ${x.by || x.name} `}照用量收，這裡估不出來。` : `估計${usd < 0.01 ? '' : '大約 '}${Setup.money(usd)}${x.plan ? `，${x.plan}` : ''}。`);
  $('cost-link').hidden = free || !x?.bill;
  if (x?.bill) $('cost-link').href = x.bill;
}
/* ---------- 起始畫面和新版 ---------- */
function drawHome() {
  const s = st.info.settings, f = s.profiles[s.provider];
  $('home-ai').textContent = f.need ? '可以請 AI 看檔名幫忙判斷，會分得更貼近用途。不設定也能用，就照檔名和副檔名的規則分。' : `分抽屜時可以請 ${PROVIDER[s.provider]} 幫忙判斷，已經設定好了。平常只送檔名這類資訊，不送檔案內容。`;
  $('home-ai-go').textContent = f.need ? '設定 AI' : '看 AI 設定';
}
$('home-ai-go').onclick = () => { const s = st.info.settings; if (s.profiles[s.provider].need) Setup.open(); else openSettings(); };
const DOWNLOAD = 'https://github.com/tznthou/baizigui/releases/latest';
$('newer-go').href = $('s-newer').href = DOWNLOAD;
let news = null;
async function askNews(body = {}) { news = await api('update', body); drawNewer(); }
// 只在起始畫面提醒，整理到一半不打擾
function drawNewer() {
  $('newer').hidden = !news || !news.tell || st.info.settings.noNews || st.view !== 'home';
  if (!$('newer').hidden) $('newer-text').textContent = `有新版 ${news.latest}，你用的是 ${st.info.version}。`;
}
$('newer-drop').onclick = () => { askNews({ skip: news.latest }).catch((e) => toast(e.message)); $('pick').focus(); };
function drawVersion(checked) {
  $('s-version').textContent = `百子櫃 ${st.info.version}` + (news && news.newer ? `，有新版 ${news.latest}` : checked ? '，已經是最新版' : '');
  $('s-newer').hidden = !news || !news.newer;
}
$('s-check').onclick = async (e) => {
  const b = e.currentTarget;
  b.disabled = true; $('s-version').textContent = '正在問…';
  try { await askNews({ now: true }); drawVersion(true); } catch (err) { drawVersion(); $('s-version').textContent += `。${err.message}`; $('s-newer').hidden = false; } finally { b.disabled = false; }
};
// 沒設好就先說，不等分完才在小字裡提
function syncNeed() {
  const on = !!st.scope || $('use-ai').checked, need = on ? lacking() : '';
  $('ai-need').hidden = !need;
  $('ai-need-text').textContent = need ? `AI 還不能用：${PROVIDER[st.info.settings.provider]} ${need}。${st.scope ? '彙整要靠 AI 挑檔案，要先設定。' : '不想設定的話，把上面的勾拿掉，就用內建規則分。'}` : '';
}
// own 有給就照它決定要不要攤開自己填的欄位；沒給時，還沒設好的人先看到「一步一步設定」
function openSettings(own) {
  const s = st.info.settings, f = s.profiles[s.provider];
  $('s-own').open = own ?? !f.need;
  $('s-state').textContent = f.need ? 'AI 還沒設定好。不設定也能用，會改用內建規則分。' : `AI：${PROVIDER[s.provider]}${f.model ? `，${f.model}` : ''}`;
  $('s-guide').textContent = f.need ? '一步一步設定' : '一步一步重設';
  $('s-guide').className = f.need ? 'btn main' : 'btn';
  drawVersion(); $('s-tell').checked = !st.info.settings.noNews;
  drafts = {}; $('s-use').checked = st.info.settings.useAI; $('s-motion').checked = !st.info.settings.still; $('s-peek-model').value = st.info.settings.peekModel; unpick('s-peek-model'); fillSettings(own ? 'custom' : s.provider); $('d-settings').showModal();
  if (own) $('s-provider').focus();
}
$('open-settings').onclick = () => openSettings();
$('s-guide').onclick = () => { $('d-settings').close(); Setup.open(); };
$('peek-set').onclick = () => { openSettings(); $('s-peek-model').focus(); };
$('s-provider').onchange = (e) => { stash(); fillSettings(e.target.value); };
// 內容一改，「連線成功」就不算數；換了網址或金鑰，原本那份型號清單也不算數
for (const id of ['s-base', 's-key', 's-clear', 's-model', 's-model-pick', 's-peek-model', 's-peek-model-pick']) $(id).addEventListener('input', () => {
  rev.any++; say('');
  if (['s-base', 's-key', 's-clear'].includes(id)) { rev.service++; unpick('s-model'); }
});
$('use-ai').onchange = (e) => { $('ai-more').hidden = !e.target.checked; syncNeed(); drawCost(); };
async function tryAI(btn, kind, fn) {
  const mine = rev[kind], fresh = () => mine === rev[kind];
  btn.disabled = true; say('連線中…');
  try { await fn(fresh); } catch (e) { if (fresh()) say(e.message, true); } finally { btn.disabled = false; }
}
$('s-list').onclick = (e) => tryAI(e.currentTarget, 'service', async (fresh) => {
  const m = await api('models', form()) || [];
  if (!fresh()) return;
  if (m.length) pick('s-model', m); else unpick('s-model');
  say(m.length ? `有 ${num(m.length)} 個型號，在「型號」的選單裡挑。` : '這個服務沒有列出型號，請自己填。');
});
$('s-test').onclick = (e) => tryAI(e.currentTarget, 'any', async (fresh) => { await api('test', form()); if (fresh()) say('連線成功，可以用。'); });
$('s-peek-test').onclick = (e) => tryAI(e.currentTarget, 'any', async (fresh) => {
  const model = $('s-peek-model').value.trim(), base = st.info.settings.profiles.ollama.baseURL;
  if ($('s-peek-model-pick').hidden || !model) {
    const m = await api('models', { provider: 'ollama', baseURL: base }).catch(() => []) || [];
    if (!fresh()) return;
    if (m.length) pick('s-peek-model', m);
    if (!model) { say(m.length ? `Ollama 裡有 ${num(m.length)} 個型號，在選單裡挑。` : '連不上這台電腦的 Ollama，或裡面還沒有型號。', !m.length); return; }
  }
  const r = await api('eyes', { model });
  if (!fresh()) return;
  say(r.vision ? '可以用，圖片和文字都看得懂，內容不會離開這台電腦。' : '可以用，但只看得懂文字，圖片會照檔名分。');
});
$('set').onsubmit = async (e) => {
  e.preventDefault();
  const was = st.info.settings;
  stash();
  const others = Object.values(drafts).filter((d) => d.provider !== cur);
  try { st.info.settings = await api('settings', { ...form(), others }); syncAI(was); drawNewer(); $('d-settings').close(); } catch (err) { say(err.message, true); }
};
for (const b of document.querySelectorAll('[data-close]')) b.onclick = () => b.closest('dialog').close();

/* ---------- 開始 ---------- */
$('path').addEventListener('input', () => { $('path').dataset.typed = ''; });
$('path').addEventListener('blur', () => { delete $('path').dataset.typed; });
$('go').onsubmit = (e) => { e.preventDefault(); if ($('path').value.trim()) { delete $('path').dataset.typed; openFolder($('path').value); } };
let gone = false;
$('quit').onclick = async () => {
  try { await api('quit', {}); gone = true; document.body.replaceChildren(el('div', { class: 'done', style: 'flex:1' }, el('div', { class: 'donebox' }, el('h2', {}, '百子櫃已經結束'), el('p', {}, '記憶體已經還給電腦了，這個分頁可以關掉。')))); } catch (e) { toast(e.message); }
};
(async () => {
  $('v-home').querySelector('.deco').append(...['相片', '發票', '講義', '截圖', '合約', '影片', '安裝檔', '設計稿', '其他'].map((t) => el('div', { class: 'drawer' }, el('span', { class: 'tag' }, t))));
  try { await redeem(); st.info = await api('state'); } catch (e) { toast(e.message); return; }
  $('pref').value = st.info.settings.preference || ''; $('want').value = st.info.settings.want || '';
  $('places').replaceChildren(...st.info.places.map((p) => { const b = el('button', { onclick: () => openFolder(p.path) }, p.name); b.dataset.path = p.path; return b; }));
  syncAI();
  restore();
  askNews().catch(() => {}); // 問不到就算了，不打擾
  watch();
})();
// 讓服務知道畫面還開著。分頁開很多個時，服務只留兩條長連線，其他分頁改成每 30 秒報到一次。
async function watch() {
  const wait = (s) => new Promise((f) => setTimeout(f, s * 1000));
  for (let down = 0; !gone;) {
    try {
      const r = await fetch('/api/alive', { headers: { 'X-Baizi-Token': token } });
      if (r.status === 401) down = 3;
      else {
        down = 0;
        if (r.status === 204) { await wait(30); continue; }
        const rd = r.body.getReader();
        while (!(await rd.read()).done);
      }
    } catch { down++; }
    if (gone) return;
    if (down >= 3) { toast('百子櫃已經結束了，請重新打開 App。'); return; }
    await wait(2);
  }
}
