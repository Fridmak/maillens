package web

import (
	"html/template"

	"github.com/Fridmak/maillens/internal/domain"
)

// pageTemplates holds every page and shared block.
var pageTemplates = template.Must(template.New("maillens").Funcs(template.FuncMap{
	"icon":     icon,
	"pluralRU": domain.PluralRU,
}).Parse(sharedTemplates + digestTemplate + settingsTemplate + checkTemplate + mailLoginHelpTemplate))

// sharedTemplates contains the head, the sidebar and the mobile chrome reused
// by every page.
const sharedTemplates = `{{define "head"}}<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="color-scheme" content="dark light">
<meta name="theme-color" content="#0a0a0a">
<title>{{.Title}}</title>
<link rel="icon" href="{{.Favicon}}">
<link rel="manifest" href="/manifest.webmanifest">
<link rel="apple-touch-icon" href="/assets/icon-192.png">
<link rel="preload" href="/assets/fonts/manrope-cyr.woff2" as="font" type="font/woff2" crossorigin>
<script>
(function () {
  try {
    var theme = localStorage.getItem('mailLens.theme');
    if (theme === 'light' || theme === 'dark') {
      document.documentElement.setAttribute('data-theme', theme);
      var meta = document.querySelector('meta[name="theme-color"]');
      if (meta) meta.setAttribute('content', theme === 'light' ? '#ffffff' : '#0a0a0a');
    }
    if (localStorage.getItem('mailLens.view') === 'grid') {
      document.documentElement.setAttribute('data-view', 'grid');
    }
  } catch (error) { /* storage is optional */ }
})();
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

{{define "theme_switch"}}<div class="theme-switch" role="group" aria-label="Тема оформления">
  <button class="theme-btn" type="button" data-theme-btn="light" aria-label="Светлая тема" aria-pressed="false">{{icon "sun"}}</button>
  <button class="theme-btn" type="button" data-theme-btn="dark" aria-label="Тёмная тема" aria-pressed="true">{{icon "moon"}}</button>
</div>{{end}}

{{define "sidebar"}}<aside class="sidebar" aria-label="Навигация и аккаунты">
  <a class="brand" href="/">
    <img class="brand-icon" src="/favicon.svg" alt="" width="26" height="26">
    <span class="brand-name">MailLens</span>
    {{if .Version}}<span class="brand-tail">v{{.Version}}</span>{{end}}
  </a>

  <p class="side-label">Аккаунты</p>
  <div class="accounts" id="side-accounts"{{if .Accounts}} data-rendered="1"{{end}}>
    {{range .Accounts}}<a class="account{{if .Active}} is-active{{end}}" href="/open/{{.ID}}">
      <span class="account-mono" aria-hidden="true">{{.Initials}}</span>
      <span class="account-body">
        <span class="account-mail" title="{{.Email}}">{{.Email}}</span>
        <span class="account-note">{{if .PrivateMode}}{{icon "lock"}}приватный режим{{else if .Active}}основной{{else}}нажмите, чтобы открыть{{end}}</span>
      </span>
    </a>
    {{end}}
  </div>
  <a class="account-add" href="/settings#mail">{{icon "plus"}}Добавить аккаунт</a>

  <nav class="nav" aria-label="Разделы">
    {{range .Nav}}<a class="nav-item" href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{icon .Icon}}{{.Label}}{{if .HasCount}}<span class="nav-count" data-nav-count>{{.Count}}</span>{{end}}</a>
    {{end}}
  </nav>

  {{if eq .Page "digest"}}{{template "side_today" .}}{{else if eq .Page "settings"}}{{template "side_sections" .}}{{end}}

  <div class="side-foot">
    <div class="provider-mini" id="usage-provider" hidden>
      <div class="provider-mini-head">
        <span class="dot is-ok" aria-hidden="true"></span>
        <b data-usage="provider-name">—</b>
        <span class="provider-mini-tail" data-usage="provider-quota">—</span>
      </div>
      <div class="bar" aria-hidden="true"><span data-usage="provider-bar"></span></div>
      <div class="provider-mini-note"><span data-usage="provider-quota-note">—</span> · <a href="/settings#model">Модель</a></div>
    </div>
    {{template "theme_switch" .}}
  </div>
</aside>{{end}}

{{define "side_today"}}<div class="side-block">
  <p class="side-label">Сегодня</p>
  <div class="side-dl">
    <div><span>Следующая проверка</span><b data-usage="next-run">—</b></div>
    <div><span>Последний прогон</span><b data-usage="last-run-time">—</b></div>
    <div><span>Токены</span><b><span data-usage="tokens">—</span> сегодня</b></div>
    <div><span>В дайджесте</span><b data-side-count>{{.CountText}}</b></div>
    <div><span>Ожидают</span><b data-side-pending>{{.Pending}}</b></div>
  </div>
</div>{{end}}

{{define "side_sections"}}<div class="side-block">
  <p class="side-label">Разделы</p>
  {{range .Sections}}<a class="side-row" href="{{.Href}}" data-section-link="{{.ID}}">{{.Label}}</a>
  {{end}}
</div>{{end}}

{{define "mobilebar"}}<div class="mobile-bar">
  <a class="brand" href="/">
    <img class="brand-icon" src="/favicon.svg" alt="" width="26" height="26">
    <span class="brand-name">MailLens</span>
  </a>
  <div class="mobile-account-slot" id="mobile-account-slot"></div>
  <div class="mobile-actions"><button class="theme-single" type="button" data-theme-toggle aria-label="Сменить тему"><span class="theme-ic-sun">{{icon "sun"}}</span><span class="theme-ic-moon">{{icon "moon"}}</span></button>{{template "theme_switch" .}}</div>
</div>{{end}}

{{define "tabbar"}}<nav class="tabbar" aria-label="Разделы">
  {{range .Nav}}<a class="tabbar-item" href="{{.Href}}"{{if .Current}} aria-current="page"{{end}}>{{icon .Icon}}{{.Label}}</a>
  {{end}}
</nav>{{end}}

{{define "toast"}}<div class="toast" id="toast" role="status" aria-live="polite"><span class="toast-ok">{{icon "check"}}</span><span class="toast-err">{{icon "error"}}</span><span id="toast-text"></span></div>{{end}}

{{define "run"}}<div class="run" data-run>
  <div class="head-actions">
    <button class="btn btn-primary" id="run-start" type="button" data-run-start{{if .RunFirst}} data-run-first="1"{{end}}>{{icon "refresh"}}<span class="btn-label" data-run-label>{{if .RunFirst}}Собрать дайджест{{else if .Pending}}Собрать ещё{{else}}Пересобрать дайджест{{end}}</span></button>
    <a class="btn btn-quiet" id="run-open" href="/" data-run-open hidden>Открыть дайджест</a>
  </div>
  <p class="run-hint" data-run-hint>{{.RunHint}}</p>
  <p class="run-status" data-run-status></p>
  <div class="run-progress" data-run-progress role="progressbar" aria-label="Ход сбора дайджеста" aria-valuemin="0" aria-valuemax="100" aria-valuenow="0" hidden><span data-run-bar></span></div>
  <p class="sr-only" data-run-live aria-live="polite"></p>
</div>{{end}}

{{define "run_compact"}}<div class="run run-inline" data-run>
  <button class="btn btn-primary" id="run-start" type="button" data-run-start aria-label="Обновить дайджест">{{icon "refresh"}}<span class="btn-label" data-run-label>{{if .RunFirst}}Собрать дайджест{{else}}Обновить{{end}}</span></button>
  <a class="btn btn-quiet" id="run-open" href="/" data-run-open hidden>Открыть дайджест</a>
</div>{{end}}
`
