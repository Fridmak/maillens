package web

// mailLoginHelpTemplate explains how to create a Gmail app password.
const mailLoginHelpTemplate = `{{define "help-password"}}<!doctype html>
<html lang="ru" data-theme="dark">
<head>
{{template "head" .}}
</head>
<body>
<a class="skip" href="#main">Перейти к инструкции</a>

<div class="shell">
  {{template "sidebar" .}}
  <div class="content">
    {{template "mobilebar" .}}
    <main class="page" id="main">
      <div class="column">
        <header class="page-head">
          <div class="head-row">
            <h1>Пароль приложения</h1>
          </div>
          <p class="head-note">Gmail не принимает обычный пароль аккаунта в IMAP.</p>
        </header>

        <section class="section">
          <div class="section-head">
            <h2>Gmail</h2>
            <p>Три шага в аккаунте Google, после которых пароль можно вставить в настройках.</p>
          </div>
          <div class="section-body">
            <ol class="help-steps">
              <li>Включите двухэтапную аутентификацию: <a href="https://myaccount.google.com/security" target="_blank" rel="noopener">myaccount.google.com/security</a>.</li>
              <li>Откройте <a href="https://myaccount.google.com/apppasswords" target="_blank" rel="noopener">myaccount.google.com/apppasswords</a> и создайте пароль с именем MailLens.</li>
              <li>Скопируйте 16 символов и вставьте их в поле «Пароль приложения» на странице настроек.</li>
            </ol>
            <p class="field-hint">Пароль приложения действует только для этой почты. Обычный пароль Google не подойдёт.</p>
            <p class="field-hint">В рабочем или учебном аккаунте администратор может запретить пароли приложений — тогда IMAP по паролю не заработает.</p>
            <div class="section-save">
              <a class="btn btn-quiet" href="/settings">Назад в настройки</a>
            </div>
          </div>
        </section>
      </div>
    </main>
  </div>
</div>

{{template "tabbar" .}}
{{template "toast" .}}
<script>
{{.Script}}
</script>
</body>
</html>{{end}}
`
