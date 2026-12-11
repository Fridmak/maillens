package web

// digestTemplate is the digest page: the date, the verdict, the filter and
// sort toolbar, the entry stream, the empty and error states, the history
// ledger and the toast.
const digestTemplate = `{{define "entry"}}<article class="entry" data-priority="{{.Level}}" data-time="{{.SortTime}}" data-from="{{.SenderName}}" data-uid="{{.UID}}">
  <div class="entry-when" aria-hidden="true">
    <time class="entry-time" datetime="{{.DateTimeISO}}" title="{{.DateFull}}">{{.DateHuman}}</time>
    <span class="entry-cat">{{.Category}}</span>
  </div>
  <div class="entry-mark" aria-hidden="true"><span class="mark"></span></div>
  <div class="entry-body">
    <div class="entry-meta">
      <time class="entry-time-inline" datetime="{{.DateTimeISO}}" title="{{.DateFull}}">{{.DateHuman}}</time>
      <span class="entry-sender">
        <span class="entry-from">{{.SenderName}}</span>
        {{if .ShowDomain}}<span class="entry-domain" title="{{.SenderEmail}}">{{.Domain}}</span>{{end}}
      </span>
      <span class="entry-cat-inline">{{.Category}}</span>
      <span class="entry-flag">{{.Badge}}</span>
    </div>
    <h2 class="entry-title">{{.Subject}}</h2>
    <div class="entry-main">
      {{if .Summary}}<p class="entry-summary">{{.Summary}}</p>{{end}}
      {{if .HasAction}}<div class="entry-do"><span class="entry-do-label">Что сделать</span><a class="entry-action" href="{{.Link}}" target="_blank" rel="noopener">{{.Action}}</a></div>{{end}}
      <div class="entry-actions">
        <button class="entry-detail" type="button" aria-label="Показать описание: {{.Subject}}">{{icon "info"}}<span class="detail-label">Описание</span></button>
        <a class="entry-gmail" href="{{.Link}}" target="_blank" rel="noopener" data-subject="{{.Subject}}" data-search="{{.Search}}" aria-label="Открыть в Gmail: {{.Subject}}">{{icon "gmail"}}<span class="gmail-label">Gmail</span></a>
        {{if .HasUID}}<button class="entry-read" type="button" data-uid="{{.UID}}" aria-label="Пометить прочитанным: {{.Subject}}">Прочитано</button>{{end}}
      </div>
    </div>
  </div>
</article>{{end}}

{{define "ledger_group"}}<p class="ledger-day">{{.Label}}</p>
{{range .Rows}}<details class="ledger-item">
  <summary class="ledger-row">
    <span class="dot{{if eq .Level "medium"}} is-accent{{end}}{{if eq .Level "high"}} is-err{{end}}" aria-hidden="true"></span>
    <span class="ledger-title"><span class="sr-only">{{.Badge}} важность: </span>{{.Subject}}</span>
    <span class="ledger-cat">{{.Category}}</span>
    <time class="ledger-date"{{if .DateTimeISO}} datetime="{{.DateTimeISO}}"{{end}}>{{.TimeLabel}}</time>
  </summary>
  <div class="ledger-detail">
    <p class="ledger-meta">{{if .HasCategory}}<span>{{.Category}}</span>{{end}}{{if .HasReceived}}<span>получено {{.Received}}</span>{{end}}{{if .HasProcessed}}<span>прочитано {{.Processed}}</span>{{end}}</p>
    {{if .HasSummary}}<p class="entry-summary">{{.Summary}}</p>{{else}}<p class="entry-summary">Краткое содержание не сохранилось: запись сделана до обновления.</p>{{end}}
    {{if .HasAction}}<p class="entry-summary"><b>Что сделать:</b> {{.Action}}</p>{{end}}
    <a class="entry-gmail" href="{{.Link}}" target="_blank" rel="noopener" data-subject="{{.Subject}}" data-search="{{.Search}}">{{icon "gmail"}}Открыть в Gmail</a>
  </div>
</details>
{{end}}{{end}}

{{define "digest"}}<!doctype html>
<html lang="ru" data-theme="dark">
<head>
{{template "head" .}}
</head>
<body data-account="{{.AccountID}}" data-view="grid">
<a class="skip" href="#main">Перейти к дайджесту</a>

<div class="shell">
  {{template "sidebar" .}}
  <div class="content">
    {{template "mobilebar" .}}
    <main class="page" id="main">
      <div class="column">
        <header class="page-head">
          <div class="head-row">
            <h1>{{.DateLabel}}</h1>
            <div class="head-stats">
              <div class="head-stat"><b id="statCount">{{.CountAll}}</b><span id="statCountLabel">{{if .CountAll}}{{pluralRU .CountAll "письмо" "письма" "писем"}}{{else}}писем{{end}}</span></div>
              <div class="head-stat" id="statMinutesWrap"{{if not .ReadingMin}} hidden{{end}}><b id="statMinutes">~{{.ReadingMin}} мин</b><span>чтения</span></div>
            </div>
          </div>
          {{if .Mode}}<p class="head-note" id="digestMode">{{.Mode}}</p>{{end}}

          <div class="verdict{{if eq .VerdictState "empty"}} is-empty{{end}}" id="verdict">
            <div class="verdict-body">
              <p class="verdict-line" id="verdictLine">{{.VerdictLine}}</p>
              <p class="verdict-note" id="verdictNote">{{.VerdictNote}}</p>
              <div class="verdict-bar" id="verdictBar"{{if not .ShowProgress}} hidden{{end}}><span id="verdictFill" style="transform:scaleX({{.PercentScale}})"></span></div>
            </div>
            <a class="verdict-link" id="verdictLink" href="/check" hidden>Проверить настройки</a>
          </div>

          <div class="toolbar" id="toolbar">
            <div class="tabs" id="filters" role="group" aria-label="Фильтр по важности">
              <button class="tab" type="button" data-filter="all" aria-pressed="true">Все <em>{{.CountAll}}</em></button>
              <button class="tab" type="button" data-filter="high" aria-pressed="false">Высокие <em>{{.CountHigh}}</em></button>
              <button class="tab" type="button" data-filter="medium" aria-pressed="false">Средние <em>{{.CountMed}}</em></button>
              <button class="tab" type="button" data-filter="low" aria-pressed="false">Низкие <em>{{.CountLow}}</em></button>
            </div>
            <div class="tools">
              <label class="sort">
                <span class="sr-only">Сортировка дайджеста</span>
                <select id="sortSelect">
                  <option value="important" selected>Сначала важные</option>
                  <option value="newest">Сначала новые</option>
                  <option value="oldest">Сначала старые</option>
                  <option value="sender">По отправителю</option>
                </select>
                {{icon "chevron-down"}}
              </label>
              <label class="search">
                {{icon "search"}}
                <span class="sr-only">Поиск по дайджесту: отправитель, тема, категория</span>
                <input type="search" id="digest-search" placeholder="Найти письмо…" autocomplete="off" spellcheck="false">
              </label>
              <button class="btn btn-quiet view-btn" type="button" id="view-toggle" aria-label="Показать списком" aria-pressed="true">
                <span class="view-icon-grid">{{icon "grid"}}</span>
                <span class="view-icon-list">{{icon "list"}}</span>
              </button>
              {{template "run_compact" .}}
            </div>
          </div>
        </header>

        <section class="stream" id="list" aria-label="Новые письма"{{if not .HasItems}} hidden{{end}}>
          {{range .Items}}{{template "entry" .}}
          {{end}}
        </section>
        <p class="sr-only" role="status" id="liveStatus"></p>

        <div class="stream-empty" id="listEmpty" hidden>
          <span id="listEmptyText">Новых писем по этому фильтру нет.</span>
          <button class="btn btn-quiet" type="button" id="resetFilter">Показать все</button>
        </div>

        <div class="state-card" id="stateEmpty"{{if .HasItems}} hidden{{end}}>
          <p>{{if .HasGenerated}}Последний сбор — {{.Generated}}. {{end}}{{if .Cutoff}}Точка отсчёта — {{.Cutoff}}.{{end}}</p>
          <p class="state-actions"><button class="btn btn-primary" type="button" data-run-proxy>{{if .RunFirst}}Собрать дайджест{{else}}Пересобрать{{end}}</button> <a class="btn btn-quiet" href="/settings">Настроить почту</a></p>
        </div>

        <div class="state-card" id="stateError" role="alert" hidden>
          <p><b>Не удалось загрузить дайджест.</b> Сервер не ответил на <code class="mono-inline">/api/digest</code>. Проверьте, что запущен <code class="mono-inline">maillens</code>.</p>
          <p class="state-actions"><button class="btn btn-quiet" type="button" id="retryDigest">Повторить</button> <a class="btn btn-quiet" href="/check">Открыть проверку</a></p>
        </div>

        <div class="read-all" id="readAllWrap"{{if not .HasItems}} hidden{{end}}>
          <button type="button" id="readAll"><span id="readAllLabel">Прочитать все</span> <span class="pill-count" id="readAllCount">{{.CountAll}}</span></button>
          <span>Отметит дайджест прочитанным здесь. В Gmail письма останутся непрочитанными.</span>
        </div>

        <details class="ledger" id="historySection"{{if not .HasHistory}} hidden{{end}}>
          <summary>
            <span class="ledger-sum">{{icon "chevron"}}История</span>
            <span class="ledger-counts" id="historyCount">{{.HistoryLabel}}</span>
          </summary>
          <div class="ledger-body">
            <div class="ledger-tools" id="historySort" role="group" aria-label="Сортировка истории">
              <button type="button" data-hsort="date" aria-pressed="true">По дате</button>
              <button type="button" data-hsort="important" aria-pressed="false">По важности</button>
            </div>
            <div id="historyList">{{range .History}}{{template "ledger_group" .}}{{else}}<p class="check-empty">Пока ничего не обработано.</p>{{end}}</div>
          </div>
        </details>

        <p class="foot-note">
          {{icon "lock"}}
          Письма лежат в SQLite на этом компьютере. В модель уходят тема, отправитель и дата, а тело — только если приватный режим выключен. Размер пакета зависит от провайдера.
        </p>
      </div>
    </main>
  </div>
</div>

<dialog class="detail-sheet" id="detailSheet" aria-labelledby="detailTitle">
  <div class="detail-head">
    <p class="detail-meta" id="detailMeta"></p>
    <button class="detail-close" type="button" data-detail-close aria-label="Закрыть описание">{{icon "close"}}</button>
  </div>
  <h2 class="detail-title" id="detailTitle"></h2>
  <p class="detail-summary" id="detailSummary"></p>
  <div class="detail-action" id="detailAction" hidden>
    <span>Что сделать</span>
    <p id="detailActionText"></p>
  </div>
  <div class="detail-actions">
    <a class="entry-gmail" id="detailGmail" href="#" target="_blank" rel="noopener">{{icon "gmail"}}<span>Открыть в Gmail</span></a>
    <button class="entry-read" id="detailRead" type="button">Прочитано</button>
  </div>
</dialog>

<dialog class="detail-sheet" id="mailOpenSheet" aria-labelledby="mailOpenTitle">
  <div class="sheet-handle" aria-hidden="true"></div>
  <div class="detail-head">
    <p class="detail-meta">Gmail на телефоне</p>
    <button class="detail-close" type="button" id="mailOpenClose" aria-label="Закрыть">{{icon "close"}}</button>
  </div>
  <h2 class="detail-title" id="mailOpenTitle">Открыть письмо в Gmail</h2>
  <p class="detail-summary">На телефоне Gmail может не открыть письмо по ссылке. Вставьте запрос в поиск Gmail — он найдёт это письмо.</p>
  <div class="mail-copy-label">Запрос для Gmail</div>
  <div class="mail-copy-card">
    <div class="mail-copy-main">
      <div class="mail-copy-subject" id="mailOpenSubjectBox"></div>
      <div class="mail-copy-hint">Нажмите кнопку, чтобы скопировать запрос поиска</div>
    </div>
    <button class="mail-copy-btn" id="mailOpenCopyBtn" type="button" aria-label="Скопировать запрос поиска">{{icon "copy"}}</button>
  </div>
  <div class="mail-copy-status"><span class="saved" id="mailOpenStatus" role="status" aria-live="polite"></span></div>
  <div class="detail-actions mail-open-actions">
    <a class="btn btn-primary mail-open-link" id="mailOpenLink" href="https://mail.google.com/mail/" target="_blank" rel="noopener">{{icon "gmail"}}<span>Открыть Gmail</span></a>
  </div>
</dialog>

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
