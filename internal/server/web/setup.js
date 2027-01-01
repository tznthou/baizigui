'use strict';
/* 一步一步設定 AI：挑服務、拿金鑰、挑型號。
   連線、金鑰和網址的規則都在伺服器，這裡只負責帶路；試成功了才存。 */
const Setup = (() => {
  // 金鑰頁面的網址 2026-12-30 對過各家文件
  // 價目 [讀, 寫]，每一百萬個 token 幾美元，2026-12-30 對過各家官方的價目表。有好幾種價錢的取高的，寧可多估。
  // 價錢常常改，所以沒列到的型號和放太久的價目都不報金額，只給價目表的連結。
  const PRICED = Date.parse('2026-12-30'), STALE = 180 * 86400e3;
  const SERVICES = {
    anthropic: { name: 'Claude', by: 'Anthropic', tell: '檔名會傳給 Anthropic。要申請金鑰，照用量付費。', keys: 'https://platform.claude.com/keys/api-keys',
      how: ['登入後按「Create key」，取個名字。先問要連到哪裡的話，選「Somewhere else」；「Scope」選一個工作區。', '金鑰只會顯示一次，複製起來貼到下面。', '還沒買過額度的話，要先在同一個網站買，金鑰才能用。'], save: '想省錢，可以改成名稱裡有 sonnet 或 haiku 的。',
      host: 'api.anthropic.com', bill: 'https://platform.claude.com/docs/en/about-claude/pricing', price: { 'claude-fable-5-2': [8, 40], 'claude-opus-5-6': [4, 20], 'claude-opus-5-5': [4, 20], 'claude-sonnet-5-6': [2, 10], 'claude-sonnet-5-5': [2, 10], 'claude-haiku-5-5': [0.1, 0.5], 'claude-haiku-4-5': [1, 5] } },
    openai: { name: 'OpenAI', by: 'OpenAI', tell: '檔名會傳給 OpenAI。要申請金鑰，照用量付費。', keys: 'https://platform.openai.com/api-keys', best: /^gpt-(\d+(?:\.\d+)?)-(?:luna|mini)$/,
      how: ['登入後按「Create new secret key」。', '金鑰只會顯示一次，複製起來貼到下面。', '還沒儲值的話，要先在同一個網站儲值，金鑰才能用。ChatGPT 的月費不能抵。'],
      host: 'api.openai.com', bill: 'https://developers.openai.com/api/docs/pricing', price: { 'gpt-6.3-astra': [8, 40], 'gpt-6.2-sol': [2, 10], 'gpt-6.1-terra': [1, 5], 'gpt-6-luna': [0.1, 0.5] } },
    gemini: { name: 'Google Gemini', by: 'Google', tell: '檔名會傳給 Google。要用 Google 帳號申請金鑰。有免費方案，但用免費方案時，Google 會拿送出的內容改進產品。', keys: 'https://aistudio.google.com/api-keys', best: /^gemini-(\d+(?:\.\d+)?)-flash$/,
      how: ['用 Google 帳號登入，同意條款。', '第一次用會自動幫你建好一把金鑰，複製起來貼到下面。沒看到的話，按建立金鑰的按鈕。'],
      host: 'generativelanguage.googleapis.com', bill: 'https://ai.google.dev/gemini-api/docs/pricing', plan: '用免費方案就不用付', price: { 'gemini-3.8-flash': [1.5, 7.5], 'gemini-3.6-flash': [1.5, 7.5], 'gemini-3.5-flash-lite': [0.3, 2.5], 'gemini-3.1-flash-lite': [0.25, 1.5], 'gemini-3.1-pro-preview': [2, 12] } },
    deepseek: { name: 'DeepSeek', by: 'DeepSeek', tell: '檔名會傳給 DeepSeek，他們的隱私政策說資料存放在中國。要申請金鑰，照用量付費。', keys: 'https://platform.deepseek.com/api_keys',
      how: ['登入後按「Create new API key」。', '複製金鑰，貼到下面。', '還沒儲值的話，要先在同一個網站儲值，金鑰才能用。'],
      host: 'api.deepseek.com', bill: 'https://api-docs.deepseek.com/quick_start/pricing', price: { 'deepseek-flash': [0.3, 1.2], 'deepseek-v4-pro': [1.32, 3.96] } },
    ollama: { name: 'Ollama', tell: '在這台電腦上跑，檔名不會傳出去，也不用付錢。要下載好幾 GB 的型號，而且比較占記憶體。', keys: 'https://ollama.com/download', free: true,
      how: ['下載 Ollama，安裝好並打開它。', '在它挑型號的地方搜尋 qwen3-vl:4b 並選它，隨便送出一句話，就會開始下載。', '下載好了再回來按「下一步」。'] },
  };
  // 某個服務的某個型號，讀寫這麼多 token 要幾美元；不知道就回 null。換了網址的不算，那是別人在收錢
  function dollars(id, model, usage) {
    const x = SERVICES[id], p = x?.price && Object.hasOwn(x.price, model) ? x.price[model] : null;
    if (!p || Date.now() - PRICED > STALE || !official(id)) return null;
    return (usage.in * p[0] + usage.out * p[1]) / 1e6;
  }
  function official(id) {
    try { return id === 'anthropic' || new URL(st.info.settings.profiles[id].baseURL).host === SERVICES[id].host; } catch { return false; }
  }
  // 分這麼多檔案大概要讀寫多少。還沒用真的 AI 對過，所以抓得寬：每批的說明和思考、每個檔案的檔名和編號都算進去。
  // seen 是連內容也要看的檔案數。一批幾個由伺服器說，和真的送出去的一樣。
  function guess(files, seen = 0) {
    const { chunk, readChunk } = st.info.limits, n = Math.ceil(files / chunk), k = Math.ceil(seen / readChunk);
    return { in: n * 1600 + files * 70 + k * 1000 + seen * 2500, out: n * 1500 + files * 25 + k * 1500 + seen * 100 };
  }
  // 往上取到兩位有效數字，不讓人以為很精準
  function money(usd) {
    if (usd < 0.01) return '不到 0.01 美元';
    const d = 10 ** (Math.floor(Math.log10(usd)) - 1);
    return `${Number((Math.ceil(usd / d - 1e-9) * d).toPrecision(2))} 美元`;
  }
  const box = $('d-ai'), LAST = 3;
  let step = 1, who = '', turn = 0, skip = null;
  const ours = () => SERVICES[who];
  const prof = () => st.info.settings.profiles[who];
  const local = () => who === 'ollama';
  const full = (t) => t.replace(/。$/, '') + '。';
  function note(t, bad) { $('w-msg').textContent = t; $('w-msg').className = bad ? 'bad' : 'muted'; }
  // 換步驟、關掉視窗或改了內容之後，晚到的回覆就不算數
  const fresh = () => { const mine = ++turn; return () => mine === turn && box.open; };

  function open({ from = null } = {}) {
    skip = from; who = SERVICES[st.info.settings.provider] ? st.info.settings.provider : 'anthropic';
    $('w-key').value = '';
    $('w-list').replaceChildren(...Object.entries(SERVICES).map(([id, x]) => el('label', { class: 'check' },
      el('input', { type: 'radio', name: 'w-who', value: id, checked: id === who, onchange: () => { who = id; } }),
      el('span', {}, el('b', {}, x.name), el('small', {}, x.tell)))));
    go(1);
    if (!box.open) box.showModal();
    $('w-list').querySelector(':checked').focus();
  }
  function go(n) {
    turn++; step = n; note('');
    for (let i = 1; i <= LAST; i++) $('w' + i).hidden = i !== n;
    $('w-step').textContent = `第 ${n} 步，共 ${LAST} 步`;
    $('w-back').hidden = n === 1; $('w-next').disabled = false;
    $('w-skip').hidden = n !== 1 || !skip;
    $('w-next').textContent = n === LAST ? '試試看並儲存' : '下一步';
    if (n === 2) {
      $('w2-title').textContent = local() ? '裝好 Ollama' : `到 ${ours().by} 拿一把金鑰`;
      $('w-link').textContent = local() ? '打開 Ollama 的下載頁' : `打開 ${ours().by} 的金鑰頁面`;
      $('w-link').href = ours().keys;
      $('w-how').replaceChildren(...ours().how.map((t) => el('li', {}, t)));
      $('w-key-row').hidden = local();
      $('w-key').placeholder = prof().hasKey ? '已存好，留空就沿用' : '';
    }
    box.scrollTop = 0;
  }
  const ask = (model) => ({ provider: who, baseURL: prof().baseURL, model, key: local() ? '' : $('w-key').value });
  function best(models) {
    const now = prof().model, top = models.map((m) => [m, ours().best?.exec(m)]).filter((x) => x[1]).sort((a, b) => b[1][1].localeCompare(a[1][1], 'en', { numeric: true }))[0];
    return models.includes(now) ? now : top ? top[0] : models.length === 1 ? models[0] : '';
  }
  async function list() {
    const ok = fresh();
    $('w-next').disabled = true; note('連線中…');
    try {
      const m = await api('models', ask(prof().model)) || [];
      if (!ok()) return;
      if (!m.length) { note(local() ? 'Ollama 裡還沒有型號。先照上面的步驟下載一個。' : '這把金鑰可以用，但服務沒有列出型號。', true); return; }
      const pick = best(m);
      $('w-model').replaceChildren(...(pick ? [] : [el('option', { value: '' }, '請選一個')]), ...m.map((x) => { const usd = dollars(who, x, guess(100)); return el('option', { value: x }, usd === null ? x : `${x}（分 100 個檔案${usd < 0.01 ? '' : '約 '}${money(usd)}）`); }));
      $('w-model').value = pick;
      $('w-model-hint').textContent = local() ? '名稱裡有 cloud 的不是在這台電腦上跑，會把檔名傳出去。' : (pick ? '已經先幫你選一個，不確定就用這個。' : '') + (ours().save || '型號越大越貴，分檔案用不到最大的。');
      go(3); $('w-model').focus();
    } catch (e) {
      if (ok()) note(local() ? '連不上 Ollama。先確認它裝好了，而且打開著。' : full(e.message), true);
    } finally { if (ok()) $('w-next').disabled = false; }
  }
  async function finish() {
    const model = $('w-model').value, ok = fresh(), was = st.info.settings;
    if (!model) { note('先選一個型號。', true); $('w-model').focus(); return; }
    $('w-next').disabled = true; note(local() ? '正在請它試分一個假的檔名。第一次要載入型號，可能要等一兩分鐘。' : '正在請它試分一個假的檔名…');
    try {
      await api('test', ask(model));
      if (!ok()) return;
      // 其他設定照舊。看內容的同意只算原本那個服務，換了就回到只給本機
      const set = await api('settings', { ...ask(model), useAI: true, still: was.still, noNews: was.noNews, peekOut: was.peekTo === who, peekModel: was.peekModel || (local() && !/cloud/i.test(model) ? model : '') });
      st.info.settings = set; $('use-ai').checked = true; syncAI(set);
      if (!ok()) return;
      $('w-key').value = '';
      box.close();
      done(`設定好了，之後按「看看怎麼分」就會請 ${ours().name} 判斷。`);
    } catch (e) {
      if (ok()) note(full(e.message), true);
    } finally { if (ok()) $('w-next').disabled = false; }
  }
  $('w-form').onsubmit = (e) => {
    e.preventDefault();
    if ($('w-next').disabled) return;
    if (step === 1) { if (who !== $('w-form').dataset.key) $('w-key').value = ''; $('w-form').dataset.key = who; go(2); (local() ? $('w-link') : $('w-key')).focus(); } else if (step === 2) list(); else finish();
  };
  $('w-back').onclick = () => { go(step - 1); if (step === 1) $('w-list').querySelector(':checked').focus(); };
  for (const id of ['w-key', 'w-model']) $(id).addEventListener('input', () => { turn++; note(''); $('w-next').disabled = false; });
  $('w-own').onclick = () => { box.close(); openSettings(true); };
  $('w-skip').onclick = () => { const f = skip; box.close(); f(); };
  // 關掉就忘掉打到一半的金鑰
  box.addEventListener('close', () => { turn++; $('w-key').value = ''; });
  return { open, dollars, guess, money, info: (id) => SERVICES[id] };
})();
