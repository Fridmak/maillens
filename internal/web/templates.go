package web

import "html/template"

// navLink is one link in the top bar.
type navLink struct {
	Href  string
	Label string
}

// pageHead is the common part of every page.
type pageHead struct {
	Title    string
	Favicon  template.URL
	CSS      template.CSS
	ExtraCSS template.CSS
	Nav      []navLink
}

// cardView is one digest card prepared for the template.
type cardView struct {
	UID         string
	Level       string
	Badge       string
	Subject     string
	SenderName  string
	SenderEmail string
	Category    string
	Summary     string
	Action      string
	HasAction   bool
	DateHuman   string
	DateFull    string
	DateTimeISO string
	Link        string
	HasUID      bool
}

// historyView is one processed message prepared for the history template.
type historyView struct {
	Level        string
	Badge        string
	Subject      string
	Category     string
	HasCategory  bool
	DateHuman    string
	DateTimeISO  string
	Received     string
	HasReceived  bool
	Processed    string
	HasProcessed bool
	Summary      string
	HasSummary   bool
	Action       string
	HasAction    bool
	Link         string
}

// digestPage is the data of the digest page.
type digestPage struct {
	pageHead
	AccountID    string
	Generated    string
	HasGenerated bool
	Mode         string
	CountText    string
	Cutoff       string
	Note         string
	HasNote      bool
	ShowProgress bool
	Scanned      int
	Target       int
	Pending      int
	PendingText  string
	Percent      int
	CountAll     int
	CountHigh    int
	CountMed     int
	CountLow     int
	HasItems     bool
	Items        []cardView
	RunFirst     bool
	RunHint      string
	RunTitle     string
	History      []historyView
	HasHistory   bool
	JS           template.JS
}

// settingsAccountOption is one mailbox in the settings selector.
type settingsAccountOption struct {
	ID     string
	Email  string
	Active bool
}

// settingsProviderOption is one provider in the settings selector.
type settingsProviderOption struct {
	ID                 string
	Name               string
	BaseURL            string
	Model              string
	MaxTokens          int
	Keyless            bool
	BatchSize          int
	MinIntervalSeconds int
	Active             bool
	Public             bool
	Note               string
	Models             string
	KeySet             bool
	KeyMasked          string
}

// settingsPresetOption is one add-provider template.
type settingsPresetOption struct {
	ID                 string
	Name               string
	BaseURL            string
	Model              string
	Models             string
	MaxTokens          int
	Keyless            bool
	BatchSize          int
	MinIntervalSeconds int
	Public             bool
	Note               string
}

// settingsPage is the data of the settings page.
type settingsPage struct {
	pageHead
	AccountID          string
	Keyless            bool
	Accounts           []settingsAccountOption
	Email              string
	IMAPHost           string
	BaseURL            string
	Model              string
	ProviderName       string
	Providers          []settingsProviderOption
	Presets            []settingsPresetOption
	ActiveProvider     string
	MaxTokens          int
	BatchSize          int
	MinIntervalSeconds int
	ProviderPublic     bool
	ProviderNote       string
	PrivacyWarning     bool
	PrivateDefault     bool
	DaysBack           int
	MaxEmails          int
	BodyChars          int
	MinIntervalMinutes int
	DailyEmailLimit    int
	DailyTokenLimit    int
	PrivateMode        bool
	Cutoff             string
	PasswordSet        bool
	APIKeySet          bool
	APIKeyMasked       string
	SecretProblem      string
	Instructions       string
	Contract           string
	Status             string
	LimitsStatus       string
	RunFirst           bool
	RunHint            string
	RunTitle           string
	Pending            int
	Version            string
	JS                 template.JS
}

// checkPage is the data of the self-check page.
type checkPage struct {
	pageHead
	JS template.JS
}

// bannerNoteCSS stretches the note banner over both grid columns.
const bannerNoteCSS = ".banner-note { grid-template-columns: 1fr; }"

// settingsCSS styles the panels of the settings page.
const settingsCSS = `
  .account-bar {
    display: flex; gap: 12px; align-items: flex-end; flex-wrap: wrap;
    margin: 6px 0 10px;
  }
  .account-pick { flex: 1; min-width: 240px; }
  .account-actions { display: flex; gap: 8px; flex-wrap: wrap; }
  .toggle-row {
    display: flex; gap: 10px; align-items: flex-start; margin: 14px 0 4px;
    font-size: 13px; line-height: 1.45; cursor: pointer;
  }
  .toggle-row input { margin-top: 3px; }
  #account-add-form {
    border: 1px dashed var(--border); border-radius: var(--radius-md);
    padding: 4px 14px 14px; margin: 8px 0 12px;
  }
  .panel {
    background: var(--surface); border: 1px solid var(--border);
    border-radius: var(--radius-md); padding: 16px 18px; margin-bottom: 12px;
    box-shadow: var(--shadow-sm);
  }
  .panel h2 { margin: 0 0 4px; font-size: 15px; font-weight: 650; }
  .panel .hint { margin: 6px 0 0; color: var(--muted); font-size: 12.5px; }
  .field { display: block; font-weight: 600; font-size: 13px; margin: 14px 0 6px; }
  .input, textarea, select {
    width: 100%; padding: 9px 12px;
    border: 1px solid var(--border-strong); border-radius: var(--radius-sm);
    background: var(--surface-2); color: var(--text); font: inherit; font-size: 14px;
  }
  .input:focus, textarea:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  textarea.code {
    min-height: 320px; resize: vertical;
    font-family: var(--mono); font-size: 12.5px; line-height: 1.5;
  }
  .contract {
    margin: 0; padding: 12px;
    white-space: pre-wrap; word-break: break-word;
    font-family: var(--mono); font-size: 12px; line-height: 1.5;
    color: var(--text-2); background: var(--surface-2);
    border: 1px dashed var(--border-strong); border-radius: var(--radius-sm);
    max-height: 280px; overflow: auto;
  }
  .row { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 14px; }
  .status { margin: 14px 0 0; color: var(--text-2); font-size: 13px; min-height: 18px; }
  .hint a, .help-steps a { color: var(--accent); text-decoration: none; }
  .hint a:hover, .help-steps a:hover { text-decoration: underline; }
  .help-steps { margin: 12px 0 0; padding-left: 22px; color: var(--text-2); font-size: 13.5px; line-height: 1.6; }
  .help-steps li { margin: 0 0 10px; }
  .update-row { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
  .update-status { color: var(--muted); font-size: 12.5px; }
  .masked-key {
    padding: 1px 6px; border-radius: 6px;
    background: var(--surface-2); border: 1px solid var(--border);
    font-family: var(--mono); font-size: 12.5px;
  }
  .two { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
  .provider-warning { margin: 10px 0 12px; }
  .quota-line { margin: 8px 0 0; color: var(--muted); font-size: 12.5px; }
  .quota-line.bad { color: var(--high); font-weight: 600; }
  .facts { margin: 10px 0 0; display: grid; gap: 10px; }
  .facts dt { font-size: 12.5px; font-weight: 650; color: var(--text-2); }
  .facts dd { margin: 2px 0 0; font-size: 13px; color: var(--muted); }
  @media (max-width: 640px) {
    .two { grid-template-columns: 1fr; }
    /* Android zooms the page when a focused field is smaller than 16px. */
    .input, textarea, select, textarea.code { font-size: 16px; }
    textarea.code { line-height: 1.45; }
  }
`

// checkCSS styles the result table of the self-check page.
const checkCSS = `
  .check-table {
    width: 100%; border-collapse: collapse;
    background: var(--surface); border: 1px solid var(--border);
    border-radius: var(--radius-md); box-shadow: var(--shadow-sm);
  }
  .check-scroll {
    overflow-x: auto; -webkit-overflow-scrolling: touch;
    border-radius: var(--radius-md);
  }
  .check-table th {
    padding: 9px 14px; border-bottom: 1px solid var(--border);
    color: var(--muted); font-size: 12px; font-weight: 650;
    text-align: left; letter-spacing: .02em;
  }
  .check-table td {
    padding: 10px 14px; border-top: 1px solid var(--border);
    vertical-align: top;
  }
  .check-table tbody tr:first-child td { border-top: 0; }
  @media (hover: hover) and (pointer: fine) {
    .check-table tbody tr:hover { background: var(--surface-2); }
  }
  .check-state { font-weight: 700; font-size: 12px; white-space: nowrap; }
  .check-state.ok { color: var(--ok); }
  .check-state.bad { color: var(--high); }
  .check-name { font-weight: 600; white-space: nowrap; }
  .check-detail { color: var(--muted); font-size: 13px; word-break: break-word; }
  @media (max-width: 640px) {
    .check-table th, .check-table td { padding: 8px 10px; }
    .check-name { white-space: normal; }
  }
  .summary { margin: 16px 0 12px; font-weight: 600; }
`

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
  const modelInput = document.getElementById('model');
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
  const promptBox = document.getElementById('prompt');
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
        status.textContent = 'Укажите адрес новой почты.';
        return;
      }
      try {
        await postAccount('/api/account/add', { email: email, imap_host: host, password: password, private_mode: field('new-private').checked });
        window.location.reload();
      } catch (error) {
        status.textContent = error.message;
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
        status.textContent = error.message;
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
  if (providerTest) {
    providerTest.addEventListener('click', async function () {
      providerTest.disabled = true;
      modelStatus.textContent = 'Проверяю подключение...';
      try {
        const response = await fetch('/api/provider/test', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ id: providerSelect ? providerSelect.value : '' })
        });
        const data = await response.json().catch(function () { return {}; });
        if (!response.ok) {
          modelStatus.textContent = data.detail || 'Проверка не прошла.';
          return;
        }
        modelStatus.textContent = (data.model || 'модель') + ': ' + (data.reply || 'пустой ответ') + ' (' + (data.elapsed_ms || 0) + ' мс)';
        refreshQuota();
      } catch (error) {
        modelStatus.textContent = 'Сервер не ответил на проверку.';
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

  mailForm.addEventListener('submit', function (event) {
    event.preventDefault();
    saveMail();
  });
  modelForm.addEventListener('submit', function (event) {
    event.preventDefault();
    saveModel();
  });
  limitsForm.addEventListener('submit', function (event) {
    event.preventDefault();
    saveLimits();
  });
  document.getElementById('save').addEventListener('click', savePrompt);
  document.getElementById('today').addEventListener('click', function () {
    const now = new Date();
    cutoffBox.value = new Date(now.getTime() - now.getTimezoneOffset() * 60000).toISOString().slice(0, 10);
    saveLimits();
  });
  document.getElementById('clear').addEventListener('click', function () {
    cutoffBox.value = '';
    saveLimits();
  });
  if (checkUpdateButton) checkUpdateButton.addEventListener('click', checkUpdate);

  load();
  refreshQuota();
`

// checkScript is the page script for the self-check page.
//
// Rows are built with DOM calls and textContent, so a diagnostic message can
// never inject markup into the page.
const checkScript = `
  const results = document.getElementById('results');
  const summary = document.getElementById('summary');
  const runButton = document.getElementById('run');
  const llmButton = document.getElementById('run-llm');

  function render(checks) {
    results.textContent = '';
    checks.forEach(function (check) {
      const row = document.createElement('tr');
      const state = document.createElement('td');
      state.className = 'check-state ' + (check.ok ? 'ok' : 'bad');
      state.textContent = check.ok ? 'OK' : 'ОШИБКА';
      const name = document.createElement('td');
      name.className = 'check-name';
      name.textContent = check.name || '';
      const detail = document.createElement('td');
      detail.className = 'check-detail';
      detail.textContent = check.detail || '';
      row.appendChild(state);
      row.appendChild(name);
      row.appendChild(detail);
      results.appendChild(row);
    });
    const failed = checks.filter(function (check) { return !check.ok; }).length;
    summary.textContent = failed
      ? 'Проблем: ' + failed + ' из ' + checks.length + '.'
      : 'Все проверки прошли: ' + checks.length + '.';
  }

  async function run(includeLlm) {
    const buttons = [runButton, llmButton];
    buttons.forEach(function (button) { button.disabled = true; });
    summary.textContent = includeLlm ? 'Проверяю, включая запрос к модели...' : 'Проверяю...';
    try {
      const response = await fetch('/api/selfcheck', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ llm: includeLlm })
      });
      const data = await response.json();
      render(data.checks || []);
    } catch (error) {
      summary.textContent = 'Сервер не ответил на проверку.';
    }
    buttons.forEach(function (button) { button.disabled = false; });
  }

  runButton.addEventListener('click', function () { run(false); });
  llmButton.addEventListener('click', function () { run(true); });
  summary.textContent = 'Нажми «Проверить», чтобы прогнать диагностику.';
`

// pageTemplates holds every page and shared block.
var pageTemplates = template.Must(template.New("maillens").Funcs(template.FuncMap{
	"icon": icon,
}).Parse(sharedTemplates + digestTemplate + settingsTemplate + checkTemplate + mailLoginHelpTemplate))

// sharedTemplates contains the head and the top bar reused by all pages.
const sharedTemplates = `{{define "head"}}<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="color-scheme" content="light dark">
<meta name="theme-color" content="#f4f6f9" media="(prefers-color-scheme: light)">
<meta name="theme-color" content="#0e1116" media="(prefers-color-scheme: dark)">
<title>{{.Title}}</title>
<link rel="icon" href="{{.Favicon}}">
<link rel="manifest" href="/manifest.webmanifest">
<link rel="apple-touch-icon" href="/assets/icon-192.png">
<script>
if ('serviceWorker' in navigator && !/Android/i.test(navigator.userAgent)) {
  window.addEventListener('load', function () {
    navigator.serviceWorker.register('/sw.js').catch(function () {});
  });
}
</script>
<style>
{{.CSS}}
{{.ExtraCSS}}
</style>{{end}}

{{define "topbar"}}<header class="topbar">
  <div class="topbar-inner">
    <a class="brand" href="/">
      <span class="logo" aria-hidden="true">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5.5" width="18" height="13" rx="3"></rect><path d="m4.5 8 7.5 5 7.5-5"></path></svg>
      </span>
      MailLens
    </a>
    <nav class="topnav" aria-label="Разделы">
      {{range .Nav}}<a class="btn btn-quiet" href="{{.Href}}">{{.Label}}</a>
      {{end}}
    </nav>
  </div>
</header>{{end}}

{{define "run"}}<div class="run" data-run>
  <div class="run-head">
    <h2 class="run-title" id="run-title">{{if .RunTitle}}{{.RunTitle}}{{else}}Дайджест{{end}}</h2>
    <p class="run-hint" data-run-hint>{{.RunHint}}</p>
  </div>
  <div class="run-actions">
    <button class="btn btn-primary" id="run-start" type="button" data-run-start{{if .RunFirst}} data-run-first="1"{{end}}>{{if .RunFirst}}Собрать дайджест{{else if .Pending}}Собрать ещё{{else}}Пересобрать дайджест{{end}}</button>
    <a class="btn btn-ghost" id="run-open" href="/" data-run-open hidden>Открыть дайджест</a>
  </div>
  <p class="run-status" data-run-status></p>
  <div class="run-progress" data-run-progress role="progressbar" aria-label="Ход сбора дайджеста" aria-valuemin="0" aria-valuemax="100" aria-valuenow="0" hidden><span data-run-bar></span></div>
  <p class="sr-only" data-run-live aria-live="polite"></p>
</div>{{end}}
`

// digestTemplate is the digest page: hero chips, note, progress, filters,
// cards, empty and error states, history, toast.
const digestTemplate = `{{define "card"}}<details class="card {{.Level}}" data-uid="{{.UID}}">
  <summary>
    <span class="badge"><span class="badge-dot" aria-hidden="true"></span>{{.Badge}}</span>
    <span class="card-main">
      <span class="subject">{{.Subject}}</span>
      <span class="from" title="{{.SenderEmail}}">{{.SenderName}}</span>
    </span>
    <time class="card-date" datetime="{{.DateTimeISO}}" title="{{.DateFull}}">{{.DateHuman}}</time>
    <span class="chev" aria-hidden="true">{{icon "chevron"}}</span>
  </summary>
  <div class="card-body">
    <p class="card-meta"><span class="cat">{{.Category}}</span><span>{{.DateFull}}</span></p>
    <p class="card-summary">{{.Summary}}</p>
    {{if .HasAction}}<div class="action"><span class="action-label">Что сделать</span><p class="action-text">{{.Action}}</p></div>{{end}}
    <div class="card-actions">
      <a class="btn btn-primary" href="{{.Link}}" target="_blank" rel="noopener">{{icon "gmail"}}Открыть в Gmail</a>
      {{if .HasUID}}<button class="btn btn-ghost mark" type="button" data-uid="{{.UID}}">{{icon "check"}}Прочитано</button>{{end}}
    </div>
  </div>
</details>{{end}}

{{define "history"}}<li class="h-wrap"><details class="h-item">
  <summary class="h-row {{.Level}}">
    <span class="h-dot" aria-hidden="true"></span>
    <span class="h-subject"><span class="sr-only">{{.Badge}} важность: </span>{{.Subject}}</span>
    <time class="h-date"{{if .DateTimeISO}} datetime="{{.DateTimeISO}}"{{end}}>{{.DateHuman}}</time>
    <span class="chev" aria-hidden="true">{{icon "chevron"}}</span>
  </summary>
  <div class="h-body">
    <p class="h-meta">{{if .HasCategory}}<span class="cat">{{.Category}}</span>{{end}}{{if .HasReceived}}<span>получено {{.Received}}</span>{{end}}{{if .HasProcessed}}<span>прочитано {{.Processed}}</span>{{end}}</p>
    {{if .HasSummary}}<p class="card-summary">{{.Summary}}</p>{{else}}<p class="h-note">Краткое содержание не сохранилось: запись сделана до обновления.</p>{{end}}
    {{if .HasAction}}<div class="action"><span class="action-label">Что сделать</span><p class="action-text">{{.Action}}</p></div>{{end}}
    <div class="card-actions"><a class="btn btn-primary" href="{{.Link}}" target="_blank" rel="noopener">{{icon "gmail"}}Открыть в Gmail</a></div>
  </div>
</details></li>{{end}}

{{define "digest"}}<!doctype html>
<html lang="ru">
<head>
{{template "head" .}}
</head>
<body data-account="{{.AccountID}}">
{{template "topbar" .}}
<main class="page">
  <section class="hero">
    <h1>Дайджест почты</h1>
    <p class="hero-sub">{{if .HasGenerated}}Собрано {{.Generated}}{{else}}Пока не собран.{{end}}</p>
    <div class="meta-row">
      {{if .Mode}}<span class="chip"><span class="chip-dot" aria-hidden="true"></span>{{.Mode}}</span>{{end}}
      <span class="chip"><span class="chip-num" id="countChip">{{.CountText}}</span></span>
      <span class="chip" id="pendingChip"{{if not .Pending}} hidden{{end}}>ещё <span id="pendingCount">{{.Pending}}</span> {{.PendingText}}</span>
      {{if .Cutoff}}<span class="chip">точка отсчёта: {{.Cutoff}}</span>{{end}}
    </div>
  </section>

  <div class="banner banner-note" id="noteBanner"{{if not .HasNote}} hidden{{end}}><div><strong id="noteText">{{.Note}}</strong></div></div>

  <div class="banner" id="progressBanner" role="status"{{if not .ShowProgress}} hidden{{end}}>
    <span class="spinner" id="progressSpinner" aria-hidden="true"></span>
    <div>
      <strong id="progressTitle">Идёт сбор дайджеста</strong>
      <p id="progressText">Обработано {{.Scanned}} из {{.Target}} писем. Список обновится сам.</p>
    </div>
    <div class="progress" id="progressBarWrap" role="progressbar" aria-valuemin="0" aria-valuemax="{{.Target}}" aria-valuenow="{{.Scanned}}">
      <span id="progressBar" style="width:{{.Percent}}%"></span>
    </div>
  </div>

  <div class="toolbar" id="toolbar"{{if not .HasItems}} hidden{{end}}>
    <div class="seg" id="filters" role="group" aria-label="Фильтр по важности">
      <button class="seg-btn" type="button" data-filter="all" aria-pressed="true">Все <span class="seg-count">{{.CountAll}}</span></button>
      <button class="seg-btn" type="button" data-filter="high" aria-pressed="false"><span class="dot" aria-hidden="true"></span>Высокая <span class="seg-count">{{.CountHigh}}</span></button>
      <button class="seg-btn" type="button" data-filter="medium" aria-pressed="false"><span class="dot" aria-hidden="true"></span>Средняя <span class="seg-count">{{.CountMed}}</span></button>
      <button class="seg-btn" type="button" data-filter="low" aria-pressed="false"><span class="dot" aria-hidden="true"></span>Низкая <span class="seg-count">{{.CountLow}}</span></button>
    </div>
    <div class="sort">
      <label class="sort-label" for="sortSelect">Сортировка</label>
      <div class="select-wrap">
        <select id="sortSelect">
          <option value="important">Сначала важные</option>
          <option value="newest">Сначала новые</option>
          <option value="oldest">Сначала старые</option>
          <option value="sender">По отправителю</option>
        </select>
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m6 9.5 6 6 6-6"></path></svg>
      </div>
    </div>
  </div>

  <div class="list-actions" id="readAllWrap"{{if not .HasItems}} hidden{{end}}>
    <p class="hint list-actions-hint">В Gmail письма останутся непрочитанными.</p>
    <button class="btn btn-ghost" id="readAll" type="button">
      <span id="readAllLabel">Прочитать все</span> <span class="pill-count" id="readAllCount">{{.CountAll}}</span>
    </button>
  </div>

  <section class="list" id="list" aria-label="Новые письма"{{if not .HasItems}} hidden{{end}}>
    {{range .Items}}{{template "card" .}}
    {{end}}
  </section>
  <p class="sr-only" role="status" id="liveStatus"></p>

  <div class="list-empty" id="listEmpty" hidden>
    <span id="listEmptyText">Новых писем по этому фильтру нет.</span>
    <button class="btn btn-ghost" type="button" id="resetFilter">Показать все</button>
  </div>

  <div class="state-card state-run" id="stateEmpty"{{if .HasItems}} hidden{{end}}>
    <span class="state-icon ok" aria-hidden="true">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5.5" width="18" height="13" rx="3"></rect><path d="m4.5 8 7.5 5 7.5-5"></path></svg>
    </span>
    {{template "run" .}}
    <div class="state-actions">
      <a class="btn btn-ghost" href="/settings">Настройки</a>
    </div>
  </div>

  <div class="state-card" id="stateError" role="alert" hidden>
    <span class="state-icon bad" aria-hidden="true">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4.6 21 19.4H3z"></path><path d="M12 10v4"></path><path d="M12 16.9h.01"></path></svg>
    </span>
    <h2>Не удалось загрузить дайджест</h2>
    <p>Сервер не ответил на <code>/api/digest</code>. Проверь, что запущен <code>maillens</code>.</p>
    <div class="state-actions">
      <button class="btn btn-primary" type="button" onclick="location.reload()">Повторить</button>
      <a class="btn btn-ghost" href="/check">Открыть проверку</a>
    </div>
  </div>

  <section class="history" id="historySection"{{if not .HasHistory}} hidden{{end}}>
    <div class="section-head">
      <h2 id="historyTitle">Ранее обработанные <span class="pill-count" id="historyCount">{{len .History}}</span></h2>
      <div class="seg seg-sm" id="historySort" role="group" aria-label="Сортировка истории">
        <button class="seg-btn" type="button" data-hsort="important" aria-pressed="true">По важности</button>
        <button class="seg-btn" type="button" data-hsort="date" aria-pressed="false">По дате</button>
      </div>
    </div>
    <ul class="history-list" id="historyList">
      {{range .History}}{{template "history" .}}
      {{else}}<li class="h-empty">Пока ничего не обработано.</li>
      {{end}}
    </ul>
  </section>
</main>
<div class="toast" id="toast" role="status"></div>
<script>
{{.JS}}
</script>
</body>
</html>{{end}}
`

// settingsTemplate is the settings page: connection and account fields,
// prompt, read-only contract, statuses and action buttons.
const settingsTemplate = `{{define "settings"}}<!doctype html>
<html lang="ru">
<head>
{{template "head" .}}
</head>
<body data-account="{{.AccountID}}">
{{template "topbar" .}}
<main class="page">
  <section class="hero">
    <h1>Настройки</h1>
    <p class="hero-sub">Подключение к почте, модель, лимиты и промпт.</p>
  </section>

  <p class="status" id="secret-problem" role="alert"{{if not .SecretProblem}} hidden{{end}}>{{.SecretProblem}}</p>

  <section class="panel">
    <h2>Почта</h2>
    <p class="hint">Выберите ящик или добавьте новый. Поля ниже сохраняются отдельно от модели и лимитов.</p>
    <div class="account-bar">
      <form class="account-pick" id="account-form" method="post" action="/settings">
        <label class="field" for="account-select">Аккаунт</label>
        <select class="input" id="account-select" name="account">
          {{range .Accounts}}<option value="{{.ID}}"{{if .Active}} selected{{end}}>{{.Email}}</option>
          {{end}}
        </select>
        <noscript><button class="btn btn-ghost" type="submit">Переключить</button></noscript>
      </form>
      <div class="account-actions">
        <button class="btn btn-ghost" id="account-add-open" type="button">Добавить почту</button>
        <button class="btn btn-ghost" id="account-remove" type="button"{{if le (len .Accounts) 1}} disabled{{end}}>Удалить</button>
      </div>
    </div>
    <p class="hint">Эти поля относятся к выбранной почте. «Добавить почту» создаёт ещё один ящик, «Удалить» убирает выбранный.</p>
    <div id="account-add-form" hidden>
      <div class="two">
        <div>
          <label class="field" for="new-email">Новая почта</label>
          <input class="input" id="new-email" type="email" placeholder="you@gmail.com" autocapitalize="off" autocorrect="off">
        </div>
        <div>
          <label class="field" for="new-imap">Сервер IMAP</label>
          <input class="input" id="new-imap" type="text" value="imap.gmail.com" autocapitalize="off" autocorrect="off" spellcheck="false">
        </div>
      </div>
      <label class="field" for="new-password">Пароль приложения</label>
      <input class="input" id="new-password" type="password" autocomplete="new-password" placeholder="пароль приложения Gmail">
      <label class="toggle-row" for="new-private">
        <input id="new-private" type="checkbox"{{if .PrivateDefault}} checked{{end}}>
        <span><b>Приватный режим</b> для этой почты. <span id="new-private-note"{{if not .PrivateDefault}} hidden{{end}}>Бесплатный провайдер: отправляются только тема и отправитель.</span></span>
      </label>
      <div class="row">
        <button class="btn btn-primary" id="account-add" type="button">Добавить</button>
        <button class="btn btn-ghost" id="account-add-cancel" type="button">Отмена</button>
      </div>
      <p class="hint">До 5 почт. У каждой свой журнал, дайджест и история.</p>
    </div>
    <form id="mail-form" autocomplete="off">
      <div class="two">
        <div>
          <label class="field" for="email">Адрес почты</label>
          <input class="input" id="email" type="email" required placeholder="you@gmail.com" value="{{.Email}}">
          <p class="hint">Адрес, с которого MailLens читает письма.</p>
        </div>
        <div>
          <label class="field" for="imap-host">Сервер IMAP</label>
          <input class="input" id="imap-host" type="text" placeholder="imap.gmail.com" value="{{.IMAPHost}}" autocapitalize="off" autocorrect="off" spellcheck="false">
          <p class="hint">Имя хоста без схемы и порта. Для Gmail: imap.gmail.com.</p>
        </div>
      </div>

      <label class="field" for="password">Пароль приложения</label>
      <input class="input" id="password" type="password" autocomplete="new-password" placeholder="оставьте пустым, чтобы не менять">
      <p class="hint">Статус: <span id="password-state">{{if .PasswordSet}}задан{{else}}не задан{{end}}</span>. <a href="/help/mail-password">Где взять пароль приложения?</a> Для Gmail нужен пароль приложения, а не пароль аккаунта.</p>

      <label class="toggle-row" for="private-mode">
        <input id="private-mode" type="checkbox"{{if .PrivateMode}} checked{{end}}>
        <span><b>Приватный режим</b> — модель видит только тему, отправителя и дату, без тела письма.</span>
      </label>
      <p class="hint">Включается отдельно для каждой почты. Локальный классификатор по-прежнему работает без сети.</p>
      <div class="row">
        <button class="btn btn-primary" id="save-mail" type="submit">Сохранить почту</button>
      </div>
      <p class="status" id="mail-status" role="status"></p>
    </form>
  </section>

  <section class="panel">
    <h2>Модель</h2>
    <p class="hint">Поставщик модели и его ключ. У каждого профиля свой адрес, модель и ключ; ключ хранится отдельно и показывается только маской. Профилей до 5.</p>
    <div class="account-bar">
      <form class="account-pick" id="provider-form">
        <label class="field" for="provider-select">Поставщик</label>
        <select class="input" id="provider-select">
          {{range .Providers}}<option value="{{.ID}}" data-name="{{.Name}}" data-base-url="{{.BaseURL}}" data-model="{{.Model}}" data-max-tokens="{{.MaxTokens}}" data-keyless="{{.Keyless}}" data-batch-size="{{.BatchSize}}" data-min-interval="{{.MinIntervalSeconds}}" data-public="{{.Public}}" data-note="{{.Note}}" data-models="{{.Models}}" data-key-set="{{.KeySet}}" data-key-masked="{{.KeyMasked}}"{{if .Active}} selected{{end}}>{{.Name}}</option>
          {{end}}
        </select>
      </form>
      <div class="account-actions">
        <button class="btn btn-ghost" id="provider-add-open" type="button">Добавить поставщика</button>
        <button class="btn btn-ghost" id="provider-remove" type="button"{{if le (len .Providers) 1}} disabled{{end}}>Удалить</button>
        <button class="btn btn-ghost" id="provider-test" type="button">Проверить подключение</button>
      </div>
    </div>
    <p class="hint">«Добавить поставщика» предлагает бесплатный Pollinations или свой OpenAI-совместимый API. Список показывает все профили, активный выбирается здесь.</p>

    <div class="banner banner-note provider-warning" id="provider-warning"{{if not .ProviderPublic}} hidden{{end}}>
      <div><strong>Публичный сервис.</strong> <span id="provider-warning-text">{{.ProviderNote}}</span></div>
    </div>
    <div class="banner banner-note provider-warning" id="privacy-warning"{{if not .PrivacyWarning}} hidden{{end}}>
      <div><strong>Приватность.</strong> У одной из почт приватный режим выключен, поэтому бесплатный поставщик увидит и текст письма. Включите приватный режим в блоке «Почта».</div>
    </div>

    <div id="provider-add-form" hidden>
      <div class="two">
        <div>
          <label class="field" for="provider-preset">Шаблон</label>
          <select class="input" id="provider-preset">
            {{range .Presets}}<option value="{{.ID}}" data-name="{{.Name}}" data-base-url="{{.BaseURL}}" data-model="{{.Model}}" data-models="{{.Models}}" data-max-tokens="{{.MaxTokens}}" data-keyless="{{.Keyless}}" data-batch-size="{{.BatchSize}}" data-min-interval="{{.MinIntervalSeconds}}" data-public="{{.Public}}" data-note="{{.Note}}">{{.Name}}</option>
            {{end}}
          </select>
          <p class="hint" id="preset-hint"></p>
        </div>
        <div>
          <label class="field" for="new-provider-name">Название</label>
          <input class="input" id="new-provider-name" maxlength="60" autocapitalize="off" autocomplete="off">
        </div>
      </div>
      <div class="two">
        <div>
          <label class="field" for="new-base-url">Адрес API</label>
          <input class="input" id="new-base-url" type="url" placeholder="https://api.example.com/v1" autocapitalize="off" autocorrect="off" spellcheck="false">
        </div>
        <div>
          <label class="field" for="new-model">Модель</label>
          <input class="input" id="new-model" autocapitalize="off" autocorrect="off" spellcheck="false">
        </div>
      </div>
      <div class="two">
        <div>
          <label class="field" for="new-max-tokens">Токенов на ответ</label>
          <input class="input" id="new-max-tokens" type="number" min="64" max="32000" step="1">
        </div>
        <div>
          <label class="field" for="new-api-key">Ключ API</label>
          <input class="input" id="new-api-key" type="password" autocomplete="new-password" placeholder="для бесплатного не нужен">
        </div>
      </div>
      <label class="toggle-row" for="new-keyless">
        <input id="new-keyless" type="checkbox">
        <span><b>Без ключа</b> — локальный или анонимный API.</span>
      </label>
      <div class="row">
        <button class="btn btn-primary" id="provider-add" type="button">Добавить</button>
        <button class="btn btn-ghost" id="provider-add-cancel" type="button">Отмена</button>
      </div>
    </div>

    <form id="model-form" autocomplete="off">
      <div class="two">
        <div>
          <label class="field" for="provider-name">Название</label>
          <input class="input" id="provider-name" value="{{.ProviderName}}" maxlength="60" autocapitalize="off" autocomplete="off">
        </div>
        <div>
          <label class="field" for="base-url">Адрес API</label>
          <input class="input" id="base-url" type="url" placeholder="https://api.example.com/v1" value="{{.BaseURL}}" autocapitalize="off" autocorrect="off" spellcheck="false">
          <p class="hint">Корень OpenAI-совместимого API без завершающего слэша. Для локального сервера разрешён http на 127.0.0.1.</p>
        </div>
      </div>
      <div class="two">
        <div>
          <label class="field" for="model-trigger">Модель</label>
          <input id="model" type="hidden" value="{{.Model}}">
          <button class="model-trigger" id="model-trigger" type="button" aria-haspopup="dialog" aria-expanded="false" aria-controls="model-sheet" aria-describedby="model-hint">
            <span class="model-value" id="model-current">{{.Model}}</span>
            <span class="model-chev" aria-hidden="true">{{icon "chevron"}}</span>
          </button>
          <p class="hint" id="model-hint">Модель передаётся в каждом запросе к API. Список можно обновить в окне выбора.</p>
        </div>
        <div>
          <label class="field" for="max-tokens">Токенов на ответ</label>
          <input class="input" id="max-tokens" type="number" min="64" max="32000" step="1" value="{{.MaxTokens}}">
          <p class="hint">Потолок одного ответа. Повтор при обрезке не поднимает его выше этого значения.</p>
        </div>
      </div>

      <label class="field" for="api-key">Ключ API</label>
      <input class="input" id="api-key" type="password" autocomplete="new-password" placeholder="оставьте пустым, чтобы не менять">
      <p class="hint">Статус: <span id="api-key-state">{{if .Keyless}}не требуется{{else if .APIKeySet}}задан{{else}}не задан{{end}}</span>.<span id="api-key-current"{{if not .APIKeyMasked}} hidden{{end}}> Текущий ключ: <code class="masked-key" id="api-key-masked">{{.APIKeyMasked}}</code>.</span> Пустое поле сохраняет текущий ключ. Ключ хранится в локальной базе <code>secrets.db</code> с правами 0600 и шифруется ключом платформы (DPAPI, Android Keystore или <code>secrets.key</code> на Linux). <a href="https://github.com/Fridmak/maillens#поставщики-модели" target="_blank" rel="noopener">Как подключить своего поставщика?</a></p>

      <div class="two">
        <div>
          <label class="field" for="batch-size">Писем в одном запросе</label>
          <input class="input" id="batch-size" type="number" min="1" max="20" step="1" value="{{.BatchSize}}">
          <p class="hint">Меньше писем — короче ответ и меньше риск обрезки JSON.</p>
        </div>
        <div>
          <label class="field" for="provider-interval">Пауза между запросами, секунд</label>
          <input class="input" id="provider-interval" type="number" min="0" max="3600" step="1" value="{{.MinIntervalSeconds}}">
          <p class="hint">0 — без паузы. Для бесплатного провайдера минимум 45 секунд задаёт сервис.</p>
        </div>
      </div>

      <label class="toggle-row" for="provider-keyless">
        <input id="provider-keyless" type="checkbox"{{if .Keyless}} checked{{end}}>
        <span><b>Без ключа</b> — поставщик работает без токена: локальный сервер или анонимный API.</span>
      </label>
      <p class="quota-line" id="quota-status" role="status" hidden></p>
      <div class="row">
        <button class="btn btn-primary" id="save-model" type="submit">Сохранить поставщика</button>
      </div>
      <p class="status" id="model-status" role="status"></p>
    </form>
  </section>

  <section class="panel">
    <h2>Расписание и лимиты</h2>
    <p class="hint">Окно поиска, частота фоновой проверки и расход модели.</p>
    <form id="limits-form" autocomplete="off">
      <div class="two">
        <div>
          <label class="field" for="days-back">Дней назад</label>
          <input class="input" id="days-back" type="number" min="1" step="1" value="{{.DaysBack}}">
          <p class="hint">Сколько дней назад смотреть, если точка отсчёта пуста. Учитываются только непрочитанные письма.</p>
        </div>
        <div>
          <label class="field" for="count">Максимум писем за запуск</label>
          <input class="input" id="count" type="number" min="1" max="100" step="1" value="{{.MaxEmails}}">
          <p class="hint">От 1 до 100. MailLens разбирает только непрочитанные письма в выбранном окне; это верхняя граница, остальные попадут в следующий запуск.</p>
        </div>
      </div>

      <div class="two">
        <div>
          <label class="field" for="body-chars">Символов письма для модели</label>
          <input class="input" id="body-chars" type="number" min="200" step="1" value="{{.BodyChars}}">
          <p class="hint">Минимум 200 символов. Длинные письма обрезаются.</p>
        </div>
        <div>
          <label class="field" for="cutoff">Неактуально всё, что раньше</label>
          <input class="input" id="cutoff" type="date" value="{{.Cutoff}}">
          <p class="hint">Письма раньше этой даты не попадают в дайджест. Пусто - без ограничения.</p>
        </div>
      </div>

      <div class="two">
        <div>
          <label class="field" for="min-interval">Фоновая проверка, минут</label>
          <input class="input" id="min-interval" type="number" min="0" max="10080" step="1" value="{{.MinIntervalMinutes}}">
          <p class="hint">0 - не проверять автоматически. Иначе сбор запускается не чаще указанного интервала, пока сервер или приложение работает.</p>
        </div>
        <div>
          <label class="field" for="daily-limit">Писем в день через модель</label>
          <input class="input" id="daily-limit" type="number" min="1" step="1" value="{{.DailyEmailLimit}}">
          <p class="hint">После этого числа новые письма разбираются локальными правилами, без обращения к модели.</p>
        </div>
      </div>

      <div>
        <label class="field" for="daily-token-limit">Токенов модели в день на все почты</label>
        <input class="input" id="daily-token-limit" type="number" min="1" max="10000000" step="1" value="{{.DailyTokenLimit}}">
        <p class="hint">Общий потолок для всех аккаунтов. После него сбор идёт без модели до следующего дня.</p>
      </div>

      <div class="row">
        <button class="btn btn-primary" id="save-limits" type="submit">Сохранить лимиты</button>
        <button class="btn btn-ghost" id="today" type="button">Считать прочитанное до сегодня неактуальным</button>
        <button class="btn btn-ghost" id="clear" type="button">Убрать ограничение</button>
      </div>
      <p class="status" id="limits-status" role="status">{{.LimitsStatus}}</p>
    </form>
  </section>

  <section class="panel">
    <h2>Промпт</h2>
    <label class="field" for="prompt">Инструкция для модели</label>
    <textarea class="input code" id="prompt" spellcheck="false">{{.Instructions}}</textarea>
    <p class="hint">Плейсхолдер {messages} подставляется автоматически, добавлять его не нужно.</p>
    <label class="field">Формат ответа - только чтение</label>
    <pre class="contract" id="contract">{{.Contract}}</pre>
    <p class="hint">Схема JSON и список категорий закреплены в коде. Правка инструкции не может их сломать.</p>
    <div class="row">
      <button class="btn btn-primary" id="save" type="button">Сохранить промпт</button>
    </div>
    <p class="status" id="status" role="status">{{.Status}}</p>
  </section>

  <section class="panel run-panel">
    {{template "run" .}}
  </section>

  <section class="panel">
    <h2>Система</h2>
    <dl class="facts">
      {{if .Version}}<dt>Версия</dt>
      <dd id="app-version">{{.Version}}</dd>{{end}}
      <dt>Обновление</dt>
      <dd class="update-row">
        <button class="btn btn-ghost" id="check-update" type="button">Проверить обновления</button>
        <a class="btn btn-quiet" id="release-link" href="https://github.com/Fridmak/maillens/releases/latest" target="_blank" rel="noopener">Последний релиз</a>
        <span class="update-status" id="update-status" role="status"></span>
      </dd>
      <dt>Автозапуск и уведомления</dt>
      <dd>Автозапуск - только на Windows. Уведомления - на обеих платформах.</dd>
      <dt>Фоновая работа</dt>
      <dd>На Windows - пока запущен сервер. На Android - служба с постоянным уведомлением, поэтому сбор не прерывается при свёрнутом приложении.</dd>
      <dt>Остальные возможности</dt>
      <dd>Работают одинаково на обеих платформах.</dd>
    </dl>
    <p class="hint">Кнопка проверяет последний релиз на GitHub. Установка вручную: скачайте файл для своей платформы и установите поверх.</p>
  </section>
</main>

<div class="model-sheet" id="model-sheet" hidden>
  <div class="model-backdrop" data-model-close aria-hidden="true"></div>
  <div class="model-panel" id="model-panel" role="dialog" aria-modal="true" aria-labelledby="model-sheet-title" aria-describedby="model-sheet-hint" tabindex="-1">
    <span class="model-handle" aria-hidden="true"></span>
    <div class="model-head">
      <h2 id="model-sheet-title">Выбор модели</h2>
      <button class="model-x" type="button" data-model-close aria-label="Закрыть выбор модели">&times;</button>
    </div>
    <p class="hint" id="model-sheet-hint">Найди модель в списке провайдера или впиши идентификатор вручную.</p>
    <div class="model-message" id="model-message" hidden>
      <p id="model-message-text"></p>
      <button class="btn btn-primary" id="model-key" type="button" hidden>Перейти к ключу API</button>
    </div>
    <input class="input" id="model-search" type="search" placeholder="Найти или вписать модель" autocomplete="off" autocapitalize="off" autocorrect="off" spellcheck="false" role="combobox" aria-autocomplete="list" aria-expanded="true" aria-label="Поиск модели" aria-controls="model-list">
    <div class="model-meta">
      <span id="model-count">Моделей: 0</span>
      <span id="model-note" role="status"></span>
    </div>
    <div class="model-list" id="model-list" role="listbox" aria-label="Модели"></div>
    <div class="model-foot">
      <button class="btn btn-ghost" id="model-refresh" type="button">Обновить список</button>
      <button class="btn btn-primary" id="model-close" type="button" data-model-close>Закрыть</button>
    </div>
  </div>
</div>
<script>
{{.JS}}
</script>
</body>
</html>{{end}}
`

// checkTemplate is the self-check page: two run buttons, a summary line and a
// results table filled by the script.
const checkTemplate = `{{define "check"}}<!doctype html>
<html lang="ru">
<head>
{{template "head" .}}
</head>
<body>
{{template "topbar" .}}
<main class="page">
  <section class="hero">
    <h1>Проверка</h1>
    <p class="hero-sub">Конфиг, почты, пароль, IMAP, ключ, промпт, дайджест, журнал и автозапуск.</p>
  </section>

  <div class="toolbar">
    <div class="row" style="margin:0">
      <button class="btn btn-primary" id="run" type="button">Проверить</button>
      <button class="btn btn-ghost" id="run-llm" type="button">Проверить модель (1 запрос)</button>
    </div>
  </div>

  <p class="summary" id="summary"></p>
  <div class="check-scroll">
    <table class="check-table">
      <thead>
        <tr><th>Статус</th><th>Проверка</th><th>Детали</th></tr>
      </thead>
      <tbody id="results"></tbody>
    </table>
  </div>
</main>
<script>
{{.JS}}
</script>
</body>
</html>{{end}}
`

const accountSwitchCSS = `
  .select-wrap.account-switch { margin-right: 8px; }
  .account-switch select { max-width: 220px; }
`

// mailLoginHelpTemplate explains how to create a Gmail app password.
const mailLoginHelpTemplate = `{{define "help-password"}}<!doctype html>
<html lang="ru">
<head>
{{template "head" .}}
</head>
<body>
{{template "topbar" .}}
<main class="page">
  <section class="hero">
    <h1>Пароль приложения</h1>
    <p class="hero-sub">Gmail не принимает обычный пароль аккаунта в IMAP.</p>
  </section>

  <section class="panel">
    <h2>Gmail</h2>
    <ol class="help-steps">
      <li>Включите двухэтапную аутентификацию: <a href="https://myaccount.google.com/security" target="_blank" rel="noopener">myaccount.google.com/security</a>.</li>
      <li>Откройте <a href="https://myaccount.google.com/apppasswords" target="_blank" rel="noopener">myaccount.google.com/apppasswords</a> и создайте пароль с именем MailLens.</li>
      <li>Скопируйте 16 символов и вставьте их в поле «Пароль приложения» на странице настроек.</li>
    </ol>
    <p class="hint">Пароль приложения действует только для этой почты. Обычный пароль Google не подойдёт.</p>
    <p class="hint">В рабочем или учебном аккаунте администратор может запретить пароли приложений — тогда IMAP по паролю не заработает.</p>
    <div class="row">
      <a class="btn btn-ghost" href="/settings">Назад в настройки</a>
    </div>
  </section>
</main>
</body>
</html>{{end}}
`
