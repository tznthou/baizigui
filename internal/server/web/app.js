'use strict';
const $ = (id) => document.getElementById(id);
const KINDS = { image: '圖片與設計', media: '影片與音訊', document: '文件', archive: '壓縮與安裝', code: '程式與設定', other: '其他' };
const PROVIDER = { anthropic: 'Claude', openai: 'OpenAI', gemini: 'Gemini', deepseek: 'DeepSeek', ollama: 'Ollama', custom: '自訂服務' };
const VIEWS = ['home', 'busy', 'map', 'plan', 'done'];

const st = { info: null, root: '', map: null, plan: null, open: null, picked: new Set(), extra: [], batch: null, abort: null, view: 'home' };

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
function toast(msg) { $('toast-text').textContent = vis(msg); $('toast').hidden = false; }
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
  if (v === 'map') drawTiles();
}

/* 長工作：顯示進度、可取消，失敗就回到原本的畫面。
   flow 有值時同時播放檔案流動的動畫，工作做完會等它播完；隨時可以略過。 */
let jobs = 0;
async function work(text, fn, { cancel = true, flow = null } = {}) {
  const back = st.view === 'busy' ? 'home' : st.view;
  const job = `${Date.now()}-${++jobs}`;
  $('toast').hidden = true;
  $('busy-text').textContent = text;
  $('busy-sub').textContent = '';
  $('cancel').hidden = !cancel;
  $('skip').hidden = true;
  $('pulls').hidden = !!flow;
  $('flow-now').hidden = !flow;
  st.abort = new AbortController();
  show('busy');
  if (flow) Flow.open({ ...flow, still: st.info.settings.still });
  let seen = 0, asking = null;
  const ask = async () => {
    try {
      const p = await api(`progress?job=${job}&after=${seen}`);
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
      await asking;
      await ask();
      $('skip').hidden = false;
      await Flow.finish();
    }
    return r;
  } catch (e) {
    show(back);
    if (e.name !== 'AbortError') toast(e.message);
    return null;
  } finally {
    clearInterval(timer);
    if (flow) Flow.close();
    st.abort = null;
  }
}
$('skip').onclick = () => Flow.skip();
$('cancel').onclick = () => st.abort && st.abort.abort();

/* ---------- 空間圖 ---------- */
async function openFolder(path) {
  const m = await work('正在看這個資料夾', (s, job) => api('scan', { path }, s, job));
  if (!m) return;
  st.root = m.path;
  setMap(m);
  show('map');
}
let turn = 0;
async function enter(path) {
  const mine = ++turn;
  try {
    const m = await api('map?path=' + encodeURIComponent(path));
    if (mine !== turn || st.view !== 'map') return; // 等的時候已經點了別的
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
  $('path').value = pretty(m.path);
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
  $('loose').textContent = m.loose ? `這一層有 ${num(m.loose)} 個散落的檔案。子資料夾不會被動到。` : '這一層沒有散落的檔案，不用分了。';
  $('do-plan').disabled = !m.loose;
  $('readout').textContent = m.tiles.length ? '把游標移到色塊上看完整名稱，點資料夾可以走進去。' : '';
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
  const at = drawn === m ? [...box.children].indexOf(document.activeElement) : -1;
  drawn = m;
  const rects = layout(items, box.clientWidth, box.clientHeight);
  box.replaceChildren(...rects.map(([x, y, w, h], i) => {
    const t = items[i], open = t.dir && !t.pkg && !t.lock;
    const share = `${label(t)}，${size(t.size)}，占 ${Math.round((t.size / m.size) * 100)}%` + (t.dir ? `，${num(t.files || 0)} 個檔案` : '');
    const b = el('button', { class: `tile k-${t.kind}${open ? ' dir' : ''}${h < 64 || w < 60 ? ' small' : ''}`, 'aria-label': share });
    b.style.cssText = `left:${x + 1}px;top:${y + 1}px;width:${Math.max(0, w - 2)}px;height:${Math.max(0, h - 2)}px`;
    if (w < 24 || h < 24) b.style.padding = '0';
    if (w > 58 && h > 34) b.append(el('b', {}, t.name));
    if (w > 70 && h > 62) b.append(el('span', {}, size(t.size)));
    const tell = () => { $('readout').textContent = vis(share); };
    b.addEventListener('mouseenter', tell);
    b.addEventListener('focus', tell);
    b.addEventListener('click', () => (open ? enter(t.path) : tell()));
    if ((onMac() || onWin()) && t.path) b.addEventListener('dblclick', () => open || reveal(t.path));
    return b;
  }));
  if (at >= 0) box.children[at].focus({ preventScroll: true });
}
function drawTable() {
  const m = st.map;
  $('table').replaceChildren(el('table', {}, el('thead', {}, el('tr', {}, el('th', {}, '名稱'), el('th', {}, '種類'), el('th', { class: 'n' }, '檔案數'), el('th', { class: 'n' }, '大小'))),
    el('tbody', {}, ...m.tiles.map((t) => el('tr', {},
      el('td', {}, t.dir && !t.pkg && !t.lock ? el('button', { onclick: () => enter(t.path) }, t.name) : label(t) + (t.lock ? '（沒有權限讀）' : '')),
      el('td', {}, t.dir ? '資料夾' : KINDS[t.kind]), el('td', { class: 'n' }, t.dir || t.rest ? num(t.files || 0) : ''), el('td', { class: 'n' }, size(t.size)))))));
}
function mode(list) {
  $('as-map').setAttribute('aria-pressed', String(!list));
  $('as-list').setAttribute('aria-pressed', String(list));
  $('tiles').hidden = list; $('table').hidden = !list; $('readout').hidden = list;
  drawTiles();
}
$('as-map').onclick = () => mode(false);
$('as-list').onclick = () => mode(true);
let raf = 0;
new ResizeObserver(() => { cancelAnimationFrame(raf); raf = requestAnimationFrame(drawTiles); }).observe($('tiles'));
async function reveal(path) { try { await api('reveal', { path }); } catch (e) { toast(e.message); } }

/* ---------- 提案 ---------- */
const STAY = '';
async function makePlan(kind) {
  const path = st.map.path, useAI = $('use-ai').checked;
  const text = kind === 'clean' ? '正在比對檔案內容' : useAI ? '正在請 AI 判斷' : '正在分類';
  const r = await work(text, (s, job) => (kind === 'clean' ? api('clean', { path }, s, job) : api('plan', { path, useAI, preference: $('pref').value }, s, job)), { flow: {} });
  if (!r) return;
  st.plan = r.plan; st.picked.clear(); st.extra = [];
  const notes = [...r.plan.notes];
  if (r.aiError) notes.unshift(`${r.aiError}。沒判斷到的檔案先用內建規則分。`);
  else if (r.usage && r.usage.in) notes.push(`AI 用量：讀 ${num(r.usage.in)}、寫 ${num(r.usage.out)} 個 token。`);
  if (r.plan.truncated) notes.push(`一次最多處理 3,000 個檔案，還有 ${num(r.plan.truncated)} 個這次沒列出。`);
  if (r.plan.skipped) notes.push(`略過 ${num(r.plan.skipped)} 個還在下載、是捷徑或讀不到的項目。`);
  $('plan-note').textContent = vis(notes.join(' '));
  $('plan-note').hidden = !notes.length;
  if (!r.plan.items.length) {
    show('map');
    toast(kind === 'clean' ? '沒有找到重複的檔案或放很久的安裝檔，這裡很乾淨。' : '這一層沒有可以分的檔案。');
    return;
  }
  st.open = groups()[0].name;
  drawPlan();
  show('plan');
}
$('do-plan').onclick = () => makePlan('sort');
$('do-clean').onclick = () => makePlan('clean');
$('plan-back').onclick = () => show('map');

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
const title = (n) => (n === STAY ? '留在原地' : n);
const fold = (s) => s.normalize('NFC').toLowerCase();

function drawPlan() {
  const gs = groups(), clean = st.plan.kind === 'clean';
  if (!gs.some((g) => g.name === st.open)) st.open = gs[0].name;
  const moving = st.plan.items.filter((i) => i.drawer !== STAY), bytes = moving.reduce((s, i) => s + i.alloc, 0);
  $('plan-title').textContent = clean ? `找到 ${num(st.plan.items.length)} 個可以清掉的檔案` : `${num(st.plan.items.length)} 個檔案，這樣分好嗎？`;
  $('plan-sub').textContent = clean ? `會先移到「待清理」，不會刪除。確認用不到後，由你在${onWin() ? '檔案總管' : ' Finder '}刪掉。` : '點抽屜看內容，把檔案拖到別的抽屜就能改。';
  $('cabinet').replaceChildren(...gs.map((g) => {
    const isNew = g.name !== STAY && !st.plan.folders.includes(g.name) && !clean;
    const b = el('button', { class: 'drawer' + (g.name === STAY ? ' stay' : ''), 'aria-pressed': String(g.name === st.open), title: title(g.name), onclick: () => { st.open = g.name; st.picked.clear(); drawPlan(); } },
      el('span', { class: 'tag' }, title(g.name)), el('span', { class: 'num' }, `${num(g.items.length)} 個・${size(g.bytes)}`), isNew ? el('span', { class: 'new' }, '新抽屜') : null);
    b.dataset.drawer = g.name;
    b.addEventListener('dragover', (e) => { e.preventDefault(); b.classList.add('over'); });
    b.addEventListener('dragleave', () => b.classList.remove('over'));
    b.addEventListener('drop', (e) => { e.preventDefault(); b.classList.remove('over'); moveTo(dragIds(e), g.name); });
    return b;
  }), ...(clean ? [] : [el('button', { class: 'drawer add', onclick: addDrawer }, '＋ 加一個抽屜')]));
  drawTray(gs.find((g) => g.name === st.open));
  const n = new Set(moving.map((i) => i.drawer)).size;
  $('bar-text').textContent = moving.length ? (clean ? `會移動 ${num(moving.length)} 個檔案，刪掉後最多騰出 ${size(bytes)}。` : `會移動 ${num(moving.length)} 個檔案，其他留在原地。搬完可以復原。`) : '目前沒有要移動的檔案。';
  $('apply').textContent = clean ? '移到待清理' : `收進 ${num(n)} 個抽屜`;
  $('apply').disabled = !moving.length;
}
function dragIds(e) { return e.dataTransfer.getData('text/plain').split(',').map(Number).filter(Boolean); }
function moveTo(ids, drawer) {
  const set = new Set(ids);
  for (const it of st.plan.items) if (set.has(it.id)) it.drawer = drawer;
  st.picked.clear();
  drawPlan();
}
function checkName(raw, self) {
  const n = raw.trim().normalize('NFC');
  if (!n) return [null, '抽屜要有名稱'];
  if (n.startsWith('.') || /[/\\:]/.test(n)) return [null, '抽屜名稱不能用句點開頭，也不能有斜線、反斜線或冒號'];
  if (n.startsWith('~')) return [null, '抽屜名稱不能用 ~ 開頭'];
  if (onWin() && (/[<>"|?*]/.test(n) || n.endsWith('.') || /^(con|prn|aux|nul|(com|lpt)[0-9])\s*(\.|$)/i.test(n))) return [null, 'Windows 不准這個名稱：不能有 < > " | ? *，結尾不能是句點，也不能是 CON、NUL 這類保留名稱'];
  if (n === title(STAY)) return [null, '「留在原地」是保留名稱，換一個吧'];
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
function rename(from, raw) {
  const [to, bad] = checkName(raw, from);
  if (bad) { toast(bad); drawPlan(); return; }
  if (to === from) return;
  for (const it of st.plan.items) if (it.drawer === from) it.drawer = to;
  st.extra = st.extra.map((x) => (x === from ? to : x));
  st.open = to;
  drawPlan();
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
  const lock = g.name === STAY || clean;
  const name = lock ? el('h3', {}, title(g.name))
    : el('input', { class: 'name', value: g.name, 'aria-label': '抽屜名稱', maxlength: '40', onchange: (e) => rename(g.name, e.target.value), onkeydown: (e) => { if (e.key === 'Enter' && !e.isComposing) e.target.blur(); } });
  const drop = lock || !g.items.length ? null : el('button', { class: 'btn', onclick: () => moveTo(g.items.map((i) => i.id), STAY) }, '這格不收');
  const row = (it) => {
    const ext = it.name.includes('.') ? it.name.split('.').pop().slice(0, 5).toUpperCase() : '檔案';
    const pic = el('div', { class: 'pic k-' + it.kind }, ext);
    if (it.kind === 'image' || (onMac() && it.kind !== 'archive' && it.kind !== 'other')) {
      pic.dataset.src = `/api/thumb?plan=${st.plan.id}&id=${it.id}`;
      thumbs.see.observe(pic);
    }
    const li = el('li', { class: 'file', draggable: true },
      el('input', { type: 'checkbox', value: String(it.id), 'aria-label': '勾選 ' + it.name, onchange: (e) => { e.target.checked ? st.picked.add(it.id) : st.picked.delete(it.id); sync(); } }),
      pic, el('div', {}, el('b', {}, clean ? it.rel : it.name), el('span', { class: 'why' }, (it.source === 'ai' ? 'AI：' : '') + it.reason)), el('span', { class: 'size' }, size(it.size)));
    li.addEventListener('dragstart', (e) => { e.dataTransfer.setData('text/plain', (st.picked.has(it.id) ? [...st.picked] : [it.id]).join(',')); e.dataTransfer.effectAllowed = 'move'; });
    return li;
  };
  let shown = 0;
  const more = () => {
    const part = g.items.slice(shown, shown + PAGE);
    shown += part.length;
    list.querySelector('.more')?.remove();
    list.append(...part.map(row));
    if (shown < g.items.length) list.append(el('li', { class: 'more file' }, el('button', { class: 'btn', style: 'grid-column:1/-1', onclick: more }, `再看 ${num(Math.min(PAGE, g.items.length - shown))} 個`)));
    sync();
  };
  const body = g.items.length ? list : el('div', { class: 'empty' }, el('p', {}, g.name === STAY ? '每個檔案都有抽屜了。' : '這格還是空的，把檔案拖進來。'));
  $('tray').replaceChildren(el('div', { class: 'trayhead' }, el('div', { class: 'row' }, name, drop), g.items.length ? el('div', { class: 'row' }, el('label', { class: 'check' }, all, cnt), sel) : null), body);
  if (g.items.length) more();
}

$('apply').onclick = async () => {
  const moves = st.plan.items.filter((i) => i.drawer !== STAY).map((i) => ({ id: i.id, drawer: i.drawer }));
  const kind = st.plan.kind;
  const r = await work('正在收進抽屜', (_, job) => api('apply', { plan: st.plan.id, moves }, undefined, job), { cancel: false, flow: {} });
  if (r) finish(r, kind);
};
function finish(r, kind) {
  st.batch = r.batch;
  $('done-title').textContent = r.moved ? (kind === 'clean' ? `${num(r.moved)} 個檔案移到「待清理」了` : kind === 'undo' ? `${num(r.moved)} 個檔案回到原位了` : `${num(r.moved)} 個檔案收進 ${num(r.drawers)} 個抽屜了`) : '沒有移動任何檔案';
  $('done-sub').textContent = kind === 'clean' && r.moved ? `確認用不到後，${onWin() ? '到檔案總管把「待清理」丟進資源回收筒並清空' : '到 Finder 把「待清理」丟進垃圾桶'}，最多騰出 ${size(r.bytes)}。` : kind === 'undo' || !r.moved ? '' : '不滿意的話可以全部復原，之後也能在「紀錄」裡復原。';
  $('done-fail').replaceChildren(...(r.failed.length ? [el('p', {}, `有 ${num(r.failed.length)} 個沒有搬：`), el('ul', { class: 'fails' }, ...r.failed.map((f) => el('li', {}, `${f.name}：${f.reason}`)))] : []));
  $('done-undo').hidden = kind === 'undo' || !r.moved;
  show('done');
}
async function undo(batch) {
  const r = await work('正在放回原位', (_, job) => api('undo', { batch }, undefined, job), { cancel: false, flow: { back: true } });
  if (r) finish(r, 'undo');
}
$('done-undo').onclick = () => undo(st.batch);
$('done-map').onclick = () => (st.map ? openFolder(st.map.path) : show('home'));

/* ---------- 紀錄 ---------- */
$('open-history').onclick = async () => {
  if (st.abort) return;
  let h;
  try { h = await api('history'); } catch (e) { toast(e.message); return; }
  $('his').replaceChildren(...(h.length ? h.map((b) => el('div', { class: 'his' },
    el('div', {}, el('p', {}, pretty(b.root)), el('p', { class: 'muted' }, `${new Date(b.time).toLocaleString('zh-TW', { dateStyle: 'medium', timeStyle: 'short' })}，${b.kind === 'clean' ? '移到待清理' : '分抽屜'} ${num(b.moved)} 個`)),
    b.undone || !b.pending ? el('span', { class: 'muted' }, '已復原') : el('button', { class: 'btn', onclick: () => { $('d-history').close(); undo(b.id); } }, b.pending < b.moved ? `復原剩下 ${num(b.pending)} 個` : '復原'),
  )) : [el('p', {}, '還沒有整理過。每次搬動都會記在這裡，隨時可以復原。')]));
  $('d-history').showModal();
};

/* ---------- 設定 ---------- */
function fillSettings(p) {
  const s = st.info.settings, f = s.profiles[p];
  $('s-provider').value = p;
  $('s-base-row').hidden = p === 'anthropic';
  $('s-base').value = f.baseURL; $('s-model').value = f.model; $('s-key').value = '';
  $('s-key').placeholder = f.hasKey ? '已存好，留空就沿用' : '';
  $('s-key-hint').textContent = p === 'anthropic' ? '用 ant auth login 登入過的話可以留空。金鑰只存在這台電腦。' : p === 'ollama' ? '本機模型通常不用填。' : p === 'deepseek' ? '金鑰只存在這台電腦。檔名會送到 DeepSeek，他們的隱私政策說資料存放在中國。' : '金鑰只存在這台電腦。換了服務網址就要重新填。';
  $('s-clear').checked = false; $('s-clear-row').hidden = !f.hasKey;
  $('s-models').replaceChildren(); say('');
}
function say(t, bad) { $('s-msg').textContent = t; $('s-msg').className = bad ? 'bad' : 'muted'; }
const form = () => ({ useAI: $('s-use').checked, still: !$('s-motion').checked, provider: $('s-provider').value, baseURL: $('s-base').value, model: $('s-model').value, key: $('s-key').value, clearKey: $('s-clear').checked });
function syncAI() {
  const s = st.info.settings;
  $('use-ai').checked = s.useAI; $('ai-more').hidden = !s.useAI;
  $('ai-name').textContent = s.profiles[s.provider].model || PROVIDER[s.provider];
}
$('open-settings').onclick = () => { $('s-use').checked = st.info.settings.useAI; $('s-motion').checked = !st.info.settings.still; fillSettings(st.info.settings.provider); $('d-settings').showModal(); };
$('s-provider').onchange = (e) => fillSettings(e.target.value);
$('use-ai').onchange = (e) => { $('ai-more').hidden = !e.target.checked; };
async function tryAI(btn, fn) {
  btn.disabled = true; say('連線中…');
  try { await fn(); } catch (e) { say(e.message, true); } finally { btn.disabled = false; }
}
$('s-list').onclick = (e) => tryAI(e.currentTarget, async () => {
  const m = await api('models', form()) || [];
  $('s-models').replaceChildren(...m.map((x) => el('option', { value: x })));
  say(m.length ? `有 ${num(m.length)} 個型號，點型號欄位挑一個。` : '這個服務沒有列出型號，請自己填。');
});
$('s-test').onclick = (e) => tryAI(e.currentTarget, async () => { await api('test', form()); say('連線成功，可以用。'); });
$('set').onsubmit = async (e) => {
  e.preventDefault();
  try { st.info.settings = await api('settings', form()); syncAI(); $('d-settings').close(); } catch (err) { say(err.message, true); }
};
for (const b of document.querySelectorAll('[data-close]')) b.onclick = () => b.closest('dialog').close();

/* ---------- 開始 ---------- */
$('go').onsubmit = (e) => { e.preventDefault(); if (!st.abort && $('path').value.trim()) openFolder($('path').value); };
let gone = false;
$('quit').onclick = async () => {
  try { await api('quit', {}); gone = true; document.body.replaceChildren(el('div', { class: 'done', style: 'flex:1' }, el('div', { class: 'donebox' }, el('h2', {}, '百子櫃已經結束'), el('p', {}, '記憶體已經還給電腦了，這個分頁可以關掉。')))); } catch (e) { toast(e.message); }
};
(async () => {
  $('v-home').querySelector('.deco').append(...['相片', '發票', '講義', '截圖', '合約', '影片', '安裝檔', '設計稿', '其他'].map((t) => el('div', { class: 'drawer' }, el('span', { class: 'tag' }, t))));
  try { await redeem(); st.info = await api('state'); } catch (e) { toast(e.message); return; }
  if (onWin()) $('path').placeholder = `輸入資料夾路徑，例如 ${st.info.home}\\Downloads`;
  $('pref').value = st.info.settings.preference || '';
  $('places').replaceChildren(...st.info.places.map((p) => { const b = el('button', { onclick: () => st.abort || openFolder(p.path) }, p.name); b.dataset.path = p.path; return b; }));
  syncAI();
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
