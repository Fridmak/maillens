package web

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
