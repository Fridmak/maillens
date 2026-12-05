# MailLens (Go)

Локальный дайджест Gmail: читает непрочитанные письма по IMAP, разбирает их через
LLM и показывает страницу с важностью, кратким содержанием и действиями.

Порт Python-версии на Go. Стандартная библиотека плюс единственная зависимость — чистый Go-драйвер `modernc.org/sqlite` (без cgo).

## Возможности

- IMAP-клиент Gmail: поиск непрочитанных, заголовки, тело, MIME, кодировки.
- LLM-разбор: пакеты по 8 писем, повтор с удвоенным лимитом токенов, строгая проверка JSON.
- Локальный резервный классификатор, если модель недоступна: письма не помечаются обработанными.
- Журнал в SQLite: транзакции, WAL, уникальные UID и Message-ID, индекс по времени.
- Точка отсчёта по дате: ограничивает и запросы к почте, и показ списка.
- Локальный HTTP-сервер: дайджест, настройки, проверка, JSON API, CSRF-защита.
- Живое обновление страницы, фильтры, сортировка, «Прочитано», история.
- Уведомления Windows и автозапуск.

## Хранение

- `maillens.db` — источник истины: обработанные письма, UIDVALIDITY, время обработки. SQLite в режиме WAL, уникальные индексы по `uid` и `message_id`, транзакционная запись.
- `state.json` — только для миграции со старой версии: при первом запуске записи переносятся в базу, файл остаётся нетронутым.
- `output/digest.json`, `.html`, `.md` — производные артефакты для страницы, их можно удалить и пересобрать.
- `usage.json` и `usage.log` — расход и дневной лимит.

Драйвер — `modernc.org/sqlite`, чистый Go без cgo: работает на Windows и собирается под Android.

Каталог данных по умолчанию — папка проекта. Если она синхронизируется (OneDrive, Dropbox), укажи отдельный локальный каталог:

```powershell
setx MAILLENS_DATA_DIR "$env:LOCALAPPDATA\MailLens\data"
```

Тогда `maillens.db`, `output/`, `usage.*`, `dashboard.log` и `run.lock` будут лежать там, а `config.json` и `prompt.txt` останутся в проекте.

## Безопасность

- Сервер слушает только `127.0.0.1`; все маршруты, включая GET, отклоняют чужой `Host` и `Origin` (защита от DNS rebinding).
- Ответы получают `X-Frame-Options: DENY` и `Content-Security-Policy: frame-ancestors 'none'`, поэтому встроить интерфейс в iframe нельзя.
- `llm.base_url` обязан быть `https`, кроме loopback; редирект на другой хост или на `http` запрещён. Ключ API не уйдёт по открытому каналу.
- Текст письма помечен как недоверенные данные: модели явно сказано не выполнять инструкции из тела, а строки, имитирующие `Письмо N`, `От:`, `Тема:`, экранируются.
- `body_chars` применяется до отправки в модель, лишний текст не уходит.
- `digest.js` принимает только ссылки `https://mail.google.com`, Markdown-файл экранируется.
- Дочерние процессы PowerShell не наследуют `GMAIL_APP_PASSWORD` и `OPENCODE_API_KEY`.
- `maillens.db` создаётся с правами только для пользователя; SQLite в режиме WAL, все запросы параметризованы.

## Скрипты

Windows:

```powershell
.\scripts\windows\build.ps1
.\scripts\windows\run.ps1
.\scripts\windows\test.ps1
.\scripts\windows\install-autostart.ps1
.\scripts\windows\remove-autostart.ps1
```

Linux (сборка, запуск, тесты):

```bash
./scripts/linux/build.sh
./scripts/linux/run.sh
./scripts/linux/test.sh
```

На Linux уведомления и автозапуск пока не реализованы: `notify` использует Windows-тосты, `platform` — Startup и PowerShell. Остальное (IMAP, LLM, SQLite, HTTP, страницы) работает.

Секреты

В репозиторий не попадают `config.json`, `state.json`, `output/`, логи, `run.lock`, `.exe`.
Пароль Gmail и ключ API хранятся отдельно:

- `GMAIL_APP_PASSWORD` или файл из `password_file`;
- `OPENCODE_API_KEY` или файл из `llm.api_key_file`.

На телефоне и в браузере пароль и ключ можно ввести в `Настройки`: они запишутся в `credentials/`, а в `config.json` останутся только пути. Переменные окружения по-прежнему важнее файлов.

Начни с `config.example.json`: скопируй в `config.json` и подставь свои пути. Этот файл в `.gitignore`.

Или запусти `run.bat` после сборки: он подхватит `config.json` рядом с проектом.

## Сборка и запуск

```powershell
cd MailLens
go build -o dist/maillens.exe ./cmd/maillens
.\dist\maillens.exe --config config.json
```

Флаги: `--config`, `--once` (один прогон без сервера), `--dry-run`, `--force`, `--no-browser`, `--port`, `--install-autostart`, `--remove-autostart`.

Автозапуск создаёт ярлык в Startup, который запускает `maillens.exe` с текущим конфигом.

## Android

Приложение автономное: сервер, IMAP, LLM и SQLite работают внутри процесса на телефоне, данные лежат в приватном каталоге приложения. Кроме IMAP и API модели ничего не нужно.

Требования к сборочной машине: JDK 17, Android SDK с platform 35, build-tools 35, NDK 27 и `gomobile`:

```powershell
go install golang.org/x/mobile/cmd/gomobile@latest
go install golang.org/x/mobile/cmd/gobind@latest
.\scripts\android\build-apk.ps1
.\scripts\android\install.ps1
```

`build-apk.ps1` собирает AAR для `arm64-v8a` через gomobile и debug APK через Gradle. Результат: `dist\maillens-debug.apk` с debug-подписью, только для личной установки. `install.ps1` ставит его на подключённый по adb телефон и открывает.

При первом запуске открой `Настройки` и заполни почту, пароль приложения Gmail, адрес API, модель и ключ. Пароль и ключ сохраняются в `credentials/` с правами 0600, в `config.json` попадают только пути, страница их не показывает.

Сервер слушает `127.0.0.1` на случайном порту. WebView получает одноразовый токен в заголовке `X-Maillens-Token`, сервер меняет его на HttpOnly-cookie; другие приложения на телефоне без токена получают 403.

Ограничения: Android 8+, только `arm64-v8a`; приложение работает, пока открыто, фоновой службы и push нет; release-подпись и Play не настроены.

## Проверки

```powershell
go vet ./...
go test ./... -cover
go test ./... -coverprofile coverage.out
go tool cover -func coverage.out
```

Текущее покрытие: 81.6% по модулю. По пакетам: classify 100, domain 100, notify 98.9,
web 95.2, secrets 92.9, prompt 92.3, state 92.6, imap 90.2, llm 90.2, config 89.3,
psrun 87.1, digest 83.0, mobile 82.7, httpapi 81.3, sqlite 79.8, app 70.6, platform 70.2.

`go test -race` требует cgo и в этом окружении недоступен. Гонки закрыты мьютексом
сервиса и RWMutex конфигурации, конкурентные сценарии описаны в тестах.

## Структура

| Путь | Назначение |
|---|---|
| `cmd/maillens` | точка входа, флаги, запуск сервера или одного прогона |
| `internal/app` | сборка зависимостей и сценарий запуска |
| `internal/config` | `config.json`: дефолты, загрузка, сохранение, валидация |
| `internal/journal` | интерфейс журнала обработанных писем |
| `internal/journal/sqlite` | SQLite-реализация: схема, транзакции, миграция из `state.json` |
| `internal/state` | чтение старого `state.json` для миграции |
| `internal/prompt` | инструкция, неизменяемый формат ответа, сборка промпта |
| `internal/imap` | минимальный IMAP-клиент |
| `internal/llm` | клиент OpenAI-совместимого API и разбор ответа |
| `internal/classify` | резервный классификатор по ключевым словам |
| `internal/digest` | сценарий сборки, страницы, cutoff, история, отметка «прочитано» |
| `internal/web` | встроенные CSS/JS, HTML-страницы |
| `mobile` | вход для Android: запуск сервера, токен, остановка |
| `mobile/android` | Gradle-проект WebView-приложения |
| `scripts/android` | сборка AAR и APK, установка по adb |
| `internal/httpapi` | маршруты, CSRF, самопроверка |
| `internal/notify` | уведомления Windows |
| `internal/platform` | блокировка запуска, автозапуск |
| `internal/psrun` | запуск PowerShell через UTF-16 `-EncodedCommand` |
| `internal/secrets` | чтение пароля и ключа из env или файла |

Подробные контракты — в `ARCHITECTURE.md`.

## Ограничения

- Уведомления и автозапуск реализованы только для Windows; на Linux работают сборка, IMAP, LLM, SQLite и страницы.
- Кодировка `koi8-r` не поддерживается: старое письмо в ней придёт с символами замены.
- `state.json` после миграции не удаляется и больше не обновляется; источник истины — `maillens.db`.
- Поля `telegram` и `open_on_new_mail` зарезервированы в конфиге, но пока не используются.
- `go test -race` требует cgo; в этом окружении недоступен.

## Отличия от Python-версии

- Строгая типизация домена (`domain.Importance`, `domain.Category`).
- Журнал обработанных хранится в SQLite, а не в JSON: транзакции, WAL и уникальные индексы вместо перезаписи файла.
- Зависимости передаются через интерфейсы, поэтому IMAP, LLM, хранилище и уведомления
  подменяются в тестах без сети и без Windows API.
- Ошибки оборачиваются с контекстом, у каждой внешней операции есть таймаут.
- Формат ответа модели вынесен в код и не редактируется со страницы настроек.
