package web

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
