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
	Generated  string
	Mode       string
	CountText  string
	Cutoff     string
	Note       string
	HasNote    bool
	Complete   bool
	Scanned    int
	Target     int
	Percent    int
	CountAll   int
	CountHigh  int
	CountMed   int
	CountLow   int
	HasItems   bool
	Items      []cardView
	EmptyNote  string
	History    []historyView
	HasHistory bool
	JS         template.JS
}

// settingsPage is the data of the settings page.
type settingsPage struct {
	pageHead
	Model        string
	MaxEmails    int
	Cutoff       string
	Instructions string
	Contract     string
	Status       string
	JS           template.JS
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
  .two { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
  @media (max-width: 640px) { .two { grid-template-columns: 1fr; } }
`

// checkCSS styles the result table of the self-check page.
const checkCSS = `
  .check-table {
    width: 100%; border-collapse: collapse;
    background: var(--surface); border: 1px solid var(--border);
    border-radius: var(--radius-md); box-shadow: var(--shadow-sm);
    overflow: hidden;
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
  .check-table tbody tr:hover { background: var(--surface-2); }
  .check-state { font-weight: 700; font-size: 12px; white-space: nowrap; }
  .check-state.ok { color: var(--ok); }
  .check-state.bad { color: var(--high); }
  .check-name { font-weight: 600; white-space: nowrap; }
  .check-detail { color: var(--muted); font-size: 13px; word-break: break-word; }
  .summary { margin: 16px 0 12px; font-weight: 600; }
`

// settingsScript is the page script for the settings form.
//
// It talks to the same /api/prompt and /api/refresh routes as the Python
// version: a GET returns the current values, a POST saves prompt, model, limit
// and cutoff. The script is static and contains no user data.
const settingsScript = `
  const promptBox = document.getElementById('prompt');
  const modelBox = document.getElementById('model');
  const cutoffBox = document.getElementById('cutoff');
  const countBox = document.getElementById('count');
  const status = document.getElementById('status');

  async function load() {
    try {
      const response = await fetch('/api/prompt');
      const data = await response.json();
      promptBox.value = data.prompt || '';
      modelBox.value = data.model || 'deepseek-v4.1-flash';
      cutoffBox.value = data.cutoff || '';
      countBox.value = data.max_emails || 10;
      const contractBox = document.getElementById('contract');
      if (contractBox) contractBox.textContent = data.contract || '';
      describe();
    } catch (error) {
      status.textContent = 'Не удалось загрузить настройки. Проверь, что сервер запущен.';
    }
  }

  function describe() {
    const value = cutoffBox.value;
    status.textContent = value
      ? 'Точка отсчёта: всё раньше ' + value + ' не попадает в дайджест.'
      : 'Ограничения по дате нет.';
  }

  async function save(promptToo) {
    const body = { cutoff: cutoffBox.value };
    if (promptToo) {
      body.prompt = promptBox.value;
      body.model = modelBox.value;
      body.max_emails = Number(countBox.value);
    }
    status.textContent = 'Сохраняю...';
    try {
      const response = await fetch('/api/prompt', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body)
      });
      if (!response.ok) {
        status.textContent = 'Ошибка сохранения. Проверь значения полей.';
        return;
      }
    } catch (error) {
      status.textContent = 'Сервер не ответил. Настройки не сохранены.';
      return;
    }
    status.textContent = promptToo
      ? 'Сохранено.'
      : 'Точка отсчёта сохранена: ' + (cutoffBox.value || 'без ограничения') +
        '. Нажми «Пересобрать дайджест», чтобы применить.';
  }

  document.getElementById('save').addEventListener('click', () => save(true));
  document.getElementById('today').addEventListener('click', () => {
    const now = new Date();
    const iso = new Date(now.getTime() - now.getTimezoneOffset() * 60000).toISOString().slice(0, 10);
    cutoffBox.value = iso;
    save(false);
  });
  document.getElementById('clear').addEventListener('click', () => {
    cutoffBox.value = '';
    save(false);
  });
  document.getElementById('rebuild').addEventListener('click', async () => {
    status.textContent = 'Запускаю сбор...';
    try {
      const response = await fetch('/api/refresh', { method: 'POST' });
      if (response.status === 409) {
        status.textContent = 'Сбор уже идёт. Дождись окончания.';
        return;
      }
      if (response.status === 429) {
        status.textContent = 'Слишком часто. Подожди минуту.';
        return;
      }
      status.textContent = 'Сбор запущен. Дайджест обновится через минуту.';
    } catch (error) {
      status.textContent = 'Сервер не ответил на запуск сбора.';
    }
  });

  load();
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
}).Parse(sharedTemplates + digestTemplate + settingsTemplate + checkTemplate))

// sharedTemplates contains the head and the top bar reused by all pages.
const sharedTemplates = `{{define "head"}}<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{.Title}}</title>
<link rel="icon" href="{{.Favicon}}">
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
<body>
{{template "topbar" .}}
<main class="page">
  <section class="hero">
    <h1>Дайджест почты</h1>
    <p class="hero-sub">Собрано {{.Generated}}</p>
    <div class="meta-row">
      {{if .Mode}}<span class="chip"><span class="chip-dot" aria-hidden="true"></span>{{.Mode}}</span>{{end}}
      <span class="chip"><span class="chip-num" id="countChip">{{.CountText}}</span></span>
      {{if .Cutoff}}<span class="chip">точка отсчёта: {{.Cutoff}}</span>{{end}}
    </div>
  </section>

  <div class="banner banner-note" id="noteBanner"{{if not .HasNote}} hidden{{end}}><div><strong id="noteText">{{.Note}}</strong></div></div>

  <div class="banner" id="progressBanner" role="status"{{if .Complete}} hidden{{end}}>
    <span class="spinner" aria-hidden="true"></span>
    <div>
      <strong>Идёт сбор дайджеста</strong>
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

  <section class="list" id="list" aria-label="Новые письма"{{if not .HasItems}} hidden{{end}}>
    {{range .Items}}{{template "card" .}}
    {{end}}
  </section>
  <p class="sr-only" role="status" id="liveStatus"></p>

  <div class="list-empty" id="listEmpty" hidden>
    <span id="listEmptyText">Новых писем по этому фильтру нет.</span>
    <button class="btn btn-ghost" type="button" id="resetFilter">Показать все</button>
  </div>

  <div class="state-card" id="stateEmpty"{{if .HasItems}} hidden{{end}}>
    <span class="state-icon ok" aria-hidden="true">
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5.5" width="18" height="13" rx="3"></rect><path d="m4.5 8 7.5 5 7.5-5"></path></svg>
    </span>
    <h2>Новых писем нет</h2>
    <p id="stateEmptyText">{{.EmptyNote}}</p>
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

// settingsTemplate is the settings page: model, limit, cutoff, prompt,
// read-only contract, status and action buttons.
const settingsTemplate = `{{define "settings"}}<!doctype html>
<html lang="ru">
<head>
{{template "head" .}}
</head>
<body>
{{template "topbar" .}}
<main class="page">
  <section class="hero">
    <h1>Настройки</h1>
    <p class="hero-sub">Промпт, модель, лимит писем и точка отсчёта.</p>
  </section>

  <section class="panel">
    <h2>Модель и лимит</h2>
    <div class="two">
      <div>
        <label class="field" for="model">Модель</label>
        <input class="input" id="model" value="{{.Model}}">
        <p class="hint">Идентификатор модели передаётся в каждом запросе к API.</p>
      </div>
      <div>
        <label class="field" for="count">Писем за запуск</label>
        <input class="input" id="count" type="number" min="1" max="100" step="1" value="{{.MaxEmails}}">
        <p class="hint">От 1 до 100 — сколько писем разбирать за один запуск.</p>
      </div>
    </div>
  </section>

  <section class="panel">
    <h2>Точка отсчёта</h2>
    <label class="field" for="cutoff">Неактуально всё, что раньше</label>
    <input class="input" id="cutoff" type="date" value="{{.Cutoff}}">
    <p class="hint">Письма раньше этой даты не попадают в дайджест. Пусто — без ограничения. Письма самой даты остаются.</p>
    <div class="row">
      <button class="btn btn-ghost" id="today" type="button">Считать прочитанное до сегодня неактуальным</button>
      <button class="btn btn-ghost" id="clear" type="button">Убрать ограничение</button>
    </div>
  </section>

  <section class="panel">
    <h2>Промпт</h2>
    <label class="field" for="prompt">Инструкция для модели</label>
    <textarea class="input code" id="prompt" spellcheck="false">{{.Instructions}}</textarea>
    <p class="hint">Плейсхолдер {messages} подставляется автоматически, добавлять его не нужно.</p>
    <label class="field">Формат ответа — только чтение</label>
    <pre class="contract" id="contract">{{.Contract}}</pre>
    <p class="hint">Схема JSON и список категорий закреплены в коде. Правка инструкции не может их сломать.</p>
  </section>

  <div class="row">
    <button class="btn btn-primary" id="save" type="button">Сохранить</button>
    <button class="btn btn-ghost" id="rebuild" type="button">Пересобрать дайджест</button>
  </div>
  <p class="status" id="status" role="status">{{.Status}}</p>
</main>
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
    <p class="hero-sub">Конфиг, IMAP, ключ, промпт, state и автозапуск.</p>
  </section>

  <div class="toolbar">
    <div class="row" style="margin:0">
      <button class="btn btn-primary" id="run" type="button">Проверить</button>
      <button class="btn btn-ghost" id="run-llm" type="button">Проверить модель (1 запрос)</button>
    </div>
  </div>

  <p class="summary" id="summary"></p>
  <table class="check-table">
    <thead>
      <tr><th>Статус</th><th>Проверка</th><th>Детали</th></tr>
    </thead>
    <tbody id="results"></tbody>
  </table>
</main>
<script>
{{.JS}}
</script>
</body>
</html>{{end}}
`
