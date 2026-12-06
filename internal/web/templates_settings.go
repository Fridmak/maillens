package web

// settingsTemplate is the settings page: connection and account fields,
// prompt, read-only contract, statuses and action buttons.
const settingsTemplate = `{{define "settings"}}<!doctype html>
<html lang="ru">
<head>
{{template "head" .}}
</head>
<body data-account="{{.AccountID}}">
{{template "topbar" .}}
<main class="page">
  <section class="hero">
    <h1>Настройки</h1>
    <p class="hero-sub">Подключение к почте, модель, лимиты и промпт.</p>
  </section>

  <p class="status" id="secret-problem" role="alert"{{if not .SecretProblem}} hidden{{end}}>{{.SecretProblem}}</p>

  <section class="panel">
    <h2>Почта</h2>
    <p class="hint">Выберите ящик или добавьте новый. Поля ниже сохраняются отдельно от модели и лимитов.</p>
    <div class="account-bar">
      <form class="account-pick" id="account-form" method="post" action="/settings">
        <label class="field" for="account-select">Аккаунт</label>
        <select class="input" id="account-select" name="account">
          {{range .Accounts}}<option value="{{.ID}}"{{if .Active}} selected{{end}}>{{.Email}}</option>
          {{end}}
        </select>
        <noscript><button class="btn btn-ghost" type="submit">Переключить</button></noscript>
      </form>
      <div class="account-actions">
        <button class="btn btn-ghost" id="account-add-open" type="button">Добавить почту</button>
        <button class="btn btn-ghost" id="account-remove" type="button"{{if le (len .Accounts) 1}} disabled{{end}}>Удалить</button>
      </div>
    </div>
    <p class="hint">Эти поля относятся к выбранной почте. «Добавить почту» создаёт ещё один ящик, «Удалить» убирает выбранный.</p>
    <div id="account-add-form" hidden>
      <div class="two">
        <div>
          <label class="field" for="new-email">Новая почта</label>
          <input class="input" id="new-email" type="email" placeholder="you@gmail.com" autocapitalize="off" autocorrect="off">
        </div>
        <div>
          <label class="field" for="new-imap">Сервер IMAP</label>
          <input class="input" id="new-imap" type="text" value="imap.gmail.com" autocapitalize="off" autocorrect="off" spellcheck="false">
        </div>
      </div>
      <label class="field" for="new-password">Пароль приложения</label>
      <input class="input" id="new-password" type="password" autocomplete="new-password" placeholder="пароль приложения Gmail">
      <label class="toggle-row" for="new-private">
        <input id="new-private" type="checkbox"{{if .PrivateDefault}} checked{{end}}>
        <span><b>Приватный режим</b> для этой почты. <span id="new-private-note"{{if not .PrivateDefault}} hidden{{end}}>Бесплатный провайдер: отправляются только тема и отправитель.</span></span>
      </label>
      <div class="row">
        <button class="btn btn-primary" id="account-add" type="button">Добавить</button>
        <button class="btn btn-ghost" id="account-add-cancel" type="button">Отмена</button>
      </div>
      <p class="hint">До 5 почт. У каждой свой журнал, дайджест и история.</p>
    </div>
    <form id="mail-form" autocomplete="off">
      <div class="two">
        <div>
          <label class="field" for="email">Адрес почты</label>
          <input class="input" id="email" type="email" required placeholder="you@gmail.com" value="{{.Email}}">
          <p class="hint">Адрес, с которого MailLens читает письма.</p>
        </div>
        <div>
          <label class="field" for="imap-host">Сервер IMAP</label>
          <input class="input" id="imap-host" type="text" placeholder="imap.gmail.com" value="{{.IMAPHost}}" autocapitalize="off" autocorrect="off" spellcheck="false">
          <p class="hint">Имя хоста без схемы и порта. Для Gmail: imap.gmail.com.</p>
        </div>
      </div>

      <label class="field" for="password">Пароль приложения</label>
      <input class="input" id="password" type="password" autocomplete="new-password" placeholder="оставьте пустым, чтобы не менять">
      <p class="hint">Статус: <span id="password-state">{{if .PasswordSet}}задан{{else}}не задан{{end}}</span>. <a href="/help/mail-password">Где взять пароль приложения?</a> Для Gmail нужен пароль приложения, а не пароль аккаунта.</p>

      <label class="toggle-row" for="private-mode">
        <input id="private-mode" type="checkbox"{{if .PrivateMode}} checked{{end}}>
        <span><b>Приватный режим</b> — модель видит только тему, отправителя и дату, без тела письма.</span>
      </label>
      <p class="hint">Включается отдельно для каждой почты. Локальный классификатор по-прежнему работает без сети.</p>
      <div class="row">
        <button class="btn btn-primary" id="save-mail" type="submit">Сохранить почту</button>
      </div>
      <p class="status" id="mail-status" role="status"></p>
    </form>
  </section>

  <section class="panel">
    <h2>Модель</h2>
    <p class="hint">Поставщик модели и его ключ. У каждого профиля свой адрес, модель и ключ; ключ хранится отдельно и показывается только маской. Профилей до 5.</p>
    <div class="account-bar">
      <form class="account-pick" id="provider-form">
        <label class="field" for="provider-select">Поставщик</label>
        <select class="input" id="provider-select">
          {{range .Providers}}<option value="{{.ID}}" data-name="{{.Name}}" data-base-url="{{.BaseURL}}" data-model="{{.Model}}" data-max-tokens="{{.MaxTokens}}" data-keyless="{{.Keyless}}" data-batch-size="{{.BatchSize}}" data-min-interval="{{.MinIntervalSeconds}}" data-public="{{.Public}}" data-note="{{.Note}}" data-models="{{.Models}}" data-key-set="{{.KeySet}}" data-key-masked="{{.KeyMasked}}"{{if .Active}} selected{{end}}>{{.Name}}</option>
          {{end}}
        </select>
      </form>
      <div class="account-actions">
        <button class="btn btn-ghost" id="provider-add-open" type="button">Добавить поставщика</button>
        <button class="btn btn-ghost" id="provider-remove" type="button"{{if le (len .Providers) 1}} disabled{{end}}>Удалить</button>
        <button class="btn btn-ghost" id="provider-test" type="button">Проверить подключение</button>
      </div>
    </div>
    <p class="hint">«Добавить поставщика» предлагает бесплатный Pollinations или свой OpenAI-совместимый API. Список показывает все профили, активный выбирается здесь.</p>

    <div class="banner banner-note provider-warning" id="provider-warning"{{if not .ProviderPublic}} hidden{{end}}>
      <div><strong>Публичный сервис.</strong> <span id="provider-warning-text">{{.ProviderNote}}</span></div>
    </div>
    <div class="banner banner-note provider-warning" id="privacy-warning"{{if not .PrivacyWarning}} hidden{{end}}>
      <div><strong>Приватность.</strong> У одной из почт приватный режим выключен, поэтому бесплатный поставщик увидит и текст письма. Включите приватный режим в блоке «Почта».</div>
    </div>

    <div id="provider-add-form" hidden>
      <div class="two">
        <div>
          <label class="field" for="provider-preset">Шаблон</label>
          <select class="input" id="provider-preset">
            {{range .Presets}}<option value="{{.ID}}" data-name="{{.Name}}" data-base-url="{{.BaseURL}}" data-model="{{.Model}}" data-models="{{.Models}}" data-max-tokens="{{.MaxTokens}}" data-keyless="{{.Keyless}}" data-batch-size="{{.BatchSize}}" data-min-interval="{{.MinIntervalSeconds}}" data-public="{{.Public}}" data-note="{{.Note}}">{{.Name}}</option>
            {{end}}
          </select>
          <p class="hint" id="preset-hint"></p>
        </div>
        <div>
          <label class="field" for="new-provider-name">Название</label>
          <input class="input" id="new-provider-name" maxlength="60" autocapitalize="off" autocomplete="off">
        </div>
      </div>
      <div class="two">
        <div>
          <label class="field" for="new-base-url">Адрес API</label>
          <input class="input" id="new-base-url" type="url" placeholder="https://api.example.com/v1" autocapitalize="off" autocorrect="off" spellcheck="false">
        </div>
        <div>
          <label class="field" for="new-model">Модель</label>
          <input class="input" id="new-model" autocapitalize="off" autocorrect="off" spellcheck="false">
        </div>
      </div>
      <div class="two">
        <div>
          <label class="field" for="new-max-tokens">Токенов на ответ</label>
          <input class="input" id="new-max-tokens" type="number" min="64" max="32000" step="1">
        </div>
        <div>
          <label class="field" for="new-api-key">Ключ API</label>
          <input class="input" id="new-api-key" type="password" autocomplete="new-password" placeholder="для бесплатного не нужен">
        </div>
      </div>
      <label class="toggle-row" for="new-keyless">
        <input id="new-keyless" type="checkbox">
        <span><b>Без ключа</b> — локальный или анонимный API.</span>
      </label>
      <div class="row">
        <button class="btn btn-primary" id="provider-add" type="button">Добавить</button>
        <button class="btn btn-ghost" id="provider-add-cancel" type="button">Отмена</button>
      </div>
    </div>

    <form id="model-form" autocomplete="off">
      <div class="two">
        <div>
          <label class="field" for="provider-name">Название</label>
          <input class="input" id="provider-name" value="{{.ProviderName}}" maxlength="60" autocapitalize="off" autocomplete="off">
        </div>
        <div>
          <label class="field" for="base-url">Адрес API</label>
          <input class="input" id="base-url" type="url" placeholder="https://api.example.com/v1" value="{{.BaseURL}}" autocapitalize="off" autocorrect="off" spellcheck="false">
          <p class="hint">Корень OpenAI-совместимого API без завершающего слэша. Для локального сервера разрешён http на 127.0.0.1.</p>
        </div>
      </div>
      <div class="two">
        <div>
          <label class="field" for="model-trigger">Модель</label>
          <input id="model" type="hidden" value="{{.Model}}">
          <button class="model-trigger" id="model-trigger" type="button" aria-haspopup="dialog" aria-expanded="false" aria-controls="model-sheet" aria-describedby="model-hint">
            <span class="model-value" id="model-current">{{.Model}}</span>
            <span class="model-chev" aria-hidden="true">{{icon "chevron"}}</span>
          </button>
          <p class="hint" id="model-hint">Модель передаётся в каждом запросе к API. Список можно обновить в окне выбора.</p>
        </div>
        <div>
          <label class="field" for="max-tokens">Токенов на ответ</label>
          <input class="input" id="max-tokens" type="number" min="64" max="32000" step="1" value="{{.MaxTokens}}">
          <p class="hint">Потолок одного ответа. Повтор при обрезке не поднимает его выше этого значения.</p>
        </div>
      </div>

      <label class="field" for="api-key">Ключ API</label>
      <input class="input" id="api-key" type="password" autocomplete="new-password" placeholder="оставьте пустым, чтобы не менять">
      <p class="hint">Статус: <span id="api-key-state">{{if .Keyless}}не требуется{{else if .APIKeySet}}задан{{else}}не задан{{end}}</span>.<span id="api-key-current"{{if not .APIKeyMasked}} hidden{{end}}> Текущий ключ: <code class="masked-key" id="api-key-masked">{{.APIKeyMasked}}</code>.</span> Пустое поле сохраняет текущий ключ. Ключ хранится в локальной базе <code>secrets.db</code> с правами 0600 и шифруется ключом платформы (DPAPI, Android Keystore или <code>secrets.key</code> на Linux). <a href="https://github.com/Fridmak/maillens#поставщики-модели" target="_blank" rel="noopener">Как подключить своего поставщика?</a></p>

      <div class="two">
        <div>
          <label class="field" for="batch-size">Писем в одном запросе</label>
          <input class="input" id="batch-size" type="number" min="1" max="20" step="1" value="{{.BatchSize}}">
          <p class="hint">Меньше писем — короче ответ и меньше риск обрезки JSON.</p>
        </div>
        <div>
          <label class="field" for="provider-interval">Пауза между запросами, секунд</label>
          <input class="input" id="provider-interval" type="number" min="0" max="3600" step="1" value="{{.MinIntervalSeconds}}">
          <p class="hint">0 — без паузы. Для бесплатного провайдера минимум 45 секунд задаёт сервис.</p>
        </div>
      </div>

      <label class="toggle-row" for="provider-keyless">
        <input id="provider-keyless" type="checkbox"{{if .Keyless}} checked{{end}}>
        <span><b>Без ключа</b> — поставщик работает без токена: локальный сервер или анонимный API.</span>
      </label>
      <p class="quota-line" id="quota-status" role="status" hidden></p>
      <div class="row">
        <button class="btn btn-primary" id="save-model" type="submit">Сохранить поставщика</button>
      </div>
      <p class="status" id="model-status" role="status"></p>
    </form>
  </section>

  <section class="panel">
    <h2>Расписание и лимиты</h2>
    <p class="hint">Окно поиска, частота фоновой проверки и расход модели.</p>
    <form id="limits-form" autocomplete="off">
      <div class="two">
        <div>
          <label class="field" for="days-back">Дней назад</label>
          <input class="input" id="days-back" type="number" min="1" step="1" value="{{.DaysBack}}">
          <p class="hint">Сколько дней назад смотреть, если точка отсчёта пуста. Учитываются только непрочитанные письма.</p>
        </div>
        <div>
          <label class="field" for="count">Максимум писем за запуск</label>
          <input class="input" id="count" type="number" min="1" max="100" step="1" value="{{.MaxEmails}}">
          <p class="hint">От 1 до 100. MailLens разбирает только непрочитанные письма в выбранном окне; это верхняя граница, остальные попадут в следующий запуск.</p>
        </div>
      </div>

      <div class="two">
        <div>
          <label class="field" for="body-chars">Символов письма для модели</label>
          <input class="input" id="body-chars" type="number" min="200" step="1" value="{{.BodyChars}}">
          <p class="hint">Минимум 200 символов. Длинные письма обрезаются.</p>
        </div>
        <div>
          <label class="field" for="cutoff">Неактуально всё, что раньше</label>
          <input class="input" id="cutoff" type="date" value="{{.Cutoff}}">
          <p class="hint">Письма раньше этой даты не попадают в дайджест. Пусто - без ограничения.</p>
        </div>
      </div>

      <div class="two">
        <div>
          <label class="field" for="min-interval">Фоновая проверка, минут</label>
          <input class="input" id="min-interval" type="number" min="0" max="10080" step="1" value="{{.MinIntervalMinutes}}">
          <p class="hint">0 - не проверять автоматически. Иначе сбор запускается не чаще указанного интервала, пока сервер или приложение работает.</p>
        </div>
        <div>
          <label class="field" for="daily-limit">Писем в день через модель</label>
          <input class="input" id="daily-limit" type="number" min="1" step="1" value="{{.DailyEmailLimit}}">
          <p class="hint">После этого числа новые письма разбираются локальными правилами, без обращения к модели.</p>
        </div>
      </div>

      <div>
        <label class="field" for="daily-token-limit">Токенов модели в день на все почты</label>
        <input class="input" id="daily-token-limit" type="number" min="1" max="10000000" step="1" value="{{.DailyTokenLimit}}">
        <p class="hint">Общий потолок для всех аккаунтов. После него сбор идёт без модели до следующего дня.</p>
      </div>

      <div class="row">
        <button class="btn btn-primary" id="save-limits" type="submit">Сохранить лимиты</button>
        <button class="btn btn-ghost" id="today" type="button">Считать прочитанное до сегодня неактуальным</button>
        <button class="btn btn-ghost" id="clear" type="button">Убрать ограничение</button>
      </div>
      <p class="status" id="limits-status" role="status">{{.LimitsStatus}}</p>
    </form>
  </section>

  <section class="panel">
    <h2>Промпт</h2>
    <label class="field" for="prompt">Инструкция для модели</label>
    <textarea class="input code" id="prompt" spellcheck="false">{{.Instructions}}</textarea>
    <p class="hint">Плейсхолдер {messages} подставляется автоматически, добавлять его не нужно.</p>
    <label class="field">Формат ответа - только чтение</label>
    <pre class="contract" id="contract">{{.Contract}}</pre>
    <p class="hint">Схема JSON и список категорий закреплены в коде. Правка инструкции не может их сломать.</p>
    <div class="row">
      <button class="btn btn-primary" id="save" type="button">Сохранить промпт</button>
    </div>
    <p class="status" id="status" role="status">{{.Status}}</p>
  </section>

  <section class="panel run-panel">
    {{template "run" .}}
  </section>

  <section class="panel">
    <h2>Система</h2>
    <dl class="facts">
      {{if .Version}}<dt>Версия</dt>
      <dd id="app-version">{{.Version}}</dd>{{end}}
      <dt>Обновление</dt>
      <dd class="update-row">
        <button class="btn btn-ghost" id="check-update" type="button">Проверить обновления</button>
        <a class="btn btn-quiet" id="release-link" href="https://github.com/Fridmak/maillens/releases/latest" target="_blank" rel="noopener">Последний релиз</a>
        <span class="update-status" id="update-status" role="status"></span>
      </dd>
      <dt>Автозапуск и уведомления</dt>
      <dd>Автозапуск - только на Windows. Уведомления - на обеих платформах.</dd>
      <dt>Фоновая работа</dt>
      <dd>На Windows - пока запущен сервер. На Android - служба с постоянным уведомлением, поэтому сбор не прерывается при свёрнутом приложении.</dd>
      <dt>Остальные возможности</dt>
      <dd>Работают одинаково на обеих платформах.</dd>
    </dl>
    <p class="hint">Кнопка проверяет последний релиз на GitHub. Установка вручную: скачайте файл для своей платформы и установите поверх.</p>
  </section>
</main>

<div class="model-sheet" id="model-sheet" hidden>
  <div class="model-backdrop" data-model-close aria-hidden="true"></div>
  <div class="model-panel" id="model-panel" role="dialog" aria-modal="true" aria-labelledby="model-sheet-title" aria-describedby="model-sheet-hint" tabindex="-1">
    <span class="model-handle" aria-hidden="true"></span>
    <div class="model-head">
      <h2 id="model-sheet-title">Выбор модели</h2>
      <button class="model-x" type="button" data-model-close aria-label="Закрыть выбор модели">&times;</button>
    </div>
    <p class="hint" id="model-sheet-hint">Найди модель в списке провайдера или впиши идентификатор вручную.</p>
    <div class="model-message" id="model-message" hidden>
      <p id="model-message-text"></p>
      <button class="btn btn-primary" id="model-key" type="button" hidden>Перейти к ключу API</button>
    </div>
    <input class="input" id="model-search" type="search" placeholder="Найти или вписать модель" autocomplete="off" autocapitalize="off" autocorrect="off" spellcheck="false" role="combobox" aria-autocomplete="list" aria-expanded="true" aria-label="Поиск модели" aria-controls="model-list">
    <div class="model-meta">
      <span id="model-count">Моделей: 0</span>
      <span id="model-note" role="status"></span>
    </div>
    <div class="model-list" id="model-list" role="listbox" aria-label="Модели"></div>
    <div class="model-foot">
      <button class="btn btn-ghost" id="model-refresh" type="button">Обновить список</button>
      <button class="btn btn-primary" id="model-close" type="button" data-model-close>Закрыть</button>
    </div>
  </div>
</div>
<script>
{{.JS}}
</script>
</body>
</html>{{end}}
`
