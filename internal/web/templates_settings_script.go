package web

// settingsScript is the page script for the settings page.
//
// The mail and limits forms post their own fields to /api/settings; the model
// form posts the active provider to /api/provider/update. Profiles, presets
// and provider switches use /api/provider/*. The server validates every form
// and stores non-empty keys in the local SQLite keystore. The model picker is
// one dialog shared by desktop and Android: it lists /api/models, filters in
// place and keeps manual input. A provider without a JSON model list returns
// supported=false and the dialog offers preset suggestions or manual input.
// The script is static and contains no user data.
const settingsScript = `
  const mailForm = document.getElementById('mail-form');
  const modelForm = document.getElementById('model-form');
  const limitsForm = document.getElementById('limits-form');
  const mailStatus = document.getElementById('mail-status');
  const modelStatus = document.getElementById('model-status');
  const limitsStatus = document.getElementById('limits-status');
  const accountSelect = document.getElementById('account-select');
  const accountAddOpen = document.getElementById('account-add-open');
  const accountAddForm = document.getElementById('account-add-form');
  const accountAdd = document.getElementById('account-add');
  const accountAddCancel = document.getElementById('account-add-cancel');
  const accountRemove = document.getElementById('account-remove');
  const providerForm = document.getElementById('provider-form');
  const providerSelect = document.getElementById('provider-select');
  const providerAddOpen = document.getElementById('provider-add-open');
  const providerAddForm = document.getElementById('provider-add-form');
  const providerAdd = document.getElementById('provider-add');
  const providerAddCancel = document.getElementById('provider-add-cancel');
  const providerRemove = document.getElementById('provider-remove');
  const providerTest = document.getElementById('provider-test');
  const providerPreset = document.getElementById('provider-preset');
  const presetHint = document.getElementById('preset-hint');
  const providerKeyless = document.getElementById('provider-keyless');
  const quotaStatus = document.getElementById('quota-status');
  const passwordInput = document.getElementById('password');
  const apiKeyInput = document.getElementById('api-key');
  const passwordState = document.getElementById('password-state');
  const apiKeyState = document.getElementById('api-key-state');
  const secretProblem = document.getElementById('secret-problem');
  const apiKeyMask = document.getElementById('api-key-masked');
  const apiKeyCurrent = document.getElementById('api-key-current');
  const modelInput = document.getElementById('model-selected');
  const modelCurrent = document.getElementById('model-current');
  const modelTrigger = document.getElementById('model-trigger');
  const modelHint = document.getElementById('model-hint');
  const modelSheet = document.getElementById('model-sheet');
  const modelPanel = document.getElementById('model-panel');
  const modelSearch = document.getElementById('model-search');
  const modelList = document.getElementById('model-list');
  const modelCount = document.getElementById('model-count');
  const modelNote = document.getElementById('model-note');
  const modelMessage = document.getElementById('model-message');
  const modelMessageText = document.getElementById('model-message-text');
  const modelKey = document.getElementById('model-key');
  const modelsButton = document.getElementById('model-refresh');
  const promptBox = document.getElementById('prompt-text');
  const cutoffBox = document.getElementById('cutoff');
  const status = document.getElementById('status');
  const checkUpdateButton = document.getElementById('check-update');
  const updateStatus = document.getElementById('update-status');
  const releaseLink = document.getElementById('release-link');
  const versionNode = document.getElementById('app-version');
  const modelHintFailed = 'Список моделей недоступен, можно вписать вручную.';

  let models = [];
  let modelsLoaded = false;
  let activeIndex = -1;
  let sheetHistory = false;
  let sheetClosing = false;
  let lastFocus = null;
  let drag = null;
  let hiddenNodes = [];

  function field(id) {
    return document.getElementById(id);
  }

  async function postJSON(path, payload, fallback) {
    const response = await fetch(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload || {})
    });
    const data = await readError(response);
    if (!response.ok) {
      throw new Error(data.detail || fallback || 'Не удалось сохранить.');
    }
    return data;
  }

  async function postAccount(path, payload) {
    return postJSON(path, payload, 'Не удалось сохранить почту.');
  }

  const accountForm = document.getElementById('account-form');
  if (accountForm) {
    accountForm.addEventListener('change', function () {
      accountForm.submit();
    });
  }
  if (accountAddOpen && accountAddForm) {
    accountAddOpen.addEventListener('click', function () {
      accountAddForm.hidden = !accountAddForm.hidden;
    });
  }
  if (accountAddCancel && accountAddForm) {
    accountAddCancel.addEventListener('click', function () {
      accountAddForm.hidden = true;
    });
  }
  if (accountAdd) {
    accountAdd.addEventListener('click', async function () {
      const email = field('new-email').value.trim();
      const host = field('new-imap').value.trim();
      const password = field('new-password').value;
      if (!email) {
        if (mailStatus) mailStatus.textContent = 'Укажите адрес новой почты.';
        return;
      }
      try {
        await postAccount('/api/account/add', { email: email, imap_host: host, password: password, private_mode: field('new-private').checked });
        window.location.reload();
      } catch (error) {
        if (mailStatus) mailStatus.textContent = error.message;
      }
    });
  }
  if (accountRemove) {
    accountRemove.addEventListener('click', async function () {
      if (!accountSelect || !accountSelect.value) return;
      if (!window.confirm('Удалить эту почту из MailLens? Файлы останутся на диске.')) return;
      try {
        await postAccount('/api/account/remove', { id: accountSelect.value });
        window.location.reload();
      } catch (error) {
        if (mailStatus) mailStatus.textContent = error.message;
      }
    });
  }

  if (providerForm && providerSelect) {
    providerForm.addEventListener('change', async function () {
      if (!providerSelect.value) return;
      try {
        await postJSON('/api/provider/select', { id: providerSelect.value });
        window.location.reload();
      } catch (error) {
        modelStatus.textContent = error.message;
      }
    });
  }

  if (providerRemove) {
    providerRemove.addEventListener('click', async function () {
      if (!providerSelect || !providerSelect.value) return;
      if (!window.confirm('Удалить этого поставщика? Его ключ будет удалён из локальной базы.')) return;
      try {
        await postJSON('/api/provider/remove', { id: providerSelect.value });
        window.location.reload();
      } catch (error) {
        modelStatus.textContent = error.message;
      }
    });
  }

  function selectedPreset() {
    if (!providerPreset || providerPreset.selectedIndex < 0) return null;
    return providerPreset.options[providerPreset.selectedIndex];
  }

  function fillPreset() {
    const option = selectedPreset();
    if (!option) return;
    field('new-provider-name').value = option.dataset.name || '';
    field('new-base-url').value = option.dataset.baseUrl || '';
    field('new-model').value = option.dataset.model || '';
    field('new-max-tokens').value = option.dataset.maxTokens || '';
    field('new-keyless').checked = option.dataset.keyless === 'true';
    if (presetHint) presetHint.textContent = option.dataset.note || '';
    const newModelStatus = document.getElementById('new-model-status');
    const newModelList = document.getElementById('new-model-list');
    if (newModelStatus) newModelStatus.textContent = '';
    if (newModelList) newModelList.innerHTML = '';
  }

  if (providerPreset) {
    providerPreset.addEventListener('change', fillPreset);
    fillPreset();
  }
  if (providerAddOpen && providerAddForm) {
    providerAddOpen.addEventListener('click', function () {
      providerAddForm.hidden = !providerAddForm.hidden;
      if (!providerAddForm.hidden) fillPreset();
    });
  }
  if (providerAddCancel && providerAddForm) {
    providerAddCancel.addEventListener('click', function () {
      providerAddForm.hidden = true;
    });
  }
  const newModelRefresh = document.getElementById('new-model-refresh');
  const newModelStatus = document.getElementById('new-model-status');
  const newModelList = document.getElementById('new-model-list');

  async function refreshNewProviderModels() {
    if (!newModelRefresh) return;
    const baseURL = field('new-base-url').value.trim();
    if (!baseURL) {
      if (newModelStatus) newModelStatus.textContent = 'Сначала укажите адрес API.';
      return;
    }
    newModelRefresh.disabled = true;
    if (newModelStatus) newModelStatus.textContent = 'Загружаю список моделей...';
    try {
      const response = await fetch('/api/provider/models', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          base_url: baseURL,
          api_key: field('new-api-key').value,
          keyless: field('new-keyless').checked
        })
      });
      const data = await response.json().catch(function () { return {}; });
      if (!response.ok) {
        if (newModelStatus) newModelStatus.textContent = data.detail || 'Не удалось загрузить список моделей.';
        return;
      }
      const models = Array.isArray(data.models) ? data.models : [];
      if (newModelList) {
        newModelList.innerHTML = '';
        models.forEach(function (id) {
          const option = document.createElement('option');
          option.value = id;
          newModelList.appendChild(option);
        });
      }
      if (data.supported === false) {
        if (newModelStatus) newModelStatus.textContent = data.detail || 'Провайдер не отдаёт список моделей. Впишите идентификатор вручную.';
        return;
      }
      const modelInput = field('new-model');
      if (modelInput && !modelInput.value.trim() && models.length > 0) {
        modelInput.value = models[0];
      }
      if (newModelStatus) {
        newModelStatus.textContent = models.length
          ? ('Моделей найдено: ' + models.length + '. Можно выбрать из списка или вписать вручную.')
          : 'Список пуст. Впишите идентификатор модели вручную.';
      }
    } catch (error) {
      if (newModelStatus) newModelStatus.textContent = 'Сервер не ответил на запрос списка моделей.';
    } finally {
      newModelRefresh.disabled = false;
    }
  }

  if (newModelRefresh) {
    newModelRefresh.addEventListener('click', refreshNewProviderModels);
  }

  if (providerAdd) {
    providerAdd.addEventListener('click', async function () {
      const baseURL = field('new-base-url').value.trim();
      const model = field('new-model').value.trim();
      if (!baseURL || !model) {
        modelStatus.textContent = 'Укажите адрес API и модель.';
        return;
      }
      try {
        await postJSON('/api/provider/add', {
          preset: providerPreset ? providerPreset.value : '',
          name: field('new-provider-name').value.trim(),
          base_url: baseURL,
          model: model,
          max_tokens: Number(field('new-max-tokens').value) || 0,
          keyless: field('new-keyless').checked,
          api_key: field('new-api-key').value
        });
        window.location.reload();
      } catch (error) {
        modelStatus.textContent = error.message;
      }
    });
  }
  const providerTestStatus = document.getElementById('provider-test-status');
  if (providerTest) {
    providerTest.addEventListener('click', async function () {
      providerTest.disabled = true;
      const msg = function (text, ok) {
        if (providerTestStatus) {
          providerTestStatus.textContent = text;
          providerTestStatus.dataset.state = ok === true ? 'ok' : (ok === false ? 'error' : '');
        }
        if (modelStatus) modelStatus.textContent = text;
      };
      msg('Проверяю подключение...', null);
      try {
        const response = await fetch('/api/provider/test', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ id: providerSelect ? providerSelect.value : '' })
        });
        const data = await response.json().catch(function () { return {}; });
        if (!response.ok) {
          msg('Проверка не прошла: ' + (data.detail || 'неизвестная ошибка'), false);
          return;
        }
        const model = data.model || 'модель';
        const reply = (data.reply || '').trim() || 'пустой ответ';
        msg('Проверка успешна: ' + model + ' ответил «' + reply + '» (' + (data.elapsed_ms || 0) + ' мс)', true);
        refreshQuota();
      } catch (error) {
        msg('Проверка не прошла: сервер не ответил.', false);
      } finally {
        providerTest.disabled = false;
      }
    });
  }
  if (providerKeyless) {
    providerKeyless.addEventListener('change', function () {
      if (!apiKeyState) return;
      if (providerKeyless.checked) {
        apiKeyState.textContent = 'не требуется';
        return;
      }
      const hasKey = apiKeyCurrent && !apiKeyCurrent.hidden;
      apiKeyState.textContent = hasKey ? 'задан' : 'не задан';
    });
  }

  async function refreshQuota() {
    if (!quotaStatus) return;
    try {
      const response = await fetch('/api/settings', { cache: 'no-store' });
      if (!response.ok) return;
      const data = await response.json();
      const quota = data.quota || {};
      const option = providerSelect && providerSelect.selectedIndex >= 0
        ? providerSelect.options[providerSelect.selectedIndex]
        : null;
      const publicProvider = option && option.dataset.public === 'true';
      fillQuota(quota);
      if (!publicProvider) {
        quotaStatus.hidden = true;
        return;
      }
      quotaStatus.hidden = false;
      if (quota.blocked) {
        const until = quota.blocked_until ? new Date(quota.blocked_until) : null;
        let text = 'Поставщик временно ограничил запросы';
        if (until && !isNaN(until.getTime())) {
          text += ' до ' + until.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
        }
        quotaStatus.classList.add('bad');
        quotaStatus.textContent = text + '. Текущий пакет разобран локально, следующая попытка после паузы.';
        return;
      }
      if (!quota.limit) {
        quotaStatus.hidden = true;
        return;
      }
      quotaStatus.classList.toggle('bad', Boolean(quota.exhausted));
      quotaStatus.textContent = quota.exhausted
        ? 'Дневной лимит использован: ' + quota.requests + ' из ' + quota.limit + ' запросов. Письма разбирает локальный классификатор до следующего дня.'
        : 'Запросов к бесплатному провайдеру сегодня: ' + quota.requests + ' из ' + quota.limit + '.';
    } catch (error) {
      quotaStatus.hidden = true;
    }
  }

  // fillQuota writes the request counters into every quota slot: the page
  // header and the provider panel share the same numbers.
  function fillQuota(quota) {
    const requests = typeof quota.requests === 'number' ? quota.requests : null;
    const limit = typeof quota.limit === 'number' && quota.limit > 0 ? quota.limit : null;
    setAll('[data-quota-requests]', requests === null ? '—' : String(requests));
    setAll('[data-quota-limit]', limit === null ? '—' : String(limit));
    const share = requests !== null && limit ? Math.max(0, Math.min(1, requests / limit)) : 0;
    const bars = document.querySelectorAll('[data-quota-bar]');
    for (let i = 0; i < bars.length; i += 1) bars[i].style.transform = 'scaleX(' + share + ')';
  }

  function setAll(selector, value) {
    const nodes = document.querySelectorAll(selector);
    for (let i = 0; i < nodes.length; i += 1) nodes[i].textContent = value;
  }

  function updatePromptCount() {
    const counter = document.getElementById('prompt-count');
    if (!counter || !promptBox) return;
    counter.textContent = String(Array.from(promptBox.value).length);
  }

  async function load() {
    try {
      const response = await fetch('/api/prompt');
      const data = await response.json();
      promptBox.value = data.prompt || '';
      const contractBox = document.getElementById('contract');
      if (contractBox) contractBox.textContent = data.contract || '';
    } catch (error) {
      status.textContent = 'Не удалось загрузить промпт. Проверь, что сервер запущен.';
    }
  }

  async function readError(response) {
    try {
      return await response.json();
    } catch (error) {
      return {};
    }
  }

  function mailBody() {
    return {
      email: field('email').value.trim(),
      imap_host: field('imap-host').value.trim(),
      password: passwordInput.value,
      private_mode: field('private-mode').checked
    };
  }

  function modelBody() {
    return {
      id: providerSelect ? providerSelect.value : '',
      name: field('provider-name').value.trim(),
      base_url: field('base-url').value.trim(),
      model: modelInput.value.trim(),
      max_tokens: Number(field('max-tokens').value),
      keyless: field('provider-keyless').checked,
      batch_size: Number(field('batch-size').value),
      min_interval_seconds: Number(field('provider-interval').value),
      api_key: apiKeyInput.value
    };
  }

  function limitsBody() {
    return {
      days_back: Number(field('days-back').value),
      max_emails: Number(field('count').value),
      body_chars: Number(field('body-chars').value),
      min_interval_minutes: Number(field('min-interval').value),
      daily_email_limit: Number(field('daily-limit').value),
      daily_token_limit: Number(field('daily-token-limit').value),
      cutoff_date: field('cutoff').value
    };
  }

  async function savePayload(payload, statusBox) {
    statusBox.textContent = 'Сохраняю...';
    try {
      const response = await fetch('/api/settings', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      });
      const data = await response.json().catch(function () { return {}; });
      if (!response.ok) {
        statusBox.textContent = data.detail || 'Не удалось сохранить. Проверь значения полей.';
        return null;
      }
      if (typeof data.password_set === 'boolean') {
        passwordState.textContent = data.password_set ? 'задан' : 'не задан';
      }
      if (data.keyless) {
        apiKeyState.textContent = 'не требуется';
      } else if (typeof data.api_key_set === 'boolean') {
        apiKeyState.textContent = data.api_key_set ? 'задан' : 'не задан';
      }
      if (data.api_key_masked && apiKeyMask && apiKeyCurrent) {
        apiKeyMask.textContent = data.api_key_masked;
        apiKeyCurrent.hidden = false;
      }
      const privacyWarning = document.getElementById('privacy-warning');
      if (privacyWarning && typeof data.privacy_warning === 'boolean') {
        privacyWarning.hidden = !data.privacy_warning;
        const emails = document.getElementById('privacy-emails');
        if (emails && Array.isArray(data.privacy_emails)) {
          emails.textContent = data.privacy_emails.join(', ');
        }
        const actions = privacyWarning.querySelector('.notice-actions');
        if (actions && typeof data.privacy_active === 'boolean') {
          actions.hidden = !data.privacy_active;
        }
      }
      if (secretProblem && typeof data.secret_problem === 'string') {
        secretProblem.textContent = data.secret_problem;
        secretProblem.hidden = !data.secret_problem;
      }
      if (window.MailLensRun && typeof window.MailLensRun.sync === 'function') {
        window.MailLensRun.sync();
      }
      return data;
    } catch (error) {
      statusBox.textContent = 'Сервер не ответил. Настройки не сохранены.';
      return null;
    }
  }

  async function saveMail() {
    const option = accountSelect && accountSelect.selectedIndex >= 0
      ? accountSelect.options[accountSelect.selectedIndex]
      : null;
    const before = option ? option.textContent : '';
    const email = field('email').value.trim();
    const data = await savePayload(mailBody(), mailStatus);
    if (!data) return;
    passwordInput.value = '';
    if (option && email && before !== email) {
      option.textContent = email;
    }
    const switcher = document.querySelector('.account-switch select');
    if (switcher && email) {
      const current = Array.from(switcher.options).find(function (item) {
        return accountSelect && item.value === accountSelect.value;
      });
      if (current) current.textContent = email;
    }
    mailStatus.textContent = 'Почта сохранена.';
  }

  async function saveModel() {
    modelStatus.textContent = 'Сохраняю...';
    try {
      const response = await fetch('/api/provider/update', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(modelBody())
      });
      const data = await response.json().catch(function () { return {}; });
      if (!response.ok) {
        modelStatus.textContent = data.detail || 'Не удалось сохранить поставщика.';
        return;
      }
      apiKeyInput.value = '';
      const keyless = field('provider-keyless').checked;
      if (keyless) {
        apiKeyState.textContent = 'не требуется';
      } else if (typeof data.key_set === 'boolean') {
        apiKeyState.textContent = data.key_set ? 'задан' : 'не задан';
      }
      if (data.key_masked && apiKeyMask && apiKeyCurrent) {
        apiKeyMask.textContent = data.key_masked;
        apiKeyCurrent.hidden = false;
      }
      modelStatus.textContent = 'Поставщик сохранён.';
      refreshQuota();
    } catch (error) {
      modelStatus.textContent = 'Сервер не ответил. Настройки не сохранены.';
    }
  }

  async function saveLimits() {
    const data = await savePayload(limitsBody(), limitsStatus);
    if (!data) return;
    limitsStatus.textContent = 'Лимиты сохранены.';
  }

  async function saveNotify() {
    const select = document.getElementById('notify-importance');
    const status = document.getElementById('notify-status');
    if (!select || !status) return;
    const data = await savePayload({ notify_importance: select.value }, status);
    if (!data) return;
    status.textContent = 'Уведомления сохранены.';
  }

  async function checkUpdate() {
    if (!updateStatus) return;
    checkUpdateButton.disabled = true;
    updateStatus.textContent = 'Проверяю...';
    const controller = new AbortController();
    const timer = setTimeout(function () { controller.abort(); }, 15000);
    try {
      const response = await fetch('/api/update', { cache: 'no-store', signal: controller.signal });
      const result = await response.json().catch(function () { return {}; });
      if (!response.ok) {
        throw new Error(result.detail || ('status ' + response.status));
      }
      const latest = String(result.latest || '').trim();
      const current = String(result.current || (versionNode ? versionNode.textContent : '')).trim();
      if (releaseLink && typeof result.url === 'string' && result.url.indexOf('https://github.com/') === 0) {
        releaseLink.href = result.url;
      }
      if (result.update) {
        updateStatus.textContent = 'Доступна версия ' + latest + '.';
        if (releaseLink) {
          releaseLink.textContent = 'Скачать ' + latest;
          releaseLink.classList.remove('btn-quiet');
          releaseLink.classList.add('btn-primary');
        }
      } else if (!current || current === 'dev') {
        updateStatus.textContent = 'Последний релиз: ' + latest + '.';
      } else {
        updateStatus.textContent = 'Установлена последняя версия (' + current + ').';
      }
    } catch (error) {
      updateStatus.textContent = 'Не удалось проверить. Откройте последний релиз вручную.';
    } finally {
      clearTimeout(timer);
      checkUpdateButton.disabled = false;
    }
  }

  async function savePrompt() {
    status.textContent = 'Сохраняю...';
    try {
      const response = await fetch('/api/prompt', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ prompt: promptBox.value })
      });
      if (!response.ok) {
        const data = await readError(response);
        status.textContent = data.detail || 'Не удалось сохранить промпт. Проверь текст инструкции.';
        return;
      }
      status.textContent = 'Промпт сохранён.';
    } catch (error) {
      status.textContent = 'Сервер не ответил. Промпт не сохранён.';
    }
  }

  function setBackgroundHidden(hide) {
    if (hide) {
      hiddenNodes = [];
      Array.prototype.forEach.call(document.body.children, function (node) {
        if (node === modelSheet) return;
        if (node.tagName === 'SCRIPT' || node.tagName === 'STYLE') return;
        if (node.getAttribute('aria-hidden') === 'true') return;
        hiddenNodes.push({ node: node, value: node.getAttribute('aria-hidden') });
        node.setAttribute('aria-hidden', 'true');
      });
      return;
    }
    hiddenNodes.forEach(function (entry) {
      if (entry.value === null) {
        entry.node.removeAttribute('aria-hidden');
      } else {
        entry.node.setAttribute('aria-hidden', entry.value);
      }
    });
    hiddenNodes = [];
  }

  function focusable() {
    const nodes = modelPanel.querySelectorAll('button:not([disabled]), input:not([disabled]), a[href]');
    return Array.prototype.slice.call(nodes).filter(function (element) {
      return !element.hidden && element.tabIndex >= 0 && element.offsetParent !== null;
    });
  }

  function trapFocus(event) {
    const items = focusable();
    if (!items.length) {
      event.preventDefault();
      modelPanel.focus();
      return;
    }
    const first = items[0];
    const last = items[items.length - 1];
    const active = document.activeElement;
    if (event.shiftKey) {
      if (active === first || !modelPanel.contains(active)) {
        event.preventDefault();
        last.focus();
      }
      return;
    }
    if (active === last || !modelPanel.contains(active)) {
      event.preventDefault();
      first.focus();
    }
  }

  function setActive(index) {
    const rows = Array.prototype.slice.call(modelList.querySelectorAll('.model-row'));
    rows.forEach(function (row, rowIndex) {
      row.classList.toggle('is-active', rowIndex === index);
    });
    activeIndex = index;
    if (index >= 0 && rows[index]) {
      modelSearch.setAttribute('aria-activedescendant', rows[index].id);
      rows[index].scrollIntoView({ block: 'nearest' });
    } else {
      modelSearch.removeAttribute('aria-activedescendant');
    }
  }

  function selectModel(value) {
    modelInput.value = value;
    if (modelCurrent) modelCurrent.textContent = value;
    if (modelHint) modelHint.textContent = 'Модель выбрана. Сохрани подключение.';
    closeSheet(false);
  }

  function renderModels() {
    const query = modelSearch.value.trim();
    const lower = query.toLocaleLowerCase('ru');
    const filtered = models.filter(function (id) {
      return id.toLocaleLowerCase('ru').indexOf(lower) !== -1;
    });
    const exact = models.some(function (id) {
      return id.toLocaleLowerCase('ru') === lower;
    });
    const options = [];
    if (query && !exact) options.push({ id: query, manual: true });
    filtered.forEach(function (id) { options.push({ id: id, manual: false }); });

    modelList.textContent = '';
    options.forEach(function (option, index) {
      const row = document.createElement('button');
      row.type = 'button';
      row.className = 'model-row' + (option.manual ? ' model-manual' : '');
      row.id = 'model-option-' + index;
      row.setAttribute('role', 'option');
      row.setAttribute('tabindex', '-1');
      row.setAttribute('data-model', option.id);
      if (option.manual) {
        row.textContent = 'Использовать «' + option.id + '»';
      } else {
        const name = document.createElement('span');
        name.className = 'model-name';
        name.textContent = option.id;
        row.appendChild(name);
        if (option.id === modelInput.value) {
          row.setAttribute('aria-selected', 'true');
          const mark = document.createElement('span');
          mark.className = 'model-mark';
          mark.textContent = 'текущая';
          row.appendChild(mark);
        }
      }
      row.addEventListener('click', function () { selectModel(option.id); });
      modelList.appendChild(row);
    });

    if (!options.length) {
      const empty = document.createElement('p');
      empty.className = 'model-empty';
      empty.textContent = query
        ? 'Совпадений нет. Впиши другой запрос или модель целиком.'
        : 'Список пуст. Впиши идентификатор модели в поле поиска.';
      modelList.appendChild(empty);
    }

    if (!models.length) {
      modelCount.textContent = 'Моделей нет';
    } else if (query) {
      modelCount.textContent = 'Найдено ' + filtered.length + ' из ' + models.length;
    } else {
      modelCount.textContent = 'Моделей: ' + models.length;
    }
    setActive(-1);
  }

  function showModelMessage(message, withKeyButton) {
    if (!modelMessage) return;
    modelMessageText.textContent = message;
    modelKey.hidden = !withKeyButton;
    modelMessage.hidden = false;
  }

  function hideModelMessage() {
    if (modelMessage) modelMessage.hidden = true;
    if (modelKey) modelKey.hidden = true;
  }

  async function refreshModels(showProgress) {
    if (showProgress) modelNote.textContent = 'Загружаю список моделей...';
    try {
      const response = await fetch('/api/models');
      const data = await response.json().catch(function () { return {}; });
      if (!response.ok) {
        const detail = data.detail || modelHintFailed;
        const noKey = response.status === 400 && detail.indexOf('Ключ API') !== -1;
        showModelMessage(detail, noKey);
        modelNote.textContent = '';
        return;
      }
      if (data.supported === false) {
        const option = providerSelect && providerSelect.selectedIndex >= 0
          ? providerSelect.options[providerSelect.selectedIndex]
          : null;
        const hints = option && option.dataset.models
          ? option.dataset.models.split(',').map(function (item) { return item.trim(); }).filter(Boolean)
          : [];
        models = hints;
        modelsLoaded = true;
        hideModelMessage();
        modelNote.textContent = hints.length
          ? 'Провайдер не отдаёт список моделей. Ниже подсказки, можно вписать вручную.'
          : 'Провайдер не отдаёт список моделей. Впишите идентификатор вручную.';
        renderModels();
        return;
      }
      models = Array.isArray(data.models) ? data.models : [];
      modelsLoaded = true;
      hideModelMessage();
      modelNote.textContent = models.length
        ? 'Выбери модель или впиши идентификатор вручную.'
        : 'Провайдер не вернул моделей. Впиши модель вручную.';
      renderModels();
    } catch (error) {
      showModelMessage(modelHintFailed, false);
      modelNote.textContent = '';
    }
  }

  function mobileSheet() {
    return window.matchMedia && window.matchMedia('(max-width: 640px)').matches;
  }

  function reducedMotion() {
    return window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  }

  function openSheet() {
    if (!modelSheet.hidden) return;
    lastFocus = document.activeElement;
    modelSheet.hidden = false;
    sheetClosing = false;
    setBackgroundHidden(true);
    document.body.classList.add('model-open');
    modelTrigger.setAttribute('aria-expanded', 'true');
    hideModelMessage();
    renderModels();
    if (modelsLoaded) {
      modelNote.textContent = models.length
        ? 'Выбери модель или впиши идентификатор вручную.'
        : 'Провайдер не вернул моделей. Впиши модель вручную.';
    } else {
      refreshModels(true);
    }
    try {
      history.pushState({ maillensModelSheet: true }, '', location.href);
      sheetHistory = true;
    } catch (error) {
      sheetHistory = false;
    }
    window.requestAnimationFrame(function () { modelSheet.classList.add('is-open'); });
    const fine = window.matchMedia && window.matchMedia('(pointer: fine)').matches;
    window.setTimeout(function () {
      if (fine) {
        modelSearch.focus();
        modelSearch.select();
      } else {
        modelPanel.focus();
      }
    }, 40);
  }

  function closeSheet(fromPopstate) {
    if (modelSheet.hidden || sheetClosing) return;
    sheetClosing = true;
    drag = null;
    modelPanel.style.transition = '';
    modelPanel.style.transform = '';
    modelSheet.classList.remove('is-open');
    setBackgroundHidden(false);
    document.body.classList.remove('model-open');
    modelTrigger.setAttribute('aria-expanded', 'false');
    const hide = function () {
      modelSheet.hidden = true;
      sheetClosing = false;
    };
    if (reducedMotion()) {
      hide();
    } else {
      window.setTimeout(hide, 180);
    }
    if (!fromPopstate && sheetHistory) {
      try { history.back(); } catch (error) { /* history is unavailable */ }
    }
    sheetHistory = false;
    if (lastFocus && typeof lastFocus.focus === 'function' && document.contains(lastFocus)) {
      lastFocus.focus({ preventScroll: true });
    }
  }

  function stopDrag(spring) {
    drag = null;
    if (!spring) return;
    if (reducedMotion()) {
      modelPanel.style.transition = '';
      modelPanel.style.transform = '';
      return;
    }
    modelPanel.style.transition = 'transform .24s cubic-bezier(.2, .8, .2, 1)';
    modelPanel.style.transform = '';
    window.setTimeout(function () { modelPanel.style.transition = ''; }, 260);
  }

  modelTrigger.addEventListener('click', openSheet);

  Array.prototype.forEach.call(document.querySelectorAll('[data-model-close]'), function (element) {
    element.addEventListener('click', function () { closeSheet(false); });
  });

  modelKey.addEventListener('click', function () {
    closeSheet(false);
    apiKeyInput.scrollIntoView({ block: 'center' });
    apiKeyInput.focus({ preventScroll: true });
  });

  modelsButton.addEventListener('click', function () {
    hideModelMessage();
    refreshModels(true);
  });

  modelSearch.addEventListener('input', function () {
    renderModels();
  });

  document.addEventListener('keydown', function (event) {
    if (modelSheet.hidden) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      closeSheet(false);
      return;
    }
    if (event.key === 'Tab') {
      trapFocus(event);
      return;
    }
    if (event.target !== modelSearch && event.target !== modelPanel) return;
    const rows = modelList.querySelectorAll('.model-row');
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      if (!rows.length) return;
      if (activeIndex < 0) {
        activeIndex = event.key === 'ArrowDown' ? 0 : rows.length - 1;
      } else {
        activeIndex = (activeIndex + (event.key === 'ArrowDown' ? 1 : -1) + rows.length) % rows.length;
      }
      setActive(activeIndex);
      return;
    }
    if (event.key === 'Home' || event.key === 'End') {
      event.preventDefault();
      if (!rows.length) return;
      setActive(event.key === 'Home' ? 0 : rows.length - 1);
      return;
    }
    if (event.key === 'Enter') {
      event.preventDefault();
      if (activeIndex >= 0 && rows[activeIndex]) {
        rows[activeIndex].click();
        return;
      }
      const query = modelSearch.value.trim();
      if (query) selectModel(query);
    }
  });

  window.addEventListener('popstate', function () {
    if (!modelSheet.hidden && !sheetClosing) {
      closeSheet(true);
      return;
    }
    sheetHistory = false;
  });

  modelPanel.addEventListener('touchstart', function (event) {
    if (modelSheet.hidden || !mobileSheet() || event.touches.length !== 1) return;
    if (event.target.closest('input, textarea, select, button, a')) return;
    if (modelList.scrollTop > 0) return;
    drag = {
      startY: event.touches[0].clientY,
      startX: event.touches[0].clientX,
      dy: 0,
      time: Date.now(),
      active: true
    };
  }, { passive: true });

  modelPanel.addEventListener('touchmove', function (event) {
    if (!drag || !drag.active) return;
    const touch = event.touches[0];
    const dy = touch.clientY - drag.startY;
    const dx = touch.clientX - drag.startX;
    if (dy <= 0 || Math.abs(dx) > Math.abs(dy)) {
      if (dy < -10) drag.active = false;
      return;
    }
    if (dy > 8) {
      if (event.cancelable) event.preventDefault();
      drag.dy = dy;
      modelPanel.style.transition = 'none';
      modelPanel.style.transform = 'translateY(' + dy + 'px)';
    }
  }, { passive: false });

  modelPanel.addEventListener('touchend', function () {
    if (!drag || !drag.active) {
      drag = null;
      return;
    }
    const elapsed = Math.max(1, Date.now() - drag.time);
    const velocity = drag.dy / elapsed;
    const moved = drag.dy;
    const shouldClose = moved > 96 || (moved > 24 && velocity > 0.5);
    drag = null;
    if (shouldClose) {
      closeSheet(false);
      return;
    }
    if (moved > 0) stopDrag(true);
  });

  modelPanel.addEventListener('touchcancel', function () { stopDrag(true); });

  if (mailForm) {
    mailForm.addEventListener('submit', function (event) {
      event.preventDefault();
      saveMail();
    });
  }
  if (modelForm) {
    modelForm.addEventListener('submit', function (event) {
      event.preventDefault();
      saveModel();
    });
  }
  if (limitsForm) {
    limitsForm.addEventListener('submit', function (event) {
      event.preventDefault();
      saveLimits();
    });
  }
  const notifyForm = document.getElementById('notify-form');
  const notifySelect = document.getElementById('notify-importance');
  if (notifyForm) {
    notifyForm.addEventListener('submit', function (event) {
      event.preventDefault();
      saveNotify();
    });
  }
  // A selection is a complete change, so it is stored without a second
  // confirmation. The button stays for keyboard and screen-reader users who
  // expect an explicit action.
  if (notifySelect) notifySelect.addEventListener('change', saveNotify);
  const savePromptButton = document.getElementById('save');
  if (savePromptButton) savePromptButton.addEventListener('click', savePrompt);
  const todayButton = document.getElementById('today');
  if (todayButton) {
    todayButton.addEventListener('click', function () {
      const now = new Date();
      cutoffBox.value = new Date(now.getTime() - now.getTimezoneOffset() * 60000).toISOString().slice(0, 10);
      saveLimits();
    });
  }
  const clearButton = document.getElementById('clear');
  if (clearButton) {
    clearButton.addEventListener('click', function () {
      cutoffBox.value = '';
      saveLimits();
    });
  }
  if (checkUpdateButton) checkUpdateButton.addEventListener('click', checkUpdate);

  // The privacy notice offers the same switch as the mail form.
  const enablePrivate = document.getElementById('enable-private');
  const privateSwitch = document.getElementById('private-mode');
  if (enablePrivate && privateSwitch) {
    enablePrivate.addEventListener('click', function () {
      if (privateSwitch.checked) {
        privateSwitch.focus();
        return;
      }
      privateSwitch.checked = true;
      privateSwitch.dispatchEvent(new Event('change', { bubbles: true }));
      saveMail();
    });
  }
  if (privateSwitch) {
    privateSwitch.addEventListener('change', function () {
      const label = document.querySelector('#mail-form [data-switch-text]');
      if (label) {
        label.textContent = privateSwitch.checked
          ? 'тело письма остаётся локально'
          : 'модель видит тело письма';
      }
    });
  }

  if (promptBox) {
    promptBox.addEventListener('input', updatePromptCount);
  }

  load().then(updatePromptCount);
  refreshQuota();
  if (window.MailLensUsage) window.MailLensUsage.refresh();
`
