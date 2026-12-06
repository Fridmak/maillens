package web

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
