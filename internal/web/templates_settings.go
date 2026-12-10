package web

// settingsTemplate is the settings page: mailbox, model, schedule and limits,
// prompt and system sections. Every section owns its form and its save button,
// matching the /api/settings and /api/provider/update endpoints.
const settingsTemplate = `{{define "settings"}}<!doctype html>
<html lang="ru" data-theme="dark">
<head>
{{template "head" .}}
</head>
<body data-account="{{.AccountID}}" data-provider="{{.ActiveProvider}}">
<a class="skip" href="#main">Перейти к настройкам</a>

<div class="shell">
  {{template "sidebar" .}}
  <div class="content">
    {{template "mobilebar" .}}
    <main class="page" id="main">
      <div class="column">
        <header class="page-head">
          <div class="head-row">
            <h1>Настройки</h1>
            <div class="head-stats">
              <div class="head-stat"><b data-usage="tokens">—</b><span>токенов сегодня</span></div>
              <div class="head-stat"><b><span data-quota-requests>—</span> / <span data-quota-limit>—</span></b><span>запросов</span></div>
            </div>
          </div>
          <p class="head-note">Настройки пишутся в config.json, пароли и ключи — в secrets.db. Ничего не синхронизируется и не покидает этот компьютер.</p>
        </header>

        <p class="status" id="secret-problem" role="alert"{{if not .SecretProblem}} hidden{{end}}>{{.SecretProblem}}</p>

        <div class="notice notice-privacy" id="privacy-warning" role="note"{{if not .PrivacyWarning}} hidden{{end}}>
          {{icon "alert"}}
          <div class="notice-body">
            <p><b id="privacy-emails">{{.PrivacyEmails}}</b> — приватный режим выключен, активен публичный провайдер. В публичный сервис уйдёт тело писем этих ящиков. Включите приватный режим или выберите локального провайдера.</p>
            <div class="notice-actions"{{if not .PrivacyActive}} hidden{{end}}>
              <button class="btn" type="button" id="enable-private">Включить приватный режим</button>
            </div>
          </div>
        </div>

        <section class="section" id="mail" aria-labelledby="mail-title">
          <div class="section-head">
            <h2 id="mail-title">Почта</h2>
            <p>Ящики Gmail по IMAP и паролю приложения. Пароли лежат в secrets.db, в config.json секретов нет.</p>
          </div>
          <div class="section-body">
            <div class="panel-list">
              <div class="panel is-active">
                <div class="panel-head">
                  <span class="panel-title">{{if .Email}}{{.Email}}{{else}}Новый ящик{{end}}</span>
                  <span class="chip is-ok"><i class="chip-dot" aria-hidden="true"></i>Активный</span>
                </div>
                <form id="mail-form" class="panel-body" autocomplete="off">
                  <div class="field">
                    <label for="email">Адрес почты</label>
                    <div class="field-control">
                      <input class="input mono" id="email" type="email" required placeholder="you@gmail.com" value="{{.Email}}" autocapitalize="off" autocorrect="off" spellcheck="false">
                      <p class="field-hint">Адрес, с которого MailLens читает письма.</p>
                    </div>
                  </div>
                  <div class="field">
                    <label for="imap-host">IMAP-сервер</label>
                    <div class="field-control">
                      <input class="input mono" id="imap-host" type="text" placeholder="imap.gmail.com" value="{{.IMAPHost}}" autocapitalize="off" autocorrect="off" spellcheck="false">
                      <p class="field-hint">Имя хоста без схемы и порта. Для Gmail: imap.gmail.com.</p>
                    </div>
                  </div>
                  <div class="field">
                    <label for="password">Пароль приложения</label>
                    <div class="field-control">
                      <input class="input mono" id="password" type="password" autocomplete="new-password" placeholder="оставьте пустым, чтобы не менять">
                      <p class="field-hint">Статус: <span id="password-state">{{if .PasswordSet}}задан{{else}}не задан{{end}}</span>. <a href="/help/mail-password">Где взять пароль приложения?</a> Хранится в secrets.db: DPAPI на Windows, Keystore на Android, AES-GCM на Linux.</p>
                    </div>
                  </div>
                  <div class="field">
                    <span class="field-label">Приватный режим</span>
                    <div class="field-control">
                      <label class="switch">
                        <input id="private-mode" type="checkbox" role="switch"{{if .PrivateMode}} checked{{end}}>
                        <span class="switch-track" aria-hidden="true"></span>
                        <span class="switch-text" data-switch-text>{{if .PrivateMode}}тело письма остаётся локально{{else}}модель видит тело письма{{end}}</span>
                      </label>
                      <p class="switch-note">Выключен — тело письма уходит в модель вместе с темой, отправителем и датой. Включён — уходят только тема, отправитель и дата.</p>
                    </div>
                  </div>
                  <div class="section-save">
                    <button class="btn btn-primary" id="save-mail" type="submit">Сохранить почту</button>
                    <span class="saved" id="mail-status" role="status"></span>
                  </div>
                  <div class="danger-row">
                    <button class="btn btn-quiet btn-danger" id="account-remove" type="button"{{if le (len .Accounts) 1}} disabled{{end}}>Удалить ящик</button>
                    <span class="field-hint">Удаляет журнал, историю и дайджест этого ящика. Пароль в secrets.db стирается. Отменить нельзя.</span>
                  </div>
                </form>
              </div>

              <div class="panel" id="switch-panel">
                <div class="panel-head">
                  <span class="panel-title">Другая почта</span>
                  <span class="panel-sub">переключение активного ящика</span>
                </div>
                <form id="account-form" class="panel-body" method="post" action="/settings">
                  <div class="field">
                    <label for="account-select">Аккаунт</label>
                    <div class="field-control">
                      <div class="input-group">
                        <select class="select" id="account-select" name="account">
                          {{range .Accounts}}<option value="{{.ID}}"{{if .Active}} selected{{end}}>{{.Email}}</option>
                          {{end}}
                        </select>
                        <noscript><button class="btn" type="submit">Переключить</button></noscript>
                      </div>
                      <p class="field-hint">У каждого ящика свой журнал, дайджест и история.</p>
                    </div>
                  </div>
                </form>
              </div>
            </div>

            <div class="section-save">
              <button class="btn" id="account-add-open" type="button">{{icon "plus"}}Добавить аккаунт</button>
            </div>

            <div class="panel" id="account-add-form" hidden>
              <div class="panel-head">
                <span class="panel-title">Новый ящик</span>
                <span class="panel-sub">до 5 почт</span>
              </div>
              <div class="panel-body">
                <div class="grid-2">
                  <div class="field loose">
                    <label for="new-email">Новая почта</label>
                    <div class="field-control">
                      <input class="input mono" id="new-email" type="email" placeholder="you@gmail.com" autocapitalize="off" autocorrect="off" spellcheck="false">
                    </div>
                  </div>
                  <div class="field loose">
                    <label for="new-imap">Сервер IMAP</label>
                    <div class="field-control">
                      <input class="input mono" id="new-imap" type="text" value="imap.gmail.com" autocapitalize="off" autocorrect="off" spellcheck="false">
                    </div>
                  </div>
                </div>
                <div class="field loose">
                  <label for="new-password">Пароль приложения</label>
                  <div class="field-control">
                    <input class="input mono" id="new-password" type="password" autocomplete="new-password" placeholder="пароль приложения Gmail">
                  </div>
                </div>
                <label class="switch">
                  <input id="new-private" type="checkbox" role="switch"{{if .PrivateDefault}} checked{{end}}>
                  <span class="switch-track" aria-hidden="true"></span>
                  <span class="switch-text">приватный режим для этой почты</span>
                </label>
                <p class="switch-note" id="new-private-note"{{if not .PrivateDefault}} hidden{{end}}>Публичный провайдер: отправляются только тема, отправитель и дата.</p>
                <div class="section-save">
                  <button class="btn btn-primary" id="account-add" type="button">Добавить</button>
                  <button class="btn btn-quiet" id="account-add-cancel" type="button">Отмена</button>
                </div>
              </div>
            </div>
          </div>
        </section>

        <section class="section" id="model" aria-labelledby="model-title">
          <div class="section-head">
            <h2 id="model-title">Модель</h2>
            <p>Провайдер решает, куда уйдёт текст письма. Переключение меняет только будущие запросы.</p>
          </div>
          <div class="section-body">
            <div class="field">
              <label for="provider-select">Поставщик</label>
              <div class="field-control">
                <form id="provider-form" class="account-pick">
                  <div class="input-group">
                    <select class="select" id="provider-select">
                      {{range .Providers}}<option value="{{.ID}}" data-name="{{.Name}}" data-base-url="{{.BaseURL}}" data-model="{{.Model}}" data-max-tokens="{{.MaxTokens}}" data-keyless="{{.Keyless}}" data-batch-size="{{.BatchSize}}" data-min-interval="{{.MinIntervalSeconds}}" data-public="{{.Public}}" data-note="{{.Note}}" data-models="{{.Models}}" data-key-set="{{.KeySet}}" data-key-masked="{{.KeyMasked}}"{{if .Active}} selected{{end}}>{{.Name}}</option>
                      {{end}}
                    </select>
                    <button class="btn" id="provider-test" type="button">Проверить</button>
                    <button class="btn btn-danger" id="provider-remove" type="button"{{if le (len .Providers) 1}} disabled{{end}}>Удалить</button>
                  </div>
                </form>
                <p class="field-hint">Активный профиль развёрнут ниже. Ключ хранится отдельно и показывается только маской.</p>
                <p class="saved" id="provider-test-status" role="status" aria-live="polite"></p>
              </div>
            </div>

            {{range .Providers}}{{if .Active}}
            <div class="panel is-active">
              <div class="panel-head">
                <span class="panel-title">{{.Name}}</span>
                <span class="chip is-ok"><i class="chip-dot" aria-hidden="true"></i>Активный</span>
                <span class="panel-sub">{{.Model}}</span>
              </div>
              <form id="model-form" class="panel-body" autocomplete="off">
                <div class="field">
                  <label for="provider-name">Название</label>
                  <div class="field-control">
                    <input class="input" id="provider-name" value="{{.Name}}" maxlength="60" autocapitalize="off" autocomplete="off">
                  </div>
                </div>
                <div class="field">
                  <label for="base-url">Адрес API</label>
                  <div class="field-control">
                    <input class="input mono" id="base-url" type="url" placeholder="https://api.example.com/v1" value="{{.BaseURL}}" autocapitalize="off" autocorrect="off" spellcheck="false">
                    <p class="field-hint">Корень OpenAI-совместимого API без завершающего слэша. Для локального сервера разрешён http на 127.0.0.1.</p>
                  </div>
                </div>
                <div class="field">
                  <span class="field-label">Модель</span>
                  <div class="field-control">
                    <input id="model-selected" type="hidden" value="{{.Model}}">
                    <button class="model-trigger" id="model-trigger" type="button" aria-haspopup="dialog" aria-expanded="false" aria-controls="model-sheet" aria-describedby="model-hint">
                      <span class="model-value" id="model-current">{{.Model}}</span>
                      <span class="model-chev" aria-hidden="true">{{icon "chevron-down"}}</span>
                    </button>
                    <p class="field-hint" id="model-hint">Модель передаётся в каждом запросе к API. Список можно обновить в окне выбора.</p>
                  </div>
                </div>
                <div class="field">
                  <span class="field-label">Ключ API</span>
                  <div class="field-control">
                    <input class="input mono" id="api-key" type="password" autocomplete="new-password" placeholder="оставьте пустым, чтобы не менять">
                    <p class="field-hint">Статус: <span id="api-key-state">{{if .Keyless}}не требуется{{else if .KeySet}}задан{{else}}не задан{{end}}</span>.<span id="api-key-current"{{if not .KeyMasked}} hidden{{end}}> Текущий ключ: <code class="masked-key" id="api-key-masked">{{.KeyMasked}}</code>.</span> Пустое поле сохраняет текущий ключ. Ключ лежит в secrets.db и шифруется ключом платформы. <a href="https://github.com/Fridmak/maillens#поставщики-модели" target="_blank" rel="noopener">Как подключить своего поставщика?</a></p>
                  </div>
                </div>
                <div class="field">
                  <span class="field-label">Запрос и пауза</span>
                  <div class="field-control">
                    <div class="grid-2">
                      <div class="field loose">
                        <label for="batch-size">Писем за запрос</label>
                        <div class="field-control">
                          <div class="input-affix">
                            <input class="input mono" id="batch-size" type="number" min="1" max="20" step="1" value="{{.BatchSize}}">
                            <span class="unit">шт.</span>
                          </div>
                        </div>
                      </div>
                      <div class="field loose">
                        <label for="provider-interval">Пауза между запросами</label>
                        <div class="field-control">
                          <div class="input-affix">
                            <input class="input mono" id="provider-interval" type="number" min="0" max="3600" step="1" value="{{.MinIntervalSeconds}}">
                            <span class="unit">сек.</span>
                          </div>
                        </div>
                      </div>
                    </div>
                    <p class="field-hint">0 — без паузы. Для бесплатного провайдера минимум 45 секунд задаёт сервис.</p>
                  </div>
                </div>
                <div class="field">
                  <span class="field-label">Токенов на ответ</span>
                  <div class="field-control">
                    <div class="input-affix">
                      <input class="input mono" id="max-tokens" type="number" min="64" max="32000" step="1" value="{{.MaxTokens}}">
                      <span class="unit">токенов</span>
                    </div>
                    <p class="field-hint">Потолок одного ответа. Повтор при обрезке не поднимает его выше этого значения.</p>
                  </div>
                </div>
                <div class="field">
                  <span class="field-label">Расход сегодня</span>
                  <div class="field-control">
                    <div class="spend">
                      <p class="spend-head" data-usage="provider-spend">—</p>
                      <div class="spend-meter">
                        <div class="bar" aria-hidden="true"><span data-usage="token-bar"></span></div>
                        <span class="spend-pct" data-usage="token-percent">—</span>
                      </div>
                    </div>
                    <p class="field-hint" data-usage="limit-hint">Считаются токены ответов, входные не учитываются.</p>
                  </div>
                </div>
                <div class="field">
                  <span class="field-label">Дневная квота</span>
                  <div class="field-control">
                    <div class="quota">
                      <div class="bar" aria-hidden="true"><span data-quota-bar></span></div>
                      <b><span data-quota-requests>—</span> / <span data-quota-limit>—</span> запросов</b>
                    </div>
                    <p class="quota-line" id="quota-status" role="status" hidden></p>
                    <p class="field-hint">Считается по запросам, не по письмам. Один запрос — до {{.BatchSize}} писем. Сброс в 00:00 по местному времени.</p>
                  </div>
                </div>
                <label class="switch">
                  <input id="provider-keyless" type="checkbox" role="switch"{{if .Keyless}} checked{{end}}>
                  <span class="switch-track" aria-hidden="true"></span>
                  <span class="switch-text">без ключа — локальный или анонимный API</span>
                </label>
                <div class="notice" id="provider-warning"{{if not .Public}} hidden{{end}}>
                  {{icon "alert"}}
                  <span><b>Публичный сервис.</b> <span id="provider-warning-text">{{.Note}}</span> Приватный режим скрывает тело письма; тема, отправитель и дата уходят всегда.</span>
                </div>
                <div class="section-save">
                  <button class="btn btn-primary" id="save-model" type="submit">Сохранить модель</button>
                  <span class="saved" id="model-status" role="status"></span>
                </div>
              </form>
            </div>
            {{end}}{{end}}

            {{range .Providers}}{{if not .Active}}
            <div class="panel">
              <div class="panel-head">
                <span class="panel-title">{{.Name}}</span>
                <span class="chip is-muted"><i class="chip-dot" aria-hidden="true"></i>{{if .Keyless}}без ключа{{else if .KeySet}}ключ задан{{else}}ключ не задан{{end}}</span>
              </div>
              <p class="panel-collapsed"><span class="mono-inline">{{.Model}}</span>, {{.BatchSize}} писем за запрос, пауза {{.MinIntervalSeconds}} с. Выберите профиль в списке выше, чтобы сделать его активным.</p>
            </div>
            {{end}}{{end}}

            <div class="section-save">
              <button class="btn" id="provider-add-open" type="button">{{icon "plus"}}Добавить провайдера</button>
            </div>

            <div class="panel" id="provider-add-form" hidden>
              <div class="panel-head">
                <span class="panel-title">Новый провайдер</span>
                <span class="panel-sub">до 5 профилей</span>
              </div>
              <div class="panel-body">
                <div class="grid-2">
                  <div class="field loose">
                    <label for="provider-preset">Шаблон</label>
                    <div class="field-control">
                      <select class="select" id="provider-preset">
                        {{range .Presets}}<option value="{{.ID}}" data-name="{{.Name}}" data-base-url="{{.BaseURL}}" data-model="{{.Model}}" data-models="{{.Models}}" data-max-tokens="{{.MaxTokens}}" data-keyless="{{.Keyless}}" data-batch-size="{{.BatchSize}}" data-min-interval="{{.MinIntervalSeconds}}" data-public="{{.Public}}" data-note="{{.Note}}">{{.Name}}</option>
                        {{end}}
                      </select>
                      <p class="field-hint" id="preset-hint"></p>
                    </div>
                  </div>
                  <div class="field loose">
                    <label for="new-provider-name">Название</label>
                    <div class="field-control">
                      <input class="input" id="new-provider-name" maxlength="60" autocapitalize="off" autocomplete="off">
                    </div>
                  </div>
                </div>
                <div class="grid-2">
                  <div class="field loose">
                    <label for="new-base-url">Адрес API</label>
                    <div class="field-control">
                      <input class="input mono" id="new-base-url" type="url" placeholder="https://api.example.com/v1" autocapitalize="off" autocorrect="off" spellcheck="false">
                    </div>
                  </div>
                  <div class="field loose">
                    <label for="new-model">Модель</label>
                    <div class="field-control">
                      <input class="input mono" id="new-model" list="new-model-list" autocapitalize="off" autocorrect="off" spellcheck="false">
                      <div style="margin-top:8px">
                        <button class="btn" id="new-model-refresh" type="button">Загрузить модели</button>
                      </div>
                      <datalist id="new-model-list"></datalist>
                      <p class="field-hint" id="new-model-status"></p>
                    </div>
                  </div>
                </div>
                <div class="grid-2">
                  <div class="field loose">
                    <label for="new-max-tokens">Токенов на ответ</label>
                    <div class="field-control">
                      <input class="input mono" id="new-max-tokens" type="number" min="64" max="32000" step="1">
                    </div>
                  </div>
                  <div class="field loose">
                    <label for="new-api-key">Ключ API</label>
                    <div class="field-control">
                      <input class="input mono" id="new-api-key" type="password" autocomplete="new-password" placeholder="для бесплатного не нужен">
                    </div>
                  </div>
                </div>
                <label class="switch">
                  <input id="new-keyless" type="checkbox" role="switch">
                  <span class="switch-track" aria-hidden="true"></span>
                  <span class="switch-text">без ключа — локальный или анонимный API</span>
                </label>
                <div class="section-save">
                  <button class="btn btn-primary" id="provider-add" type="button">Добавить</button>
                  <button class="btn btn-quiet" id="provider-add-cancel" type="button">Отмена</button>
                </div>
              </div>
            </div>
          </div>
        </section>

        <section class="section" id="schedule" aria-labelledby="schedule-title">
          <div class="section-head">
            <h2 id="schedule-title">Расписание</h2>
            <p>Границы одного прогона и суток. Если лимит исчерпан, дайджест ждёт следующего дня и пишет об этом в журнал.</p>
          </div>
          <div class="section-body">
            <form id="limits-form" autocomplete="off">
              <div class="grid-2">
                <div class="field loose">
                  <label for="days-back">Дней назад</label>
                  <div class="field-control">
                    <div class="input-affix">
                      <input class="input mono" id="days-back" type="number" min="1" step="1" value="{{.DaysBack}}">
                      <span class="unit">дня</span>
                    </div>
                    <p class="field-hint">Сколько дней назад смотреть, если точка отсчёта пуста.</p>
                  </div>
                </div>
                <div class="field loose">
                  <label for="cutoff">Точка отсчёта</label>
                  <div class="field-control">
                    <input class="input mono" id="cutoff" type="date" value="{{.Cutoff}}">
                    <p class="field-hint">Письма раньше этой даты не попадают в дайджест. Пусто — без ограничения.</p>
                  </div>
                </div>
                <div class="field loose">
                  <label for="count">Писем за прогон</label>
                  <div class="field-control">
                    <div class="input-affix">
                      <input class="input mono" id="count" type="number" min="1" max="100" step="1" value="{{.MaxEmails}}">
                      <span class="unit">писем</span>
                    </div>
                    <p class="field-hint">Верхняя граница одного прогона. Остальные попадут в следующий.</p>
                  </div>
                </div>
                <div class="field loose">
                  <label for="body-chars">Символов тела</label>
                  <div class="field-control">
                    <div class="input-affix">
                      <input class="input mono" id="body-chars" type="number" min="200" step="1" value="{{.BodyChars}}">
                      <span class="unit">на письмо</span>
                    </div>
                    <p class="field-hint">Минимум 200 символов. Длинные письма обрезаются.</p>
                  </div>
                </div>
                <div class="field loose">
                  <label for="min-interval">Фоновая проверка</label>
                  <div class="field-control">
                    <div class="input-affix">
                      <input class="input mono" id="min-interval" type="number" min="0" max="10080" step="1" value="{{.MinIntervalMinutes}}">
                      <span class="unit">минут</span>
                    </div>
                    <p class="field-hint">0 — не проверять автоматически. Иначе сбор идёт не чаще указанного интервала.</p>
                  </div>
                </div>
                <div class="field loose">
                  <label for="daily-limit">Дневной лимит писем</label>
                  <div class="field-control">
                    <div class="input-affix">
                      <input class="input mono" id="daily-limit" type="number" min="1" step="1" value="{{.DailyEmailLimit}}">
                      <span class="unit">писем</span>
                    </div>
                    <p class="field-hint">После этого числа новые письма разбираются локальными правилами.</p>
                  </div>
                </div>
              </div>
              <div class="field loose" style="margin-top:16px">
                <label for="daily-token-limit">Дневной лимит токенов</label>
                <div class="field-control">
                  <div class="input-affix">
                    <input class="input mono" id="daily-token-limit" type="number" min="1" max="10000000" step="1" value="{{.DailyTokenLimit}}">
                    <span class="unit">токенов</span>
                  </div>
                  <p class="field-hint" data-usage="limit-hint">Общий потолок для всех ящиков. Считаются токены ответов, входные не учитываются.</p>
                </div>
              </div>
              <div class="section-save">
                <button class="btn btn-primary" id="save-limits" type="submit">Сохранить лимиты</button>
                <button class="btn btn-quiet" id="today" type="button">Неактуально всё до сегодня</button>
                <button class="btn btn-quiet" id="clear" type="button">Убрать ограничение</button>
                <span class="saved" id="limits-status" role="status">{{.LimitsStatus}}</span>
              </div>
            </form>
          </div>
        </section>

        <section class="section" id="notify" aria-labelledby="notify-title">
          <div class="section-head">
            <h2 id="notify-title">Уведомления</h2>
            <p>Системное уведомление приходит один раз за прогон и заменяет предыдущее. Здесь выбирается, какие письма его заслуживают.</p>
          </div>
          <div class="section-body">
            <form id="notify-form" autocomplete="off">
              <div class="field loose">
                <label for="notify-importance">Когда уведомлять</label>
                <div class="field-control">
                  <select class="select" id="notify-importance">
                    <option value="off"{{if eq .NotifyImportance "off"}} selected{{end}}>Не уведомлять</option>
                    <option value="high"{{if eq .NotifyImportance "high"}} selected{{end}}>Только важные письма</option>
                    <option value="medium"{{if eq .NotifyImportance "medium"}} selected{{end}}>Важные и средние</option>
                    <option value="low"{{if eq .NotifyImportance "low"}} selected{{end}}>Любые новые письма</option>
                  </select>
                  <p class="field-hint">Если за прогон нашлись только письма ниже порога, уведомления не будет. Дайджест при этом обновится. Выбор сохраняется сразу после изменения.</p>
                </div>
              </div>
              <div class="section-save">
                <button class="btn btn-primary" id="save-notify" type="submit">Сохранить уведомления</button>
                <span class="saved" id="notify-status" role="status"></span>
              </div>
            </form>
          </div>
        </section>

        <section class="section" id="prompt" aria-labelledby="prompt-title">
          <div class="section-head">
            <h2 id="prompt-title">Промпт</h2>
            <p>Инструкции для модели. Контракт ответа фиксирован: если модель вернёт другую схему, письмо попадёт в журнал как ошибка разбора.</p>
          </div>
          <div class="section-body">
            <div class="field loose">
              <label for="prompt">Инструкции</label>
              <div class="field-control">
                <textarea class="textarea mono" id="prompt-text" spellcheck="false">{{.Instructions}}</textarea>
                <p class="field-hint prompt-note"><span><span id="prompt-count">0</span> символов. Плейсхолдер {messages} подставляется автоматически. Изменения вступают в силу со следующего прогона.</span></p>
              </div>
            </div>
            <div class="field loose">
              <span class="field-label">Контракт ответа — только чтение</span>
              <div class="field-control">
                <pre class="code-block" id="contract">{{.Contract}}</pre>
                <p class="field-hint">Схема JSON и список категорий закреплены в коде: правка инструкции не может их сломать.</p>
              </div>
            </div>
            <div class="section-save">
              <button class="btn btn-primary" id="save" type="button">Сохранить промпт</button>
              <span class="saved" id="status" role="status">{{.Status}}</span>
            </div>
          </div>
        </section>

        <section class="section" id="system" aria-labelledby="system-title">
          <div class="section-head">
            <h2 id="system-title">Система</h2>
            <p>Версия, обновления и запуск. Приложение работает без интернета, кроме IMAP и запросов к модели.</p>
          </div>
          <div class="section-body">
            <div class="field">
              <span class="field-label">Версия</span>
              <div class="field-control">
                <div class="input-group">
                  <input class="input mono" id="app-version" type="text" value="{{.Version}}" readonly aria-label="Текущая версия">
                  <button class="btn" id="check-update" type="button">Проверить обновления</button>
                  <a class="btn btn-quiet" id="release-link" href="https://github.com/Fridmak/maillens/releases/latest" target="_blank" rel="noopener">Последний релиз</a>
                </div>
                <p class="field-hint" id="update-status" role="status"></p>
              </div>
            </div>
            <div class="field">
              <span class="field-label">Фоновая работа</span>
              <div class="field-control">
                <p class="field-hint">На Windows сбор идёт, пока запущен сервер. На Android — служба с постоянным уведомлением, поэтому сбор не прерывается при свёрнутом приложении. Автозапуск — только на Windows.</p>
              </div>
            </div>
            <div class="field">
              <span class="field-label">Данные</span>
              <div class="field-control">
                <p class="field-hint">config.json, secrets.db, журнал SQLite и output/ лежат в папке данных приложения. Секреты в config.json не попадают.</p>
              </div>
            </div>
            <div class="panel">
              <div class="panel-body">
                {{template "run" .}}
              </div>
            </div>
          </div>
        </section>
      </div>
    </main>
  </div>
</div>

<div class="model-sheet" id="model-sheet" hidden>
  <div class="model-backdrop" data-model-close aria-hidden="true"></div>
  <div class="model-panel" id="model-panel" role="dialog" aria-modal="true" aria-labelledby="model-sheet-title" aria-describedby="model-sheet-hint" tabindex="-1">
    <span class="model-handle" aria-hidden="true"></span>
    <div class="model-head">
      <h2 id="model-sheet-title">Выбор модели</h2>
      <button class="model-x" type="button" data-model-close aria-label="Закрыть выбор модели">&times;</button>
    </div>
    <p class="field-hint" id="model-sheet-hint">Найдите модель в списке провайдера или впишите идентификатор вручную.</p>
    <div class="model-message" id="model-message" hidden>
      <p id="model-message-text"></p>
      <button class="btn btn-primary" id="model-key" type="button" hidden>Перейти к ключу API</button>
    </div>
    <input class="input mono" id="model-search" type="search" placeholder="Найти или вписать модель" autocomplete="off" autocapitalize="off" autocorrect="off" spellcheck="false" role="combobox" aria-autocomplete="list" aria-expanded="true" aria-label="Поиск модели" aria-controls="model-list">
    <div class="model-meta">
      <span id="model-count">Моделей: 0</span>
      <span id="model-note" role="status"></span>
    </div>
    <div class="model-list" id="model-list" role="listbox" aria-label="Модели"></div>
    <div class="model-foot">
      <button class="btn btn-quiet" id="model-refresh" type="button">Обновить список</button>
      <button class="btn btn-primary" id="model-close" type="button" data-model-close>Закрыть</button>
    </div>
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
