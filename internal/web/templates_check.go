package web

// checkScript is the page script for the self-check page.
//
// Rows are built with DOM calls and textContent, so a diagnostic message can
// never inject markup into the page. The verdict is assembled from the same
// three counters that the rows show.
const checkScript = `
  const checksBox = document.getElementById('checks');
  const summary = document.getElementById('summary');
  const runButton = document.getElementById('run');
  const llmButton = document.getElementById('run-llm');
  const verdictLine = document.getElementById('verdict-line');
  const verdictNote = document.getElementById('verdict-note');
  const showErrors = document.getElementById('show-errors');
  const emptyNote = document.getElementById('check-empty');
  const ICON_OK = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="8.5"></circle><path d="M8.4 12.2l2.4 2.4 4.6-4.9"></path></svg>';
  const ICON_BAD = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="8.5"></circle><path d="M9 9l6 6M15 9l-6 6"></path></svg>';
  const ICON_RUN = '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M20 11a8 8 0 1 0-2.3 6.1M20 4v7h-7"></path></svg>';

  let onlyProblems = false;
  let lastChecks = [];

  // isModelRow names the row that describes the active model.
  function isModelRow(name) {
    return /модел/i.test(String(name || ''));
  }

  // usageSuffix adds today's token count to the model row, so the check page
  // and the digest sidebar quote the same number.
  function usageSuffix() {
    const usage = window.MailLensUsage && window.MailLensUsage.current
      ? window.MailLensUsage.current()
      : null;
    if (!usage || !usage.today || typeof usage.today.tokens !== 'number') return '';
    try {
      return ' · ' + new Intl.NumberFormat('ru-RU').format(usage.today.tokens) + ' токенов сегодня';
    } catch (error) {
      return ' · ' + usage.today.tokens + ' токенов сегодня';
    }
  }

  function rowFor(check) {
    const row = document.createElement('div');
    row.className = 'check-row' + (check.ok ? '' : ' is-error');

    const name = document.createElement('div');
    name.className = 'check-name';
    const title = document.createElement('h3');
    title.textContent = check.name || 'Проверка';
    const detail = document.createElement('p');
    detail.textContent = (check.detail || '') + (isModelRow(check.name) ? usageSuffix() : '');
    name.appendChild(title);
    name.appendChild(detail);

    const status = document.createElement('div');
    status.className = 'check-status';
    status.insertAdjacentHTML('afterbegin', check.ok ? ICON_OK : ICON_BAD);
    const statusText = document.createElement('span');
    statusText.textContent = check.ok ? 'В порядке' : 'Ошибка';
    status.appendChild(statusText);

    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'btn btn-sm check-btn';
    button.setAttribute('aria-label', 'Проверить всё, включая ' + (check.name || 'проверку'));
    button.insertAdjacentHTML('afterbegin', ICON_RUN);
    const label = document.createElement('span');
    label.className = 'btn-label';
    label.textContent = 'Проверить';
    button.appendChild(label);
    button.addEventListener('click', function () {
      button.disabled = true;
      run(false).then(function (checks) {
        button.disabled = false;
        const current = checks.filter(function (item) {
          return (item.name || '') === (check.name || '');
        })[0] || check;
        if (window.MailLensToast) {
          window.MailLensToast((check.name || 'Проверка') + ': ' +
            (current.ok ? 'в порядке' : 'ошибка'));
        }
      });
    });

    row.appendChild(name);
    row.appendChild(status);
    row.appendChild(button);
    return row;
  }

  function applyFilter() {
    if (!showErrors) return;
    const rows = checksBox.querySelectorAll('.check-row');
    for (let i = 0; i < rows.length; i += 1) {
      const isProblem = rows[i].classList.contains('is-error');
      rows[i].classList.toggle('is-filtered', onlyProblems && !isProblem);
    }
    showErrors.textContent = onlyProblems ? 'Показать все' : 'Показать ошибки';
    showErrors.setAttribute('aria-pressed', String(onlyProblems));
  }

  function renderVerdict(checks) {
    const total = checks.length;
    const failed = checks.filter(function (check) { return !check.ok; }).length;
    const passed = total - failed;
    if (!verdictLine || !verdictNote) return;
    if (failed === 0) {
      verdictLine.textContent = 'Всё в порядке';
      verdictNote.textContent = total + ' из ' + total + ' проверок прошли. Действий не требуется.';
    } else {
      verdictLine.textContent = failed <= 2 ? 'Почти всё в порядке' : 'Есть проблемы';
      const names = checks.filter(function (check) { return !check.ok; })
        .map(function (check) { return check.name || 'проверка'; });
      verdictNote.textContent = passed + ' из ' + total + ' проверок прошли. Ошибка: ' +
        names.join(', ') + '.';
    }
    if (showErrors) {
      showErrors.hidden = failed === 0;
      if (failed === 0) {
        onlyProblems = false;
        showErrors.setAttribute('aria-pressed', 'false');
        showErrors.textContent = 'Показать ошибки';
      }
    }
  }

  function render(checks) {
    lastChecks = checks;
    checksBox.textContent = '';
    if (emptyNote) emptyNote.hidden = checks.length > 0;
    checks.forEach(function (check) {
      checksBox.appendChild(rowFor(check));
    });
    renderVerdict(checks);
    applyFilter();
    const failed = checks.filter(function (check) { return !check.ok; }).length;
    if (summary) {
      summary.textContent = failed
        ? 'Проблем: ' + failed + ' из ' + checks.length + '.'
        : 'Все проверки прошли: ' + checks.length + '.';
    }
  }

  async function run(includeLlm) {
    const buttons = [runButton, llmButton].filter(Boolean);
    buttons.forEach(function (button) { button.disabled = true; });
    if (llmButton) {
      const label = llmButton.querySelector('.btn-label');
      if (label) label.textContent = includeLlm ? 'Проверяю модель…' : 'Проверить модель';
    }
    if (verdictLine) verdictLine.textContent = includeLlm ? 'Проверяю модель' : 'Проверяю';
    if (verdictNote) verdictNote.textContent = 'Запросы идут по очереди, это может занять несколько секунд.';
    try {
      const response = await fetch('/api/selfcheck', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ llm: includeLlm })
      });
      if (!response.ok) throw new Error('status ' + response.status);
      const data = await response.json();
      render(data.checks || []);
      if (window.MailLensUsage) window.MailLensUsage.refresh();
    } catch (error) {
      if (verdictLine) verdictLine.textContent = 'Проверка не прошла';
      if (verdictNote) verdictNote.textContent = 'Сервер не ответил на запрос. Проверьте, что maillens запущен.';
    } finally {
      buttons.forEach(function (button) { button.disabled = false; });
      if (llmButton) {
        const label = llmButton.querySelector('.btn-label');
        if (label) label.textContent = 'Проверить модель';
      }
    }
    return lastChecks;
  }

  if (runButton) runButton.addEventListener('click', function () { run(false); });
  if (llmButton) llmButton.addEventListener('click', function () { run(true); });
  if (showErrors) {
    showErrors.addEventListener('click', function () {
      onlyProblems = !onlyProblems;
      applyFilter();
    });
  }
`

// checkTemplate is the self-check page: the verdict, the error filter, the
// rows filled by the script and the last run summary.
const checkTemplate = `{{define "check"}}<!doctype html>
<html lang="ru" data-theme="dark">
<head>
{{template "head" .}}
</head>
<body>
<a class="skip" href="#main">Перейти к проверке</a>

<div class="shell">
  {{template "sidebar" .}}
  <div class="content">
    {{template "mobilebar" .}}
    <main class="page" id="main">
      <div class="column">
        <header class="page-head">
          <div class="head-row">
            <h1>Проверка</h1>
            <div class="head-actions">
              <button class="btn btn-primary" id="run" type="button">{{icon "check-circle"}}<span class="btn-label">Проверить всё</span></button>
              <button class="btn btn-quiet" id="run-llm" type="button"><span class="btn-label">Проверить модель</span></button>
            </div>
          </div>
          <p class="head-note">Проверки конфигурации. Сеть нужна только для IMAP и модели, остальное читается с диска. <span data-usage="last-run-note">Данных о последнем прогоне нет.</span></p>

          <div class="verdict" id="verdict">
            <div class="verdict-body">
              <p class="verdict-line" id="verdict-line">Готово к проверке</p>
              <p class="verdict-note" id="verdict-note">Нажмите «Проверить всё»: ошибки попадут в журнал, но не остановят остальные проверки.</p>
            </div>
            <button class="verdict-link" type="button" id="show-errors" aria-pressed="false" hidden>Показать ошибки</button>
          </div>
        </header>

        <div class="checks" id="checks">
          <p class="check-empty" id="check-empty">Проверка ещё не запускалась.</p>
        </div>
        <p class="sr-only" role="status" id="summary"></p>

        <section class="check-foot" aria-labelledby="run-title">
          <div class="section-head">
            <h2 id="run-title">Последний прогон</h2>
            <p>Запись из журнала.</p>
          </div>
          <div class="run-log">
            <div><span class="lbl">Начало</span><b data-usage="last-run-time">—</b></div>
            <div><span class="lbl">Модель</span><b data-usage="last-run-model">—</b></div>
            <div><span class="lbl">Токенов</span><b data-usage="last-run-tokens">—</b></div>
            <div><span class="lbl">Длительность</span><b data-usage="last-run-duration">—</b></div>
            <div><span class="lbl">Сегодня</span><b><span data-usage="tokens">—</span> токенов · <span data-usage="runs">—</span> запусков</b></div>
          </div>
        </section>

        <p class="foot-note">
          {{icon "info"}}
          Проверка не меняет настройки. Ошибки попадают в журнал, но не останавливают остальные проверки.
        </p>
      </div>
    </main>
  </div>
</div>

{{template "tabbar" .}}
{{template "toast" .}}
<script>
{{.Script}}
</script>
<script>
{{.JS}}
</script>
</body>
</html>{{end}}
`
