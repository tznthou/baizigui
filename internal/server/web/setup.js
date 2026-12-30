'use strict';
/* 一步一步設定 AI：挑服務、拿金鑰、挑型號。
   連線、金鑰和網址的規則都在伺服器，這裡只負責帶路；試成功了才存。 */
const Setup = (() => {
  // 金鑰頁面的網址 2026-12-30 對過各家文件
  const SERVICES = {
    anthropic: { name: 'Claude', by: 'Anthropic', tell: '檔名會傳給 Anthropic。要申請金鑰，照用量付費。', keys: 'https://platform.claude.com/keys/api-keys',
      how: ['登入後按「Create key」，取個名字。先問要連到哪裡的話，選「Somewhere else」；「Scope」選一個工作區。', '金鑰只會顯示一次，複製起來貼到下面。', '還沒買過額度的話，要先在同一個網站買，金鑰才能用。'], save: '想省錢，可以改成名稱裡有 sonnet 或 haiku 的。' },
    openai: { name: 'OpenAI', by: 'OpenAI', tell: '檔名會傳給 OpenAI。要申請金鑰，照用量付費。', keys: 'https://platform.openai.com/api-keys', best: /^gpt-(\d+(?:\.\d+)?)-(?:luna|mini)$/,
      how: ['登入後按「Create new secret key」。', '金鑰只會顯示一次，複製起來貼到下面。', '還沒儲值的話，要先在同一個網站儲值，金鑰才能用。ChatGPT 的月費不能抵。'] },
    gemini: { name: 'Google Gemini', by: 'Google', tell: '檔名會傳給 Google。要用 Google 帳號申請金鑰。', keys: 'https://aistudio.google.com/api-keys', best: /^gemini-(\d+(?:\.\d+)?)-flash$/,
      how: ['用 Google 帳號登入，同意條款。', '第一次用會自動幫你建好一把金鑰，複製起來貼到下面。沒看到的話，按建立金鑰的按鈕。'] },
    deepseek: { name: 'DeepSeek', by: 'DeepSeek', tell: '檔名會傳給 DeepSeek，他們的隱私政策說資料存放在中國。要申請金鑰，照用量付費。', keys: 'https://platform.deepseek.com/api_keys',
      how: ['登入後按「Create new API key」。', '複製金鑰，貼到下面。', '還沒儲值的話，要先在同一個網站儲值，金鑰才能用。'] },
    ollama: { name: 'Ollama', tell: '在這台電腦上跑，檔名不會傳出去，也不用付錢。要下載好幾 GB 的型號，而且比較占記憶體。', keys: 'https://ollama.com/download',
      how: ['下載 Ollama，安裝好並打開它。', '在它挑型號的地方搜尋 qwen3-vl:4b 並選它，隨便送出一句話，就會開始下載。', '下載好了再回來按「下一步」。'] },
  };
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
      $('w-model').replaceChildren(...(pick ? [] : [el('option', { value: '' }, '請選一個')]), ...m.map((x) => el('option', { value: x }, x)));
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
      const set = await api('settings', { ...ask(model), useAI: true, still: was.still, peekOut: was.peekTo === who, peekModel: was.peekModel || (local() && !/cloud/i.test(model) ? model : '') });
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
  return { open };
})();
