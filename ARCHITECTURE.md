# MailLens Go — архитектура

Порт Python-версии MailLens на Go. Стандартная библиотека и `modernc.org/sqlite` (чистый Go, без cgo).
Модуль: `github.com/Fridmak/maillens`. Go 1.27.4.

## Правила

- Один пакет — одна ответственность. Зависимости идут только вниз: `cmd` → `app` → `httpapi` → сервисы → `domain`; `app` и `httpapi` делят DTO и sentinel-ошибки из `domain`, транспорт не импортирует `app`.
- Пакеты не знают о `main`, не читают глобальные переменные и не пишут в `stdout` без необходимости.
- Все внешние эффекты (IMAP, LLM, файлы, уведомления, часы) скрыты за интерфейсами и подменяются в тестах.
- Секретов в коде нет. Пароли почт и ключи модели шифруются и лежат в локальной SQLite `secrets.db`; env и старые файлы остаются fallback-источниками и читаются при миграции. `config.json`, `maillens.db`, `secrets.db`, `secrets.key`, `llm-quota.json`, `state.json`, `output/`, логи и `.exe` в `.gitignore`.
- Источник истины — SQLite (`maillens.db`): обработанные письма, UIDVALIDITY, история и Message-ID писем, отмеченных пользователем. `state.json` читается только при миграции, `digest.json`/`digest.html` — производные артефакты для страницы.
- Ошибки оборачиваются с контекстом: `fmt.Errorf("imap: select inbox: %w", err)`.
- Документация — по-английски, комментарии к экспортируемым сущностям обязательны.
- Тесты рядом с кодом: `X.go` → `X_test.go`. Порог CI — 80% покрытия библиотечных пакетов; `cmd/maillens` в расчёт не входит.

## Пакеты

| Пакет | Ответственность |
|---|---|
| `internal/domain` | Общие типы: Message, Item, HistoryEntry, State, Digest, Importance, Category |
| `internal/config` | `config.json`: аккаунты, загрузка, сохранение, дефолты, валидация |
| `internal/timewindow` | Окно дат: `cutoff_date` в зоне пользователя, `days_back`, запас для IMAP |
| `internal/maildate` | Единый разбор дат писем, заголовков и старых файлов |
| `internal/runstate` | Durable-состояние проверок: попытка, успех, ошибка |
| `internal/itemcache` | Кэш разбора по Message-ID и scope между аккаунтами |
| `internal/schedule` | Политика интервала, бэкофф и общий цикл планировщика |
| `internal/journal` | Интерфейс журнала: UIDVALIDITY, дедупликация, история |
| `internal/journal/sqlite` | SQLite-журнал: схема, транзакции, `seen_message_ids`, импорт `state.json` |
| `internal/state` | Чтение старого `state.json` для миграции |
| `internal/psrun` | Запуск PowerShell через UTF-16 `-EncodedCommand` |
| `internal/secrets` | Пароль Gmail; ключ модели: SQLite → env → legacy-файл |
| `internal/keystore` | Зашифрованные секреты в локальной SQLite `secrets.db` |
| `internal/secretbox` | Платформенный ключ и шифрование одного значения (DPAPI, AES-GCM) |
| `internal/llmprovider` | Профили поставщиков, пресеты, резолвер и валидация |
| `internal/llmquota` | Локальный дневной счётчик запросов к бесплатному провайдеру |
| `internal/prompt` | Инструкция из `prompt.txt`, неизменяемый контракт формата, сборка промпта |
| `internal/imap` | Минимальный IMAP-клиент: login, select, search unseen, fetch |
| `internal/llm` | HTTP-клиент OpenAI-совместимого API, парсинг и валидация JSON |
| `internal/classify` | Локальный резервный классификатор по ключевым словам |
| `internal/digest` | Сценарий сборки: страницы, `VisibleItems`, cutoff, дедуп, история, запись файлов, отметка «прочитано» |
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
type Options struct {
    BaseURL, APIKey, Model string
    MaxTokens, MaxTokensCap int
    Timeout, MinInterval time.Duration
    Keyless, ModelsUnsupported bool
    BeforeRequest func(ctx context.Context) error
}
type Result struct { Content string; Usage Usage; Cost float64 }
func New(opts Options) *Client
func (c *Client) Complete(ctx context.Context, prompt string) (Result, error) // пауза и хук перед каждой попыткой; повтор не выше MaxTokensCap
func (c *Client) Models(ctx context.Context) ([]string, error) // GET /models, 20 с, 1 MiB; ErrModelsUnsupported для не-JSON
func ParseItems(content string, messages []domain.Message) ([]domain.Item, error) // структура и индексы; значения нормализуются

// llmprovider
type Profile struct { ID, Name, BaseURL, Model string; MaxTokens int; Keyless bool; BatchSize, MinIntervalSeconds int; APIKeyEnv, APIKeyFile string }
type Resolved struct { ID, Name, BaseURL, Model string; MaxTokens, BatchSize int; Keyless bool; MinInterval time.Duration; APIKeyEnv, APIKeyFile string; ModelListSupported, Public bool; DailyRequestLimit int }
func Presets() []Preset                       // free и custom
func Resolve(active string, profiles []Profile) (Resolved, error) // единственная точка выбора и ограничений
func Validate(profiles []Profile, active string) error            // fail fast до записи

// secretbox
type Box interface { Seal([]byte) ([]byte, error); Open([]byte) ([]byte, error) }
func Open(dataDir string) (Box, error) // DPAPI / Linux key file / Android error
func NewAESGCM(key []byte) (Box, error) // AES-256-GCM, 32-byte key

// keystore
type Store struct { ... }
func Open(path string, box secretbox.Box) (*Store, error) // nil box → secretbox.Open(dir)
func (s *Store) Get(providerID string) (string, error) // namespace llm, ErrNotFound/ErrDecrypt
func (s *Store) Set(providerID, value string) error
func (s *Store) Delete(providerID string) error
func (s *Store) GetPassword(accountID string) (string, error) // namespace gmail
func (s *Store) SetPassword(accountID, value string) error
func (s *Store) DeletePassword(accountID string) error

// llmquota
type State struct { Date string; Requests int; Notified bool; BlockedUntil string }
func Open(path string, now func() time.Time, loc *time.Location) *Store
func (s *Store) Take(limit int) (State, bool) // false, когда дневной порог исчерпан
func (s *Store) Block(d time.Duration) State  // короткая пауза после 429/402
func (s *Store) Blocked() bool
func (s *Store) BlockedUntilTime() time.Time
func (s *Store) ClaimNotification() bool      // true только первому за день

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
    Reset(ctx) error // удаляет UID-записи; seen_message_ids переживает сброс
    SeenUIDs(ctx) (map[string]bool, error)
    SeenMessageIDs(ctx) (map[string]bool, error) // mails + seen_message_ids
    Contains(ctx, uid string) (bool, error)
    MarkProcessed(ctx, domain.HistoryEntry) (bool, error) // отметка пользователя
    AddProcessed(ctx, []domain.HistoryEntry) (int, error) // карточки прогона, без seen_message_ids
    AddMarked(ctx, []domain.HistoryEntry) (int, error)    // отметки пользователя, с seen_message_ids
    History(ctx, limit int) ([]domain.HistoryEntry, error)
    Count(ctx) (int, error)
    MissingGmailIDs(ctx, limit int) ([]string, error) // UID без gmail_id, для дозаполнения
    SetGmailIDs(ctx, map[string]gmail.Ref) error      // сохраняет X-GM-MSGID и прямую ссылку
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
type Config struct { Accounts []Account; ActiveAccount string; DaysBack, MaxEmails, BodyChars, MinIntervalMinutes, DailyEmailLimit int; CutoffDate, TimeZone string; OpenBrowser, OpenOnNewMail bool; LLM LLMConfig; Telegram TelegramConfig }
type LLMConfig struct { Active string; Providers []llmprovider.Profile; /* legacy: BaseURL, APIKeyEnv, APIKeyFile, Model, MaxTokens */ }
func Load(path string) (Config, error)
func Save(path string, cfg Config) error
func Default() Config
func (c Config) Validate() error // делегирует llmprovider.Validate: https кроме loopback, лимиты, уникальные id

// digest
type Service struct { ... } // каждый аккаунт держит свой Service для отметок; прогон ограничен его run.lock
func VisibleItems(items []domain.Item, window timewindow.Window) []domain.Item // days_back не скрывает, cutoff скрывает
func (s *Service) Run(ctx context.Context, opts RunOptions) (Result, error)
func (s *Service) MarkRead(ctx context.Context, paths Paths, req MarkRequest, historyLimit int) (MarkResult, error)
func (s *Service) MarkManyRead(ctx context.Context, paths Paths, req MarkRequest, historyLimit int) (MarkResult, error)
// MarkRequest{UIDs, Revision, Window}; ErrStaleRevision -> 409 stale;
// ErrStaleUIDValidity -> 409 stale-validity

// httpapi
func New(deps Deps) *Server // валидирует обязательные колбэки и паникует со списком отсутствующих
func (s *Server) SetToken(token string) // header или ?token= -> HttpOnly cookie
func (s *Server) SetLoopbackTrust(trusted bool) // desktop: 127.0.0.1 без токена
func (s *Server) AllowHost(host string) error // один не-loopback authority для LAN
func (s *Server) Handler() http.Handler // все маршруты под Host/Origin guard, token и security headers
func (s *Server) Listen(port int) (net.Listener, error) // 127.0.0.1
func (s *Server) ListenOn(addr string) (net.Listener, error) // явный адрес для LAN
func (s *Server) Serve(listener net.Listener) error

// app
func Build(cfgPath string, opts ...Option) (*App, error)
func (a *App) SaveSetup(cfg config.Config, password, apiKey string) error // валидация -> config.json -> секреты; сбой секрета откатывает конфиг
func (a *App) SecretStatus() (passwordSet, apiKeySet bool) // только флаги, без значений
func (a *App) MaskedAPIKey() string // частично скрытый ключ активного профиля
func (a *App) AddProvider(llmprovider.Profile, string) (llmprovider.Profile, error)
func (a *App) UpdateProvider(llmprovider.Profile, string) error
func (a *App) RemoveProvider(id string) error
func (a *App) SetActiveProvider(id string) error
func (a *App) TestProvider(ctx context.Context, id string) (domain.ProviderTest, error)
func (a *App) Models(ctx context.Context) ([]string, error) // активный профиль, ключ через secrets.APIKeyFor
func (a *App) QuotaStatus() domain.QuotaStatus
func (a *App) PrivateDefault() bool // публичный профиль включает приватный режим у новой почты
```

## Аккаунты

`config.json` хранит до пяти профилей в `accounts` и выбранный `active_account`.
Старый конфиг с одним `email` превращается в первый профиль при загрузке и
переписывается в новом виде при старте.

Каждый профиль получает отдельный каталог `data/accounts/<id>/`:

```text
maillens.db      журнал UID и Message-ID, seen_message_ids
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

Планировщик обходит включённые профили последовательно, поэтому модель никогда не
получает несколько промптов одновременно. У каждого аккаунта свой `digest.Service`
для отметок и свой `run.lock`: два прогона одного ящика не идут одновременно,
отметки одного ящика сериализует мьютекс сервиса. Общего мьютекса на всё
приложение нет. Пока активный ящик собирается, HTTP отвечает на отметки 409
`busy`. `daily_email_limit` и `usage.json` считаются на ящик. Лимит
определяет переход в локальный режим, а не остановку: все письма прогона, включая
разобранные локальным резервом, попадают в `usage.json`.
`daily_token_limit` — общий для всех профилей: на старте прогон получает
остаток по `usage.log` всех ящиков и расходует его на все пакеты, не сбрасывая
между ними. Токены и стоимость неудачных вызовов, которые уже дошли до
провайдера, тоже входят в бюджет и `usage.log`.

`itemcache` хранит разбор по Message-ID и scope: инструкции, метка модели и
приватный режим. Одинаковое письмо в двух ящиках классифицируется один раз, но
после смены этих настроек старый ответ не переиспользуется. Ответ из кэша
считается модельным: он попадает в журнал, а прогон получает `source: llm`.
Прогон считается локальным, только если ни одна карточка не пришла от модели или
её кэша.

Флаг `private_mode` у профиля убирает тела писем из промпта: модель получает
тему, отправителя, дату и маркер `[тело письма скрыто приватным режимом]`,
локальный классификатор по-прежнему читает письмо внутри процесса. Контракт
запрещает занижать важность из-за скрытого тела и разрешает «неясно» только когда
ни тема, ни отправитель не дают сути.

Если модель недоступна или ответ не разобран, `classify.LocalAt` применяет первое
совпадение правил: неизвестное письмо — «средняя», банковское списание,
блокировка, долг и срок платежа — «высокая», баланс и тариф — «средняя».
Локальные карточки не журналируются автоматически и до отметки могут быть
разобраны повторно.

## Журнал, окно дат и отметки

`maillens.db` хранит `mails` (UID, Message-ID, карточки и история) и
`meta.uidvalidity`. При смене `UIDVALIDITY` `Reset` удаляет `mails`: история и
UID-записи очищаются, а `seen_message_ids` остаётся. `AddProcessed` (карточки
прогона) пишет только `mails`; `AddMarked` и импорт `state.json` дополнительно
запоминают непустой Message-ID. Поэтому после сброса непомеченное письмо
возвращается как новое под новым UID, а помеченное — нет.

`digest.VisibleItems` — единственное правило видимости сохранённых карточек:
`days_back` ограничивает только выборку IMAP, поэтому уже собранные карточки
остаются, пока пользователь их не отметит; `cutoff_date` — явный фильтр
отображения и скрывает карточки раньше даты. Карточки с неразбираемой датой
остаются видимыми. То же правило используют прогон, чтение страницы и отметки.

`pending` в `digest.json` — число писем, которые следующий запуск ещё должен
обработать: ошибки загрузки и письма сверх `max_emails` считаются, успешно
загруженные письма — нет. Дедуп по Message-ID применяется к загруженным письмам;
письмо за лимитом не загружается, поэтому его Message-ID не проверяется. Поле
пишется и тогда, когда новых писем нет.

Прогон сначала пишет `digest.json`, затем журналирует модельные карточки (свежие и
из кэша); локальные остаются вне журнала. Сбой журнала оставляет карточку видимой:
следующий прогон может показать её снова, но не теряет.

`POST /api/mark` принимает `uid`, `account_id` и `revision`; `POST /api/mark-all`
— `uids`, `account_id` и `revision`. Пустой `account_id` — активный ящик,
неизвестный — 404. Устаревшая ревизия — 409 `stale`, карточка из старой
`UIDVALIDITY` — 409 `stale-validity`, идущий сбор активного ящика — 409 `busy`;
`revision: 0` отключает проверку для старых страниц. Обе операции идут через
общий `markSelected`: пересекают выборку с окном, идемпотентны, а при опустошении
сбрасывают `scanned`, `target`, `note` и ставят `complete: true`. «Прочитать все»
отправляет карточки частями по 400; сервер принимает до 500 UID за запрос.

## Поставщики модели

`config.json` хранит до пяти профилей в `llm.providers` и активный `llm.active`.
Каждый профиль — данные: адрес, модель, лимит ответа, размер пакета, пауза и
признак «без ключа». Вендорские знания (адрес Pollinations, лимиты 1500/5/45,
публичность) находятся только в пресетах `internal/llmprovider`; бизнес-логика
не проверяет hostname.

`llmprovider.Resolve` — единственная точка выбора: применяет пресет, проверяет
URL (https, кроме loopback), требует модель, зажимает `max_tokens` в 64..32000,
`batch_size` в 1..20 и паузу в 0..3600 секунд. Для бесплатного пресета пауза не
может быть меньше 45 секунд. `Validate` отклоняет пустые и повторяющиеся id,
некорректные адреса, лимиты вне диапазона и больше пяти профилей.

Бесплатный профиль: адрес `https://text.pollinations.ai/v1`, модель
`openai-fast`, 1500 токенов ответа, 5 писем в запросе, 45 секунд между
запросами. Пять писем выбраны по замеру: на реальном endpoint 5 писем заняли 266
токенов ответа, 8 писем — 462 из 1500, поэтому пять оставляют запас на длинные
summary.

`prompt.Contract` требует JSON-массив с элементом на каждое письмо и индексами
1..N. `llm.ParseItems` допускает одну markdown-обёртку, обрезает summary до 220
символов и action до 120, а неизвестные значения нормализует: категория —
«другое», важность — «низкая». Строгой проверки значений нет, поэтому ответ с
неизвестной важностью не отклоняется, а становится низким.

`llm.Client` выдерживает паузу и вызывает `BeforeRequest` перед каждой попыткой,
включая повтор. Повтор не поднимает бюджет выше `MaxTokensCap`, который `app`
равен объявленному `max_tokens` профиля: для бесплатного это 1500, а не 3000.
`Complete` суммирует usage и cost всех попыток, включая неудачные: `runUsage`
считает их в бюджете прогона, а `usage.json` — в дневной статистике.
Ответ 429 или 402 возвращается как `llm.ErrRateLimited`.

`internal/llmquota` считает запросы к бесплатному провайдеру в `llm-quota.json`
(права 0600). Порог — 95% от лимита сервиса (95 из 100). При достижении порога
приложение один раз за день отправляет уведомление и до следующего дня
использует локальный классификатор. Ответ 429/402 ставит короткую паузу 60
секунд: `blocked_until` (RFC3339) хранится в том же файле, `providerGuard` до
окончания паузы возвращает `ErrRateLimited` без HTTP-запроса и без расхода
слота. После паузы запросы снова разрешены, дневной счётчик не меняется.
Пауза сбрасывается на новый день вместе со счётчиком. Признак `notified`
хранится там же.

Секреты лежат в `secrets.db` в таблице
`secrets(namespace, id, value BLOB, updated_at)` с первичным ключом
`(namespace, id)`. `namespace` — `llm` для ключей модели и `gmail` для паролей
почт. `value` — результат `secretbox.Box.Seal`: один байт версии плюс
платформенный шифротекст (DPAPI blob на Windows, nonce и AES-GCM на Linux,
Keystore blob на Android). Значение шифруется до `INSERT`, поэтому ни основная
база, ни WAL не видят plaintext.

`secrets.APIKeyFor` читает SQLite, затем env, затем legacy-файл. Отсутствие
строки — единственный повод для fallback; ошибка расшифровки или базы
возвращается как есть. `secrets.PasswordForStore` устроен так же для пароля
почты. Обёртки `Password`/`PasswordFor` и `APIKey` остаются для старых
установок и тестов.

Порядок открытия `app.Build`: конфиг → каталоги → `keystore.Open` (внутри
`secretbox.Open`, если box не передан) → миграция legacy-секретов → открытие
аккаунтов и планировщика. Поэтому ни один фоновый прогон не может прочитать
старый файл после точки миграции.

Миграция: старые `llm_keys` переносятся в `secrets` с шифрованием, таблица
удаляется, WAL checkpoint и `VACUUM` убирают plaintext-страницы. Пароли из
`password_file` и ключи из `api_key_file` читаются один раз, пишутся в
`secrets`, ссылки очищаются, файлы внутри каталога данных удаляются. Внешний
файл не удаляется, но приложение на него больше не смотрит. Отсутствующий или
пустой legacy-файл не фатален: ссылка очищается, запись в keystore не
создаётся, старт продолжается. Если у профиля задан `api_key_env`, файл не
импортируется: keystore начал бы побеждать env; ссылка на файл просто
очищается. Если значение не читается или не шифруется, миграция возвращает
ошибку; при потере платформенного ключа приложение не пересоздаёт его молча.

Если `llm.providers` пуст, а старые `base_url`, `model`, `max_tokens`,
`api_key_env` или `api_key_file` заполнены, создаётся профиль `default` с именем
«Основной». Пустой старый раздел даёт бесплатный профиль. Файл не
перезаписывается при загрузке без миграции: новый формат появляется при
следующем явном сохранении.

Новая почта при активном публичном профиле получает `private_mode = true`;
локальный keyless-профиль (Ollama на loopback) публичным не считается.
Существующие почты не меняются. Панель «Модель» показывает предупреждение, если
публичный профиль активен, а у какой-то почты приватный режим выключен.

## Настройки

- `GET /api/settings` отдаёт `accounts`, `active_account`, `email`, `imap_host`, `days_back`, `cutoff_date`, `max_emails`, `body_chars`, `min_interval_minutes`, `daily_email_limit`, `daily_token_limit`, `private_mode`, `llm`, `providers`, `active_provider`, `presets`, `quota` (включая `blocked` и `blocked_until`), `privacy_warning`, `privacy_emails`, `privacy_active`, флаги `password_set`, `api_key_set`, `keyless`, `api_key_masked` и `secret_problem` — понятное сообщение при ошибке расшифровки. Полных значений секретов и путей к их файлам в ответе нет.
- `POST /api/settings` принимает частичный набор: `nil` сохраняет текущее значение, пустые `password` и `api_key` оставляют прежние. `llm` из legacy-формы обновляет активный профиль. Обработчик валидирует конфиг до `SaveSetup`, поэтому отклонённая форма не трогает ни конфиг, ни секреты.
- Все мутации конфига (`SaveConfig`, `SaveSetup`, аккаунты, провайдеры, промпт) сериализованы `cfgMut`. `SaveSetup`, `AddAccount` и `UpdateAccount` пишут в порядке валидация → `config.json` → секрет; при ошибке секрета предыдущий конфиг возвращается на диск. `RemoveAccount` сохраняет конфиг до закрытия журнала и удаления пароля.
- `POST /api/provider/{add,update,remove,select,test}` управляют профилями: валидация до записи, пустой `api_key` сохраняет текущий, последний профиль удалить нельзя. `test` делает один запрос через выбранный профиль и возвращает модель, ответ и время.
- `GET /api/update` спрашивает GitHub о последнем релизе через `Deps.UpdateCheck`: 200 отдаёт `current`, `latest`, `url` и `update`, 502 — ошибку сети или ответа. Ничего не скачивается и не устанавливается.
- `SaveSetup` шифрует пароль почты и ключ модели в `secrets.db`, очищает legacy-поля `password_file`/`api_key_file` в `config.json` и удаляет старый файл только внутри каталога данных.
- `MaskedAPIKey` оставляет первые и последние символы, середину заменяет на `...`; короткие значения скрываются полностью. Страница и JSON получают только эту маску.
- `GET /api/models` идёт через `Deps.Models`: 200 с `{"models":[...],"supported":true}`, 400 без ключа, 502 при ошибке провайдера с `{"detail":"..."}`. Провайдер без JSON-списка даёт 200 с `supported:false`. Ключ не попадает ни в ответ, ни в текст ошибки.
- `GET /api/digest` отдаёт `domain.Digest` с `pending` из последнего прогона и транспортное поле `running` из `Deps.RunActive`. `running` не пишется в `output/digest.json`: файл остаётся доменным.
- `POST /api/refresh` при повторе раньше минуты отвечает 429, `Retry-After` в секундах и `retry_after` в JSON. Остаток считается от `lastRefresh` и `Deps.Now`, минимум одна секунда.
- `POST /api/prompt` сначала сохраняет инструкцию и вызывает `SaveConfig` только для legacy-полей `model`, `cutoff`, `max_emails`: промпт можно сохранить до заполнения аккаунта.
- Модель выбирается в одном диалоге на обеих платформах: кнопка с текущим значением, поиск, список провайдера, ручной ввод и «Обновить список». На ширине до 640 px это нижняя панель, шире - центрированный диалог; DOM, скрипт и тексты общие. При ошибке провайдера список не очищается; для провайдера без JSON-списка (бесплатный Pollinations) показываются подсказки пресета и ручной ввод.
- `run.js` - общий контроллер сбора для страницы дайджеста и настроек: старт, ожидание блокировки, опрос `/api/digest`, пауза 429, успех, пустой результат и прерывание. Пустой `digest.json` не показывается как идущий сбор; на странице дайджеста блок сбора живёт в пустой карточке.

## Android

`mobile.StartVersioned(dataDir, zone, offset, notifier, cipher, version)` создаёт `config.json` при первом запуске, поднимает приложение с неполным конфигом (`app.WithLenientConfig`), слушает `127.0.0.1:0` и отдаёт Java-стороне URL, токен и часовой пояс. `cipher` — Java-реализация `mobile.SecretCipher`; Go-адаптер `cipherBox` передаёт её в `app.WithSecretBox`. Без cipher на Android `app.Build` завершается ошибкой `external cipher required`, а не plaintext-режимом.

- `gomobile bind` собирает `mobile/android/app/libs/maillens.aar` для `android/arm64`, Gradle кладёт его в WebView-приложение `com.fridmak.maillens`.
- Первый запрос WebView несёт `X-Maillens-Token`; сервер ставит HttpOnly-cookie `maillens_session` и проверяет её на каждом маршруте сравнением constant-time.
- `MainActivity` держит в WebView только origin приложения, остальные http(s)-ссылки открывает через системный обработчик (Gmail для `mail.google.com`), а `file:`, `intent:`, `javascript:` блокирует. `allowBackup=false`, cleartext разрешён только для `127.0.0.1`.
- `StartAt` получает IANA-зону и запасное смещение из Java: Go на Android считает `time.Local` равным UTC. Пакет `mobile` встраивает `time/tzdata`, а `app.WithLocation` передаёт зону во все расчёты дат и в отображение.
- `AndroidSecretCipher` реализует `mobile.SecretCipher` через Android Keystore: AES-256-GCM, alias `maillens-secrets-v1`, без user-authentication, формат `version(1) || nonce(12) || ciphertext+tag`. Ключ не экспортируется; копия `secrets.db` на другом устройстве не расшифровывается.
- `app.SaveSetup` пишет `config.json`, затем шифрует пароль и ключ в `secrets.db`; сбой секрета откатывает конфиг. `SecretStatus` отдаёт только булевы флаги, `SecretProblem` — текст ошибки расшифровки без значения.
- `MailLensService` — foreground-служба с постоянным уведомлением: владеет единственным Go-приложением, переживает закрытие Activity и запускает фоновый сбор. Activity только привязывается к службе. Действие «Остановить» останавливает сервер и службу.
- `BootReceiver` принимает `BOOT_COMPLETED` и снова запускает `MailLensService`: система считает этот broadcast исключением для фонового старта foreground-службы. Принудительная остановка приложения подавляет доставку до следующего открытия — это ограничение Android, а не MailLens.
- `StartVersioned` до `app.Build` удаляет корневой `run.lock` и все `accounts/*/run.lock`: после убитого процесса эти блокировки заведомо мертвы. Сбой удаления останавливает старт, чтобы приложение не осталось навсегда «занятым».
- `RunStartup` занимает тот же busy-флаг и `runWG`, что и периодический цикл, до возврата управления; поэтому стартовый прогон не пересекается с `schedule.Loop`. `Stop` сначала отменяет прогон, затем ждёт завершения планировщика и `App.Close`.
- Планировщик общий с ПК (`internal/schedule`): интервал и durable-состояние одинаковы, различаются только источник пробуждения и питание. Wake lock берётся на время прогона, а не на всю жизнь службы.

## Фоновые проверки

| Платформа | Когда запускается |
|---|---|
| ПК | старт процесса, задача Планировщика Windows при входе и разблокировке, периодический цикл по `min_interval_minutes`, кнопка в интерфейсе |
| Android | старт foreground-службы, в том числе после перезагрузки по `BOOT_COMPLETED`, периодический цикл по `min_interval_minutes`, кнопка в интерфейсе |

Периодический цикл один и тот же: `schedule.Loop` спрашивает `App.Due` и
`App.NextRunDelay`. Время попытки хранится в `run-state.json` (`internal/runstate`),
поэтому пустой прогон и перезапуск процесса не сбивают расписание. После ошибки
действует пауза `schedule.Backoff` (5 минут). Пока проверка включена, `Loop`
пересчитывает таймер не реже раза в минуту, чтобы сон и пробуждение не сдвигали
интервал. `NextRunDelay` и `NextRunDelayFor` поднимают ожидание до остатка чужого
`run.lock`; сам backoff не больше минуты, поэтому занятый лок не заставляет цикл
пробовать раз в секунду.

`RunStartup` занимает busy-флаг и `runWG` до возврата, поэтому стартовый прогон не
пересекается с периодическим. `App.Close` отменяет прогоны, ждёт `runWG` и только
потом закрывает журналы и keystore; `Run`, `RunStartup`, `RunOnce` и `RunAsync`
регистрируются в `runWG` до работы с журналом. На ПК цикл живёт только пока
запущен процесс: во сне или после выключения проверок нет.

За проход проверяются все включённые почты по очереди; выключенная почта пропускается, её файлы остаются на диске. Страница «Проверка» повторяет этот обход: отдельные строки пароля и IMAP для каждого включённого ящика, приватный режим в деталях и состояние активного аккаунта.

## Уведомления

Оба notifier используют один слот почтовых уведомлений на приложение: Windows —
фиксированные `Tag = mail` и `Group = maillens`, Android — постоянный id `100`.
Новое уведомление заменяет предыдущее, в том числе уведомление другого ящика. Это
осознанное решение: длинная проверка не заваливает центр уведомлений, а адрес
ящика остаётся в заголовке. Один прогон одного ящика отправляет не больше одного
уведомления; ошибка сбора тоже заменяет предыдущее уведомление. Windows использует
AppUserModelID Windows PowerShell: у программы без установщика нет собственной
toast-identity.

Порог задаёт `notify_importance` в config.json: `off`, `high`, `medium` или `low`.
`low` — значение по умолчанию и поведение версий до настройки: уведомление о любом
новом письме. Прогон фильтрует новые карточки по порогу в `internal/digest`; если
после фильтра список пуст, notifier не вызывается вообще. Заголовок при `high`
считает важные письма, при остальных уровнях — все новые и отдельно важные.

## Иконки

`scripts/windows/make-icon.py` — источник `cmd/maillens/maillens.ico` (exe и
значок трея) и PWA PNG в `internal/web/assets/`. Рисунок один: тёмная плитка и
кремовая карточка. Android adaptive icon задан отдельными vector drawable с той же
палитрой; скрипт его не генерирует.

## Окно приложения

Страницы ставят заголовок `uimark.Title`, то есть текст с суффиксом ` — MailLens`. Launcher (`cmd/maillens`) перечисляет окна через `winwindow`, принимает только видимые окна Chromium (`Chrome_WidgetWin_1`, `msedge.exe`/`chrome.exe`) с этим суффиксом и активирует лучшее: `LockOSThread`, attach своего потока к foreground, `SetForegroundWindow`, опрос до 600 мс, при отказе — `FlashWindowEx`. Найденное окно никогда не дублируется: отказ фокуса не считается отсутствием окна. `ui.json` (`internal/uistate`) публикует адрес и PID сервера, а два именованных мьютекса (`internal/instance`) сериализуют запуск сервера и запросы фокуса.

## Локальная сеть

По умолчанию сервер слушает `127.0.0.1` и не виден другим устройствам. Флаг
`--lan-address 192.168.0.47` добавляет второй listener на этом адресе. Специально
принимается только юникастовый IP: `0.0.0.0` и loopback отклоняются, поэтому VPN
или второй адаптер не публикуют интерфейс случайно. LAN-режим всегда включает
токен — без него любой в той же сети прочитал бы почту, настройки и промпт.

- `AllowHost` добавляет ровно один не-loopback authority в проверку `Host`/`Origin`;
  остальные имена по-прежнему отклоняются, DNS rebinding остаётся закрытым.
- Токен — 32 случайных байта в `lan-token.txt` рядом с `config.json` (0600).
  Битый файл останавливает старт, а не заменяется молча: короткий токен ослабил бы
  единственную аутентификацию, а тихая ротация сломала бы ссылки на телефоне.
- `SetLoopbackTrust` пропускает `127.0.0.1` без токена. ПК открывает свою страницу
  как раньше, телефон получает cookie по ссылке.
- `http://<ip>:<port>/?token=...` пишется в `lan-url.txt`. Первый переход ставит
  HttpOnly-cookie `maillens_session`, убирает `token` из URL и редиректит на тот же
  путь. Cookie идёт без `Secure`, потому что LAN работает по HTTP; `HttpOnly` и
  `SameSite=Strict` остаются.
- Правило Windows Firewall приложение не создаёт: его добавляют вручную для
  подсети (`192.168.0.0/24`) и профиля текущей сети. Гостевая Wi-Fi-сеть с
  изоляцией клиентов блокирует доступ независимо от правила.

## Секреты

- `config.json`, `maillens.db`, `secrets.db`, `secrets.key`, `llm-quota.json`, `state.json`, `usage.json`, `usage.log`, `dashboard.log`, `output/`, `run.lock`, `*.exe`, `.env` — только локально.
- Пароли почт и ключи модели лежат в `secrets.db` (SQLite, WAL, 0600, таблица `secrets`) и шифруются до записи. Ключ: DPAPI user scope на Windows, Android Keystore на Android, `secrets.key` (0600) на Linux. Копия одной базы без ключа не расшифровывается; на Linux полная копия каталога с `secrets.key` — расшифровывается, это принятое ограничение до libsecret/TPM.
- При ошибке расшифровки или потере ключа приложение не стирает секрет и не подставляет plaintext: `SecretProblem`, настройки и `Selfcheck` показывают просьбу ввести пароль/ключ заново. Ключ никогда не пересоздаётся молча при наличии зашифрованных строк.
- `GMAIL_APP_PASSWORD` и `llm.api_key_env` остаются источниками, но на диск не попадают. Старые `password_file`, `llm_keys` и `api_key_file` читаются только при миграции; файлы внутри каталога данных удаляются, внешние остаются, но больше не используются.
- `config.json` не содержит значений секретов и путей к новым секретам: только id, адрес, модель и лимиты.
- В тестах и примерах только `example.com` и фиктивные ключи.
