# MailLens

[![CI](https://github.com/Fridmak/maillens/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Fridmak/maillens/actions/workflows/ci.yml)
[![Android APK](https://github.com/Fridmak/maillens/actions/workflows/android.yml/badge.svg?branch=main)](https://github.com/Fridmak/maillens/actions/workflows/android.yml)
[![Release](https://img.shields.io/badge/release-1.0.6-blue)](https://github.com/Fridmak/maillens/releases)
[![Go](https://img.shields.io/badge/Go-1.27.4-00ADD8?logo=go&logoColor=white)](go.mod)
[![Platforms](https://img.shields.io/badge/platforms-Windows%20%7C%20Android%20%7C%20Linux-informational)](#установка)

Локальный дайджест Gmail: читает непрочитанные письма по IMAP, разбирает их через
LLM и показывает важность, краткое содержание и следующий шаг. Всё работает на
вашей машине: почта, модель, журнал и настройки не проходят через сторонний сервер
MailLens.

- **Windows** — отдельное окно Edge/Chrome, PWA, уведомления и автозапуск.
- **Android** — автономный APK с foreground-службой и фоновым сбором.
- **Linux** — сервер и веб-интерфейс; уведомления и автозапуск пока только Windows.

## Содержание

- [Возможности](#возможности)
- [Установка](#установка)
  - [Windows](#windows)
  - [Android](#android)
  - [Linux](#linux)
- [Быстрый старт](#быстрый-старт)
- [Настройки](#настройки)
- [Как это работает](#как-это-работает)
- [Разработка](#разработка)
- [Тесты и качество](#тесты-и-качество)
- [Безопасность](#безопасность)
- [Структура проекта](#структура-проекта)
- [Ограничения](#ограничения)
- [Участие](#участие)
- [Лицензия](#лицензия)

## Возможности

- **IMAP Gmail**: поиск непрочитанных, заголовки, MIME, кодировки, тела писем.
- **Прямые ссылки**: `X-GM-MSGID` открывает конкретное письмо в Gmail; поиск по
  `rfc822msgid` остаётся запасным вариантом.
- **LLM-разбор**: пакеты по 8 писем, повтор с увеличенным лимитом токенов, строгая
  проверка JSON. Подходит любой OpenAI-совместимый API, не только OpenCode.
- **Локальный резерв**: если модель недоступна, работает классификатор по ключевым
  словам; такие письма не помечаются обработанными.
- **SQLite-журнал**: транзакции, WAL, уникальные UID и Message-ID, история.
- **Дайджест не теряет найденное**: новые карточки добавляются к старым, дубликаты
  убираются по UID/Message-ID. «Прочитать все» очищает дайджест, но не меняет
  флаг прочтения в Gmail.
- **Понятный прогресс**: сколько непрочитанных найдено, сколько обработано и
  сколько ждёт следующего запуска.
- **Настройки в браузере**: почта, IMAP, пароль приложения, API, модель, лимиты,
  фоновая проверка и точка отсчёта. Ключ показывается только маской.
- **Фоновый сбор**: Windows — пока запущен сервер; Android — foreground-служба с
  уведомлением и настраиваемым интервалом. Планировщик соблюдает интервал точно:
  при `2` проверка идёт каждые две минуты, а не по фиксированному тику.
- **PWA**: установка как отдельное приложение в Edge/Chrome; окно без вкладок и
  адресной строки.
- **Уведомления**: Windows-тост фокусирует уже открытое окно MailLens; Android
  показывает системное уведомление.

## Установка

### Windows

Скачайте `maillens_windows_amd64.exe` (или `arm64`) со страницы
[Releases](https://github.com/Fridmak/maillens/releases/latest), положите в
постоянную папку и запустите:

```powershell
.\maillens_windows_amd64.exe --config .\config.json
```

Или соберите из исходников:

```powershell
git clone https://github.com/Fridmak/maillens.git
cd maillens
.\scripts\windows\build.ps1
.\scripts\windows\run.ps1
```

`run.ps1` открывает отдельное окно Edge/Chrome (`--app`), без вкладок и адресной
строки. Если браузер не найден, используется системный обработчик. Флаг
`--no-browser` отключает открытие.

Скрыть консоль сервера:

```powershell
.\scripts\windows\run.ps1 -Hidden
```

Процесс отцепляется от консоли и продолжает работать в фоне. Флаг
`--background` делает то же самое при прямом запуске exe.

Флаги: `--config`, `--once`, `--dry-run`, `--force`, `--no-browser`, `--port`,
`--open`, `--background`, `--install-autostart`, `--remove-autostart`.

`--open` делает запуск идемпотентным: если сервер уже работает, он возвращает
окно MailLens, а не поднимает второй процесс и не упирается в занятый порт.

**Автозапуск:**

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\windows\install-autostart.ps1
```

Удалить:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\windows\remove-autostart.ps1
```

Автозапуск создаёт `%LOCALAPPDATA%\MailLens\start.cmd` и ярлык в Startup. При входе
в Windows сервер стартует без окна консоли и открывает отдельное окно MailLens.
Повторный запуск ярлыка при живом сервере просто возвращает окно. После переноса
папки автозапуск нужно установить заново: в ярлыке сохраняются абсолютные пути.

**PWA:** в Edge или Chrome откройте MailLens и выберите
«Приложения → Установить этот сайт как приложение». Установленный ярлык открывает
тот же локальный сервер, поэтому `maillens.exe` должен быть запущен.

### Android

Скачайте `maillens-release.apk` из
[Releases](https://github.com/Fridmak/maillens/releases/latest) и установите на
телефон (Android 8+, `arm64-v8a`). APK подписан постоянным release-ключом:
обновления ставятся поверх, удалять приложение не нужно.

Сборка из исходников требует JDK 17, Android SDK 35, NDK 27 и `gomobile`:

```powershell
go install golang.org/x/mobile/cmd/gomobile@latest
go install golang.org/x/mobile/cmd/gobind@latest
.\scripts\android\build-apk.ps1
.\scripts\android\install.ps1
```

Подробности подписи и CI — в [`docs/ci.md`](docs/ci.md).

### Linux

```bash
./scripts/linux/build.sh
./scripts/linux/test.sh
./dist/maillens --config ./config.json
```

Сервер и веб-интерфейс работают. Автозапуск, Windows-тосты и app-окно Edge/Chrome
доступны только на Windows; страницу на Linux откройте в браузере вручную.

## Быстрый старт

1. Скопируйте [`config.example.json`](config.example.json) в `config.json`.
2. Запустите MailLens.
3. Откройте `Настройки` и заполните:
   - почту и пароль приложения Gmail (не обычный пароль аккаунта);
   - адрес OpenAI-совместимого API, модель и ключ;
   - окно поиска и лимиты.
4. Нажмите «Собрать дайджест».

Пароль и ключ сохраняются в `credentials/` с правами `0600`, в `config.json`
остаются только пути. Переменные окружения важнее файлов.

## Настройки

Страница `/settings` и API `GET /api/settings` меняют подключение и лимиты:

| Поле | Ключ `config.json` | Назначение |
|---|---|---|
| Почта | `email` | адрес, с которого читаются письма |
| Сервер IMAP | `imap_host` | имя хоста без схемы и порта |
| Пароль приложения | `password_file` | путь к `credentials/gmail.password` |
| Адрес API | `llm.base_url` | корень OpenAI-совместимого API |
| Модель | `llm.model` | идентификатор модели |
| Ключ API | `llm.api_key_file` | путь к `credentials/api.key` |
| Дней назад | `days_back` | окно поиска, если точка отсчёта пуста |
| Максимум писем за запуск | `max_emails` | 1–100; остальное ждёт следующего запуска |
| Символов письма | `body_chars` | минимум 200 |
| Фоновая проверка | `min_interval_minutes` | минуты между запусками, `0` — выключено |
| Писем в день через модель | `daily_email_limit` | после лимита работает локальный классификатор |
| Точка отсчёта | `cutoff_date` | `YYYY-MM-DD`, пусто — без ограничения |

`POST /api/settings` принимает частичное обновление: отсутствующее поле сохраняет
текущее значение, пустой пароль или ключ оставляет прежний файл. Конфиг проверяется
до записи. В ответе ключ приходит только как `api_key_masked`.

`GET /api/models` запрашивает список моделей у провайдера. Без ключа — 400, при
ошибке провайдера — 502. Ключ и тело ответа провайдера в ответ не попадают.

`GET /api/digest` добавляет `running` (активный сбор) и `pending` (сколько
непрочитанных не попало в текущий запуск). `POST /api/refresh` при повторе раньше
минуты отвечает 429 и `Retry-After`. `POST /api/mark-all` одной транзакцией
переносит все карточки в историю.

## Как это работает

1. MailLens ищет **непрочитанные** письма в окне `days_back` или от `cutoff_date`.
2. Новые письма сортируются от новых к старым и разбираются пакетами.
3. Модель возвращает строгий JSON: категория, важность, summary, действие.
4. Результат попадает в `output/digest.json`, HTML и Markdown; журнал хранит
   обработанные UID и Message-ID.
5. Следующий запуск добавляет новые карточки к старым и убирает дубликаты.

Обработанные письма больше не попадают в дайджест. «Прочитать все» убирает
карточки в историю, но **не** помечает их прочитанными в Gmail. Если письмо
прочитано в Gmail, но не в MailLens, оно может остаться в дайджесте до очистки.

## Разработка

```powershell
git clone https://github.com/Fridmak/maillens.git
cd maillens
go mod download
go build -o dist/maillens.exe ./cmd/maillens
go test ./...
```

Основные пакеты:

| Путь | Назначение |
|---|---|
| `cmd/maillens` | точка входа, флаги, запуск сервера или одного прогона |
| `internal/app` | сборка зависимостей и сценарий запуска |
| `internal/config` | `config.json`: дефолты, загрузка, сохранение, валидация |
| `internal/imap` | минимальный IMAP-клиент Gmail |
| `internal/llm` | клиент OpenAI-совместимого API |
| `internal/digest` | сборка дайджеста, cutoff, история, слияние карточек |
| `internal/journal/sqlite` | SQLite-журнал и миграция из `state.json` |
| `internal/httpapi` | маршруты, CSRF, самопроверка |
| `internal/web` | встроенные CSS/JS и HTML-страницы |
| `mobile` | вход для Android: сервер, токен, часовой пояс |
| `mobile/android` | Gradle-проект WebView-приложения |
| `internal/notify` | Windows-тосты |
| `internal/platform` | блокировка запуска и автозапуск |
| `internal/secrets` | пароль и ключ из env или файла |

Подробные контракты — в [`ARCHITECTURE.md`](ARCHITECTURE.md).

## Тесты и качество

```powershell
go vet ./...
go test ./... -cover
go test ./... -coverprofile coverage.out
go tool cover -func coverage.out
```

Статус сборок: [CI](https://github.com/Fridmak/maillens/actions/workflows/ci.yml) и
[Android APK](https://github.com/Fridmak/maillens/actions/workflows/android.yml) во
вкладке Actions.

Покрытие — около 82% при пороге 80%. В CI также выполняются:

- `go test -race` (локально может требовать cgo);
- `staticcheck`, `gosec`, `govulncheck`, `gitleaks`;
- сборка Windows/Linux-бинарников и Android APK;
- quality gate по покрытию и high/critical находкам.

`go test -race` локально на Windows без cgo недоступен; race-прогон выполняется в
CI.

## Безопасность

- Сервер слушает только `127.0.0.1`; все маршруты отклоняют чужой `Host`/`Origin`
  (защита от DNS rebinding).
- Android: случайный порт, одноразовый `X-Maillens-Token`, HttpOnly-cookie,
  `allowBackup=false`, cleartext только для loopback.
- `llm.base_url` обязан быть `https`, кроме loopback; ключ не уходит по открытому
  каналу.
- Текст письма — недоверенные данные: модели запрещено выполнять инструкции из
  тела, строки вида `Письмо N`, `От:`, `Тема:` экранируются.
- `body_chars` ограничивает текст до отправки в модель.
- `digest.js` принимает только `https://mail.google.com`; Markdown экранируется.
- Секреты не наследуются дочерними процессами PowerShell.
- SQLite: параметризованные запросы, права только для пользователя.

Десктопный сервер не имеет отдельного токена: он рассчитан на личный компьютер.
Не запускайте его на общей машине с недоверенными процессами. Политика
ответственного раскрытия — в [`SECURITY.md`](SECURITY.md).

## Структура проекта

```text
cmd/maillens/          точка входа
internal/              приложение, IMAP, LLM, дайджест, SQLite, HTTP, веб
mobile/                gomobile-обвязка
mobile/android/        Gradle/WebView-приложение
scripts/               сборка Windows/Linux/Android и CI
docs/                  документация по CI
.github/workflows/     CI, Android APK, релизы
```

## Ограничения

- Windows: автозапуск и тосты; Linux: только сервер и веб-интерфейс.
- Android: 8+, только `arm64-v8a`, без push и Play.
- Android: foreground-служба держит partial wake lock, поэтому короткий интервал
  соблюдается и с выключенным экраном; это расходует батарею.
- Кодировка `koi8-r` не поддерживается.
- `state.json` после миграции не удаляется и больше не обновляется.
- Поля `telegram` и `open_on_new_mail` зарезервированы, но не используются.
- `go test -race` может требовать cgo.
- На десктопе нет токена: loopback-защита рассчитана на личный компьютер.

## Участие

1. Форкните репозиторий и создайте ветку от `develop`.
2. Держите изменения небольшими: одна логическая правка — один коммит/PR.
3. Добавляйте тесты на поведение, а не на факт вызова.
4. Перед PR выполните `gofmt`, `go vet ./...`, `go test ./...`.
5. Опишите в PR, что изменилось, зачем и как проверяли.

Стиль: Go-код документируется комментариями на английском, пользовательские тексты
— на русском. Секреты и `config.json` не коммитятся.

## Лицензия

Файл лицензии в репозитории пока не добавлен. Проект личный; если планируете
переиспользовать код, свяжитесь с автором или добавьте выбранную лицензию
(`MIT`, `Apache-2.0` и т.п.) отдельным PR.
