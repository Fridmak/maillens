package web

import "html/template"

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
