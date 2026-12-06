# MailLens Go — архитектура

Порт Python-версии MailLens на Go. Стандартная библиотека и `modernc.org/sqlite` (чистый Go, без cgo).
Модуль: `github.com/Fridmak/maillens`. Go 1.27.4.

## Правила

- Один пакет — одна ответственность. Зависимости идут только вниз: `cmd` → `app`/`httpapi` → сервисы → `domain`.
- Пакеты не знают о `main`, не читают глобальные переменные и не пишут в `stdout` без необходимости.
- Все внешние эффекты (IMAP, LLM, файлы, уведомления, часы) скрыты за интерфейсами и подменяются в тестах.
- Секретов в коде нет. Пароль Gmail и ключ API читаются из файлов или переменных окружения. `config.json`, `maillens.db`, `state.json`, `output/`, логи и `.exe` в `.gitignore`.
- Источник истины — SQLite (`maillens.db`): обработанные письма, UIDVALIDITY, история. `state.json` читается только при миграции, `digest.json`/`digest.html` — производные артефакты для страницы.
- Ошибки оборачиваются с контекстом: `fmt.Errorf("imap: select inbox: %w", err)`.
- Документация — по-английски, комментарии к экспортируемым сущностям обязательны.
- Тесты рядом с кодом: `X.go` → `X_test.go`. Цель — не ниже 75% покрытия по всему модулю.

## Пакеты

| Пакет | Ответственность |
|---|---|
| `internal/domain` | Общие типы: Message, Item, HistoryEntry, State, Digest, Importance, Category |
| `internal/config` | `config.json`: аккаунты, загрузка, сохранение, дефолты, валидация |
| `internal/timewindow` | Окно дат: `cutoff_date` в зоне пользователя, `days_back`, запас для IMAP |
| `internal/maildate` | Единый разбор дат писем, заголовков и старых файлов |
| `internal/runstate` | Durable-состояние проверок: попытка, успех, ошибка |
| `internal/itemcache` | Кэш разбора по Message-ID между аккаунтами |
| `internal/schedule` | Политика интервала, бэкофф и общий цикл планировщика |
| `internal/journal` | Интерфейс журнала: UIDVALIDITY, дедупликация, история |
| `internal/journal/sqlite` | SQLite-журнал: схема, транзакции, импорт `state.json` |
| `internal/state` | Чтение старого `state.json` для миграции |
| `internal/psrun` | Запуск PowerShell через UTF-16 `-EncodedCommand` |
| `internal/secrets` | Пароль Gmail и ключ API из env или файла |
| `internal/prompt` | Инструкция из `prompt.txt`, неизменяемый контракт формата, сборка промпта |
| `internal/imap` | Минимальный IMAP-клиент: login, select, search unseen, fetch |
| `internal/llm` | HTTP-клиент OpenAI-совместимого API, парсинг и валидация JSON |
| `internal/classify` | Локальный резервный классификатор по ключевым словам |
| `internal/digest` | Сценарий сборки: страницы, cutoff, дедуп, история, запись файлов, отметка «прочитано» |
| `internal/web` | Встроенные CSS/JS и HTML-страницы дайджеста, настроек, проверки |
| `internal/httpapi` | Локальный HTTP-сервер: маршруты, CSRF, самопроверка |
| `internal/notify` | Уведомление Windows за интерфейсом |
| `internal/platform` | Блокировка запуска, автозапуск |
| `internal/uimark` | Маркер заголовка окна приложения |
| `internal/winwindow` | Поиск, ранжирование и активация окна Windows |
| `internal/uistate` | `ui.json`: адрес и PID работающего сервера |
| `internal/instance` | Именованный мьютекс одного экземпляра |
| `internal/app` | Сборка зависимостей и сценарий одного запуска |
| `cmd/maillens` | Точка входа: флаги, конфиг, запуск сервера или одиночного прогона |

## Контракты верхнего уровня

```go
// imap
type Options struct { Host string; Port int; Email, Password string; Timeout time.Duration }
// imap: concrete *Client implements the digest.Mailbox interface, which is
// declared by the consumer.
func Dial(ctx context.Context, opts Options) (*imap.Client, error)
func (c *imap.Client) SelectINBOX(ctx context.Context) (uidValidity string, err error)
func (c *imap.Client) SearchUnseenSince(ctx context.Context, since time.Time) ([]string, error)
func (c *imap.Client) Fetch(ctx context.Context, uid string) (domain.Message, error)
func (c *imap.Client) Close() error

// llm
type Options struct { BaseURL, APIKey, Model string; MaxTokens int; Timeout time.Duration }
type Result struct { Content string; Usage Usage; Cost float64 }
func New(opts Options) *Client
func (c *Client) Complete(ctx context.Context, prompt string) (Result, error) // повтор с удвоенным MaxTokens
func (c *Client) Models(ctx context.Context) ([]string, error) // GET /models, 20 с, 1 MiB, сортировка и дедупликация
func ParseItems(content string, messages []domain.Message) ([]domain.Item, error) // строгая валидация

// prompt
func LoadInstructions(path string) (string, error)
func SaveInstructions(path, text string) error
func Build(instructions string, messages []domain.Message) string
const Contract = "..."   // неизменяемая часть

// state (legacy): only reading state.json for the one-time migration
type Store struct { Path string }
func (s *Store) Load() (domain.State, error)

// journal is the source of truth; see internal/journal and journal/sqlite.
type Journal interface {
    UIDValidity(ctx) (string, error)
    SetUIDValidity(ctx, string) error
    Reset(ctx) error
    SeenUIDs(ctx) (map[string]bool, error)
    SeenMessageIDs(ctx) (map[string]bool, error)
    Contains(ctx, uid string) (bool, error)
    MarkProcessed(ctx, domain.HistoryEntry) (bool, error)
    AddProcessed(ctx, []domain.HistoryEntry) (int, error)
    History(ctx, limit int) ([]domain.HistoryEntry, error)
    Count(ctx) (int, error)
}

// timewindow: one calendar date means the same thing everywhere.
type Window struct { From time.Time; Location *time.Location; Mode Mode; Cutoff string; DaysBack int }
func Resolve(now time.Time, loc *time.Location, cutoff string, daysBack int) (Window, error)
func (w Window) Contains(time.Time) bool      // zero dates are kept
func (w Window) SearchFrom() time.Time        // one local day earlier for IMAP
func (w Window) FiltersDisplay() bool         // true only for cutoff
func (w Window) DisplayCutoff() string
func (w Window) ZoneLabel() string

// runstate: durable scheduler state, survives a restart and an empty run.
type State struct { LastAttempt, LastSuccess time.Time; LastError string; LastErrorAt time.Time }
func Open(path string, now func() time.Time) (*Store, error)
func (s *Store) Attempt() error
func (s *Store) Success() error
func (s *Store) Failure(error) error
func (s *Store) LastAttempt() time.Time
func (s *Store) Snapshot() State

// schedule: the desktop and Android share one loop and one policy.
func Due(state runstate.State, interval time.Duration, now time.Time) bool
func Delay(state runstate.State, interval time.Duration, now time.Time) time.Duration
func Loop(ctx context.Context, controller Controller)   // Due, NextRunDelay, WakeCh, Run

// uimark / winwindow: the app window is identified by an exact title suffix,
// Chromium's window class and the browser process, then activated with a
// correct AttachThreadInput sequence.
const uimark.TitleSuffix = " — MailLens"
func winwindow.Enumerate() ([]Info, error)
func (Policy) Match(Info) bool
func Rank([]Info) (Info, bool)
func Activate(Info) Result   // Focused, Refused, Gone

// uistate / instance: one server per user and one focus request at a time.
type uistate.State struct { BaseURL string; PID int; Config, Exe, Version, Started string }
func instance.Acquire(name string) (*Lock, bool, error)

// config
type Config struct { Email, IMAPHost, PasswordFile string; DaysBack, MaxEmails, BodyChars, MinIntervalMinutes, DailyEmailLimit int; CutoffDate, TimeZone string; OpenBrowser, OpenOnNewMail bool; LLM LLMConfig; Telegram TelegramConfig }
func Load(path string) (Config, error)
func Save(path string, cfg Config) error
func Default() Config
func (c Config) Validate() error // требует https для llm.base_url, кроме loopback

// digest
type Service struct { ... } // зависимости через интерфейсы; Run и отметки сериализованы мьютексом
func (s *Service) Run(ctx context.Context, opts RunOptions) (Result, error)
func (s *Service) MarkRead(ctx context.Context, uid string, paths Paths, window timewindow.Window, historyLimit int) (MarkResult, error)
func (s *Service) MarkManyRead(ctx context.Context, paths Paths, req MarkRequest, historyLimit int) (MarkResult, error)
// MarkRequest{UIDs, Revision, Window}; ErrStaleRevision -> 409 stale

// httpapi
func New(deps Deps) *Server
func (s *Server) SetToken(token string) // мобильная сессия: header -> HttpOnly cookie
func (s *Server) Handler() http.Handler // все маршруты под Host/Origin guard, token и security headers
func (s *Server) Listen(port int) (net.Listener, error)
func (s *Server) Serve(listener net.Listener) error

// app
func Build(cfgPath string, opts ...Option) (*App, error)
func (a *App) SaveSetup(cfg config.Config, password, apiKey string) error // сначала валидация, потом секреты и config.json
func (a *App) SecretStatus() (passwordSet, apiKeySet bool) // только флаги, без значений
func (a *App) MaskedAPIKey() string // частично скрытый ключ для страницы настроек
func (a *App) Models(ctx context.Context) ([]string, error) // текущий снимок конфига и ключ из secrets.APIKey
```

## Аккаунты

`config.json` хранит до пяти профилей в `accounts` и выбранный `active_account`.
Старый конфиг с одним `email` превращается в первый профиль при загрузке и
переписывается в новом виде при старте.

Каждый профиль получает отдельный каталог `data/accounts/<id>/`:

```text
maillens.db      журнал UID и Message-ID
output/          digest.json, digest.html, digest.md
usage.json       дневная статистика
usage.log        строки по каждому прогону с токенами
run-state.json   последняя попытка, успех и ошибка
run.lock         блокировка одного прогона
```

`App` держит карту `accountRuntime`; активный профиль выбирают страница настроек и
переключатель в шапке. Ссылка уведомления `GET /open/<id>` переключает профиль и
редиректит на `/`; сервер принимает её только для навигационных запросов
(`Sec-Fetch-Mode: navigate`, сайт `none` или `same-origin`), чтобы сторонняя
картинка не меняла активный ящик. Клиенты без Fetch Metadata допускаются.
Планировщик обходит включённые профили последовательно,
поэтому модель никогда не получает несколько промптов одновременно. Общий
`daily_token_limit` считается по `usage.log` всех профилей, а `itemcache` хранит
разбор по Message-ID: одинаковое письмо в двух ящиках классифицируется один раз.
Флаг `private_mode` у профиля убирает тела писем из промпта: модель получает
только тему, отправителя и дату, локальный классификатор по-прежнему читает
письмо внутри процесса.

## Настройки

- `GET /api/settings` отдаёт `email`, `imap_host`, `days_back`, `cutoff_date`, `max_emails`, `body_chars`, `min_interval_minutes`, `daily_email_limit`, `llm`, флаги `password_set`, `api_key_set` и `api_key_masked`. Полных значений секретов и путей к их файлам в ответе нет.
- `POST /api/settings` принимает частичный набор: `nil` сохраняет текущее значение, пустые `password` и `api_key` оставляют прежние файлы. Обработчик валидирует конфиг до `SaveSetup`, поэтому отклонённая форма не трогает ни конфиг, ни секреты. Страница пользуется этим и сохраняет почту, модель и лимиты отдельными формами.
- `GET /api/update` спрашивает GitHub о последнем релизе через `Deps.UpdateCheck`: 200 отдаёт `current`, `latest`, `url` и `update`, 502 — ошибку сети или ответа. Ничего не скачивается и не устанавливается.
- `SaveSetup` пишет `credentials/gmail.password` и `credentials/api.key` с правами 0600 и кладёт в `config.json` только пути.
- `MaskedAPIKey` оставляет первые и последние символы, середину заменяет на `...`; короткие значения скрываются полностью. Страница и JSON получают только эту маску.
- `GET /api/models` идёт через `Deps.Models`: 200 с `{"models":[...]}`, 400 без ключа, 502 при ошибке провайдера с `{"detail":"..."}`. Ключ не попадает ни в ответ, ни в текст ошибки.
- `GET /api/digest` отдаёт `domain.Digest` и транспортное поле `running` из `Deps.RunActive`. Поле не пишется в `output/digest.json`: файл остаётся доменным.
- `POST /api/refresh` при повторе раньше минуты отвечает 429, `Retry-After` в секундах и `retry_after` в JSON. Остаток считается от `lastRefresh` и `Deps.Now`, минимум одна секунда.
- `POST /api/prompt` сначала сохраняет инструкцию и вызывает `SaveConfig` только для legacy-полей `model`, `cutoff`, `max_emails`: промпт можно сохранить до заполнения аккаунта.
- Модель выбирается в одном диалоге на обеих платформах: кнопка с текущим значением, поиск, список провайдера, ручной ввод и «Обновить список». На ширине до 640 px это нижняя панель, шире - центрированный диалог; DOM, скрипт и тексты общие. При ошибке провайдера список не очищается, без ключа окно предлагает перейти к полю ключа.
- `run.js` - общий контроллер сбора для страницы дайджеста и настроек: старт, ожидание блокировки, опрос `/api/digest`, пауза 429, успех, пустой результат и прерывание. Пустой `digest.json` не показывается как идущий сбор; на странице дайджеста блок сбора живёт в пустой карточке.

## Android

`mobile.StartVersioned(dataDir, zone, offset, notifier, version)` создаёт `config.json` при первом запуске, поднимает приложение с неполным конфигом (`app.WithLenientConfig`), слушает `127.0.0.1:0` и отдаёт Java-стороне URL, токен и часовой пояс.

- `gomobile bind` собирает `mobile/android/app/libs/maillens.aar` для `android/arm64`, Gradle кладёт его в WebView-приложение `com.fridmak.maillens`.
- Первый запрос WebView несёт `X-Maillens-Token`; сервер ставит HttpOnly-cookie `maillens_session` и проверяет её на каждом маршруте сравнением constant-time.
- `MainActivity` держит в WebView только origin приложения, остальные http(s)-ссылки открывает через системный обработчик (Gmail для `mail.google.com`), а `file:`, `intent:`, `javascript:` блокирует. `allowBackup=false`, cleartext разрешён только для `127.0.0.1`.
- `StartAt` получает IANA-зону и запасное смещение из Java: Go на Android считает `time.Local` равным UTC. Пакет `mobile` встраивает `time/tzdata`, а `app.WithLocation` передаёт зону во все расчёты дат и в отображение.
- `app.SaveSetup` пишет `credentials/gmail.password` и `credentials/api.key` с правами 0600 и обновляет `config.json`; `SecretStatus` отдаёт только булевы флаги.
- `MailLensService` — foreground-служба с постоянным уведомлением: владеет единственным Go-приложением, переживает закрытие Activity и запускает фоновый сбор. Activity только привязывается к службе. Действие «Остановить» останавливает сервер и службу.
- Планировщик общий с ПК (`internal/schedule`): интервал и durable-состояние одинаковы, различаются только источник пробуждения и питание. Wake lock берётся на время прогона, а не на всю жизнь службы.

## Фоновые проверки

| Платформа | Когда запускается |
|---|---|
| ПК | старт процесса, задача Планировщика Windows при входе и разблокировке, периодический цикл по `min_interval_minutes`, кнопка в интерфейсе |
| Android | старт foreground-службы, периодический цикл по `min_interval_minutes`, кнопка в интерфейсе |

Периодический цикл один и тот же: `schedule.Loop` спрашивает `App.Due` и `App.NextRunDelay`. Время попытки хранится в `run-state.json` (`internal/runstate`), поэтому пустой прогон и перезапуск процесса не сбивают расписание. После ошибки действует пауза `schedule.Backoff` (5 минут). На ПК цикл живёт только пока запущен процесс: во время сна или выключения проверок нет, и это явно описано в README.

За проход проверяются все включённые почты по очереди; выключенная почта пропускается, её файлы остаются на диске. Страница «Проверка» повторяет этот обход: отдельные строки пароля и IMAP для каждого включённого ящика, приватный режим в деталях и состояние активного аккаунта.

## Окно приложения

Страницы ставят заголовок `uimark.Title`, то есть текст с суффиксом ` — MailLens`. Launcher (`cmd/maillens`) перечисляет окна через `winwindow`, принимает только видимые окна Chromium (`Chrome_WidgetWin_1`, `msedge.exe`/`chrome.exe`) с этим суффиксом и активирует лучшее: `LockOSThread`, attach своего потока к foreground, `SetForegroundWindow`, опрос до 600 мс, при отказе — `FlashWindowEx`. Найденное окно никогда не дублируется: отказ фокуса не считается отсутствием окна. `ui.json` (`internal/uistate`) публикует адрес и PID сервера, а два именованных мьютекса (`internal/instance`) сериализуют запуск сервера и запросы фокуса.

## Секреты

- `config.json`, `state.json`, `usage.json`, `usage.log`, `dashboard.log`, `output/`, `run.lock`, `*.exe`, `.env` — только локально.
- Пароль и ключ хранятся в отдельных файлах вне репозитория (`%USERPROFILE%\.gmail_app_password`, `%USERPROFILE%\.opencode-go.key`) или в переменных `GMAIL_APP_PASSWORD`, `OPENCODE_API_KEY`.
- Настройки могут записать пароль и ключ в `credentials/` рядом с данными (0600); `config.json` хранит только пути.
- В тестах и примерах только `example.com` и фиктивные ключи.
