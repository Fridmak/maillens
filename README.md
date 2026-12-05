# MailLens (Go)

Локальный дайджест Gmail: читает непрочитанные письма по IMAP, разбирает их через
LLM и показывает страницу с важностью, кратким содержанием и действиями.

Порт Python-версии на Go. Только стандартная библиотека, без внешних зависимостей.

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

## Проверки

```powershell
go vet ./...
go test ./... -cover
go test ./... -coverprofile coverage.out
go tool cover -func coverage.out
```

Текущее покрытие: 84% по модулю. По пакетам: domain 100, classify 100, llm 97.7,
notify 97.2, web 94.5, state 93.6, secrets 92.9, config/prompt 90.3, imap 90.1,
platform 83.7, digest 82.9, httpapi 77.3, app 70.

`go test -race` требует cgo и в этом окружении недоступен.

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
| `internal/httpapi` | маршруты, CSRF, самопроверка |
| `internal/notify` | уведомления Windows |
| `internal/platform` | блокировка запуска, автозапуск |
| `internal/psrun` | запуск PowerShell через UTF-16 `-EncodedCommand` |
| `internal/secrets` | чтение пароля и ключа из env или файла |

Подробные контракты — в `ARCHITECTURE.md`.

## Отличия от Python-версии

- Строгая типизация домена (`domain.Importance`, `domain.Category`).
- Журнал обработанных хранится в SQLite, а не в JSON: транзакции, WAL и уникальные индексы вместо перезаписи файла.
- Зависимости передаются через интерфейсы, поэтому IMAP, LLM, хранилище и уведомления
  подменяются в тестах без сети и без Windows API.
- Ошибки оборачиваются с контекстом, у каждой внешней операции есть таймаут.
- Формат ответа модели вынесен в код и не редактируется со страницы настроек.
