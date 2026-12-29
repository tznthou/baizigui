'use strict';
/* 檔案流動的動畫：左邊是散落的檔案堆，右邊是抽屜櫃。
   只播伺服器回報過的事，所以看到幾個檔案進抽屜，就是真的分了或搬了幾個。 */
const Flow = (() => {
  const W = 46, H = 32, CAP = 120, SLOTS = 12, FLY = 560;
  const REST = '其他抽屜';
  const quiet = matchMedia('(prefers-reduced-motion: reduce)');
  const box = document.getElementById('flow'), cv = box.querySelector('canvas'), cx = cv.getContext('2d');
  const cab = box.querySelector('.cabinet'), heap = box.querySelector('.heap'), left = box.querySelector('.heap b');
  const now = document.getElementById('flow-now');
  let S = null;

  // 固定的亂數，同一堆檔案每次畫出來都一樣
  const rnd = (i) => { const x = Math.sin(i * 127.1 + 11.7) * 43758.5453; return x - Math.floor(x); };
  // 落點在抽屜的把手附近，不蓋住名稱和數字
  const mid = (el) => { const a = el.getBoundingClientRect(), b = box.getBoundingClientRect(); return [a.left - b.left + a.width / 2, a.top - b.top + a.height * 0.8]; };

  function open({ back = false, still = false } = {}) {
    close();
    S = { back, still: still || quiet.matches, total: 0, gone: 0, k: 0, stay: {}, heap: [], used: 0, slots: new Map(), queue: [], air: [], gap: 40, next: 0, end: null, idle: 0, raf: 0, guard: 0 };
    cab.replaceChildren(); now.textContent = ''; left.textContent = '';
    box.hidden = false;
    fit();
    if (!S.still) S.raf = requestAnimationFrame(tick);
  }
  function close() {
    if (!S) return;
    cancelAnimationFrame(S.raf); clearTimeout(S.guard);
    if (S.end) S.end();
    S = null; box.hidden = true;
    cv.width = cv.height = 0; // 放掉畫布的記憶體
  }

  const colors = {};
  function fit() {
    if (!S) return;
    const css = getComputedStyle(document.documentElement);
    for (const k of Object.keys(KINDS)) colors[k] = css.getPropertyValue('--k-' + k).trim();
    colors.ink = css.getPropertyValue('--ink').trim();
    const d = Math.min(devicePixelRatio || 1, 2);
    if (!S.still) { cv.width = box.clientWidth * d; cv.height = box.clientHeight * d; cx.setTransform(d, 0, 0, d, 0, 0); }
    const r = heap.getBoundingClientRect(), b = box.getBoundingClientRect();
    S.area = [r.left - b.left + 14, r.top - b.top + 44, r.width - 28 - W, r.height - 58 - H];
    S.heap.forEach((c) => place(c));
    for (const s of S.slots.values()) s.at = mid(s.el);
  }
  // 檔案堆：用分布均勻的數列決定位置，幾個檔案都攤得開，看起來仍是散的
  function place(c) {
    const [x, y, w, h] = S.area;
    c.x = x + W / 2 + ((0.5 + c.i * 0.7549) % 1) * w;
    c.y = y + H / 2 + ((0.5 + c.i * 0.5698) % 1) * h;
    c.r = (rnd(c.i + 900) - 0.5) * 0.5;
  }
  function drop(kind) { const c = { i: S.used++ % CAP, kind }; place(c); S.heap.push(c); return c; }

  function pile(kinds) {
    if (!S || S.k || S.back) return;
    for (const n of Object.values(kinds)) S.total += n;
    S.k = Math.max(1, Math.ceil(S.total / CAP));
    S.stay = { ...kinds };
    const all = [];
    for (const [k, n] of Object.entries(kinds)) for (let i = 0; i < Math.ceil(n / S.k); i++) all.push(k);
    all.map((k, i) => [rnd(i + 77), k]).sort((a, b) => a[0] - b[0]).forEach(([, k]) => drop(k));
    count();
  }
  function count() { left.textContent = S.back ? `放回 ${num(S.gone)} 個` : S.total ? `${num(S.total - S.gone)} 個` : ''; }

  function slot(name) {
    let s = S.slots.get(name);
    if (s) return s;
    if (S.slots.size >= SLOTS - 1 && name !== REST) return slot(REST);
    const tag = el('span', { class: 'tag' }, name), n = el('span', { class: 'num' }, '');
    s = { el: el('div', { class: 'drawer' }, tag, n), num: n, n: 0, until: 0 };
    S.slots.set(name, s);
    cab.append(s.el);
    for (const x of S.slots.values()) x.at = mid(x.el);
    return s;
  }

  function add(events) {
    if (!S) return;
    const go = events.filter((e) => e.d);
    if (!go.length) return;
    if (S.back) { S.total += go.length; S.k = Math.max(1, Math.ceil(S.total / CAP)); } else if (!S.k) S.k = Math.max(1, Math.ceil(go.length / CAP));
    // 檔案多的抽屜先排，位置不夠時才輪不到它進「其他抽屜」
    const size = new Map();
    for (const e of go) size.set(e.d, (size.get(e.d) || 0) + 1);
    for (const [d] of [...size].sort((a, b) => b[1] - a[1])) slot(d);
    const part = new Map(), out = [];
    for (const e of go) {
      const key = e.k + '\n' + e.d;
      const c = part.get(key) || { ...e, count: 0 };
      c.name = e.n; c.count++;
      part.set(key, c);
      if (c.count >= S.k) { out.push(c); part.delete(key); }
    }
    out.push(...part.values());
    if (S.still) { for (const c of out) { leave(c); land(c); } paint(); return; }
    S.queue.push(...out);
    S.gap = Math.min(60, 1500 / S.queue.length);
  }

  // 從堆裡拿一片同種類的出來；堆裡沒有剛好的就從中間飛
  function leave(c) {
    if (S.back) { slot(c.d).until = Infinity; return slot(c.d).at; }
    S.gone += c.count;
    S.stay[c.k] = Math.max(0, (S.stay[c.k] || 0) - c.count);
    let from = null, same = S.heap.filter((x) => x.kind === c.k).length;
    while (same > Math.ceil(S.stay[c.k] / S.k)) {
      const i = S.heap.findLastIndex((x) => x.kind === c.k);
      from = from || S.heap[i];
      S.heap.splice(i, 1); same--;
    }
    const [x, y, w, h] = S.area;
    return from ? [from.x, from.y, from.r] : [x + w / 2, y + h / 2, 0];
  }
  function land(c) {
    const s = slot(c.d);
    s.n += c.count; s.dirty = true;
    if (S.back) S.gone += c.count;
  }
  function paint() {
    for (const s of S.slots.values()) if (s.dirty) { s.num.textContent = `${S.back ? '拿出 ' : ''}${num(s.n)} 個`; s.dirty = false; }
    count();
  }

  function chip(x, y, r, k, kind, ext, fat, a) {
    cx.save();
    cx.translate(x, y); cx.rotate(r); cx.scale(k, k); cx.globalAlpha = a;
    if (fat) { cx.fillStyle = colors[kind]; cx.globalAlpha = a * 0.55; cx.fillRect(-W / 2 + 4, -H / 2 - 4, W, H); cx.globalAlpha = a; }
    cx.fillStyle = colors[kind] || colors.other;
    cx.fillRect(-W / 2, -H / 2, W, H);
    cx.strokeStyle = 'rgb(248 251 251 / .85)'; cx.lineWidth = 1; cx.strokeRect(-W / 2, -H / 2, W, H);
    if (ext) {
      cx.fillStyle = kind === 'document' || kind === 'archive' || kind === 'code' ? '#fff' : colors.ink;
      cx.font = '600 12px "PingFang TC", "Noto Sans TC", sans-serif'; cx.textAlign = 'center'; cx.textBaseline = 'middle';
      cx.fillText(ext, 0, 1);
    }
    cx.restore();
  }
  const ext = (n) => (n.includes('.') ? vis(n.split('.').pop()).slice(0, 4).toUpperCase() : '');

  function tick(t) {
    if (!S) return;
    S.raf = requestAnimationFrame(tick);
    while (S.queue.length && t >= S.next) {
      const c = S.queue.shift(), p = leave(c);
      S.air.push({ c, from: [p[0], p[1]], r: p[2] || 0, t, bend: 40 + rnd(S.air.length + t) * 70, e: ext(c.n) });
      if (t - (S.said || 0) > 110 || !S.queue.length) { now.textContent = vis(S.back ? `${c.name} 從「${c.d}」放回原位` : `${c.name} 放進「${c.d}」`); S.said = t; }
      S.next = Math.max(S.next + S.gap, t - 40);
    }
    // 沒有檔案在飛的時候（等 AI 回覆），放慢重畫，不白白耗電
    const busy = S.air.length || S.queue.length;
    if (!busy && !S.end && t - S.idle < 60) return;
    S.idle = t;
    cx.clearRect(0, 0, box.clientWidth, box.clientHeight);
    for (const c of S.heap) chip(c.x, c.y - (busy || S.back ? 0 : 5 * Math.max(0, Math.sin(t / 420 - c.x / 45)) ** 4), c.r, 1, c.kind, '', S.k > 1, 1);
    S.air = S.air.filter((f) => {
      const p = Math.min(1, (t - f.t) / FLY), q = p < 0.5 ? 4 * p ** 3 : 1 - (-2 * p + 2) ** 3 / 2;
      if (!f.to) { const h = S.back ? drop(f.c.k) : null; if (h) S.heap.pop(); f.slot = h; f.to = h ? [h.x, h.y] : slot(f.c.d).at; }
      const [x0, y0] = f.from, [x1, y1] = f.to, mx = (x0 + x1) / 2, my = Math.min(y0, y1) - f.bend;
      const s = slot(f.c.d);
      if (S.back ? p < 0.35 : p > 0.55) s.until = t + 200;
      if (p >= 1) { land(f.c); if (f.slot) { S.heap.push(f.slot); if (S.heap.length > CAP) S.heap.shift(); } return false; }
      const u = 1 - q;
      chip(u * u * x0 + 2 * u * q * mx + q * q * x1, u * u * y0 + 2 * u * q * my + q * q * y1, f.r * u, S.back ? 0.7 + 0.3 * q : 1 - 0.3 * q, f.c.k, f.e, f.c.count > 1, S.back ? Math.min(1, p * 6) : Math.min(1, (1 - p) * 6));
      return true;
    });
    for (const s of S.slots.values()) { if (s.until === Infinity) s.until = t + 200; s.el.classList.toggle('in', s.until > t); }
    paint();
    if (S.end && !S.air.length && !S.queue.length) { const f = S.end; S.end = null; S.guard = setTimeout(f, 320); }
  }

  // 把還沒飛的飛完。分頁在背景、使用者按略過，或畫面卡住時，直接跳到結果。
  function finish() {
    if (!S || S.still || (!S.queue.length && !S.air.length)) return Promise.resolve();
    return new Promise((ok) => {
      const done = () => { document.removeEventListener('visibilitychange', peek); clearTimeout(late); ok(); };
      const peek = () => { if (document.hidden) skip(); };
      const late = setTimeout(done, 5000);
      S.end = done;
      document.addEventListener('visibilitychange', peek);
      peek();
    });
  }
  function skip() { if (S && S.end) { const f = S.end; S.end = null; f(); } }
  new ResizeObserver(fit).observe(box);
  return { open, close, pile, add, finish, skip };
})();
