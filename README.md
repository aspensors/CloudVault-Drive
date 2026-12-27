# CloudVault Drive

Лёгкий кроссплатформенный (Windows / macOS / Linux) клиент на **Go** (`gotd/td` + `rclone` + WinFsp/FUSE), превращающий аккаунт Telegram в виртуальный диск без лимита на размер файла и с полным шифрованием данных и индекса.

Написан с нуля (чистый Go, без Electron и без CGO) — единый бинарник **~16 МБ** с нативным окном **WebView2** на Windows, системным треем и локальным UI на `127.0.0.1` (RU / EN).

> **Происхождение и благодарности:** проект вдохновлён архитектурой [dimzfrantic/Tele2Drive](https://github.com/dimzfrantic/Tele2Drive) (английский форк [XerifeTech-code/xerife-teledisco](https://github.com/XerifeTech-code/xerife-teledisco) от **Xerife Tech**), но полностью переписан с нуля на Go (`gotd/td` + `go-webview2`) с собственным именем и улучшениями ниже. Не аффилирован с Telegram, Xerife Tech или dimzfrantic.

## Что улучшено по сравнению с Tele2Drive

- **Отдельное нативное окно на Windows:** `go-webview2` (системный Microsoft Edge WebView2, ~16 МБ вместо Electron), тёмный заголовок окна, встроенная иконка, сворачивание в трей по нажатию `×`.
- **Отдельная вкладка чатов в Telegram:** автоматически создаёт папку чатов **`CloudVault`** (рядом с «Все», «Контакты» и т. д.) и архивирует каналы диска (`FolderID: 1`), чтобы не засорять основной список чатов.
- **Лёгкость и кроссплатформенность:** чистый Go (`CGO_ENABLED=0`), работает на Windows (`WinFsp`), macOS (`macFUSE`) и Linux (`FUSE3`).
- **Быстрое чтение:** явный старт с `DC: 2`, повторное использование соединения домашнего DC (без лишнего `client.DC` пула) и дедупликация бэкапов индекса (`lastBackedRev`).
- **Аутентифицированное шифрование (Chunked `AES-256-GCM`):** вместо `AES-256-CTR` без контроля целостности каждый блок по `1 МБ` имеет свой GCM-тег (`HKDF-SHA256` ключ на часть + `AAD` с индексом чанка и флагом конца файла). Сохраняется мгновенный HTTP `Range` seek (перемотка видео, превью).
- **Шифрование индекса имён файлов:** при включённом шифровании `cloudvault-index.bin` загружается в Telegram в зашифрованном конверте (`AES-256-GCM`) — Telegram не видит даже имена файлов и названия папок.
- **Исправлен баг с многотомными файлами:** `folders.go` распознаёт оба формата подписи — `(part N/M)` и старый `(parte N/M)`.
- **Исправлен `net use`-конфликт:** локальный WebDAV-сервер принимает как `Bearer`-токен (для `rclone`), так и случайный Basic-логин/пароль.
- **Нативные миниатюры без PowerShell `Add-Type`:** прямой вызов COM `IShellItemImageFactory::GetImage` на Windows (без компиляции C# на лету и ложных срабатываний антивирусов).
- **Чистая работа с кэшем превью:** SHA-256 имена файлов, атомарная запись, LRU-очистка.
- **Защита локального Web UI:** `127.0.0.1:0`, случайный токен сессии, `HttpOnly; SameSite=Strict` cookie, проверка `Origin`, строгий CSP, отсутствие `innerHTML` с недоверенными строками.

## Подготовка к запуску

### 1. Ключи Telegram (`api_id` / `api_hash`)
Зарегистрируйте приложение на [my.telegram.org](https://my.telegram.org) (*API development tools*).
> Введите ключи прямо при первом запуске в интерфейсе (они шифруются через **Windows DPAPI** / локальный `AES-256-GCM`) либо задайте их в `.env` (см. [.env.example](.env.example)). Ключи **никогда** не зашиваются в исходный код или бинарник.

### 2. Компоненты монтирования
В `deps/` (исключены из Git) должны находиться:
- Windows: `deps/rclone.exe` и `deps/winfsp.msi` (плюс установленный **WinFsp** для файлов > 50 МБ)
- macOS / Linux: `rclone` в `PATH` (или `deps/rclone`) и установленный `macFUSE` / `fuse3`

## Сборка и тесты

```powershell
# Тесты
go test ./...

# Сборка для Windows (GUI без консольного окна)
$env:CGO_ENABLED="0"
go build -ldflags "-H=windowsgui -s -w" -o dist/cloudvault.exe ./cmd/cloudvault

# Кросс-компиляция под Linux и macOS
$env:GOOS="linux"; $env:GOARCH="amd64"; go build -ldflags "-s -w" -o dist/cloudvault-linux-amd64 ./cmd/cloudvault
$env:GOOS="darwin"; $env:GOARCH="arm64"; go build -ldflags "-s -w" -o dist/cloudvault-darwin-arm64 ./cmd/cloudvault
```

## Флаги запуска

- `--hidden` — старт свёрнутым в системный трей
- `--no-tray` — запуск без иконки в трее (для Linux/серверов)
- `--data-dir <path>` — переопределить каталог данных

> **Важно:** Telegram не заменяет полноценный бэкап. Храните единственную копию критически важных файлов в нескольких местах.
