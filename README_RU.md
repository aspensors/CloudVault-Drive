# CloudVault Drive

[English](README.md) | **Русский**

[![CI](https://github.com/aspensors/CloudVault-Drive/actions/workflows/ci.yml/badge.svg)](https://github.com/aspensors/CloudVault-Drive/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/aspensors/CloudVault-Drive)](https://github.com/aspensors/CloudVault-Drive/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Лёгкий кроссплатформенный (Windows / macOS / Linux) клиент на **Go** (`gotd/td` + `rclone` + WinFsp/FUSE), превращающий аккаунт Telegram в виртуальный диск без лимита на размер файла и с полным шифрованием данных и индекса.

Написан с нуля (чистый Go, без Electron; `CGO_ENABLED=0` для статических сборок) — единый бинарник **~14 МБ** с нативным безрамочным окном **WebView2** (**Per-Monitor DPI V2**, живые DWM-материалы **Mica / Acrylic**) на Windows, нативным окном **Linux (`webkit2gtk-4.1`)** (`cloudvault-linux-{amd64,arm64}-gui`), треем / кнопкой `Выход` (non-tray), пробуждением через `instance.sock`, боковой раскладкой и темами в стиле `rustyfiles` (`look.json` v1 / `theme.toml`) и локальным UI на `127.0.0.1` (RU / EN). История версий — в [CHANGELOG.md](CHANGELOG.md) (актуальный релиз: **v1.2.1**).

> **Происхождение и благодарности:** проект вдохновлён архитектурой [dimzfrantic/Tele2Drive](https://github.com/dimzfrantic/Tele2Drive) (английский форк [XerifeTech-code/xerife-teledisco](https://github.com/XerifeTech-code/xerife-teledisco) от **Xerife Tech**), но полностью переписан с нуля на Go (`gotd/td` + `go-webview2`) с собственным именем и улучшениями ниже. Контракт оформления (`look.json` v1 / `theme.toml`) и токены боковой панели ориентированы на публичную документацию [gelenmedya/rustyfiles](https://github.com/gelenmedya/rustyfiles) (MIT). Не аффилирован с Telegram, Xerife Tech, dimzfrantic или gelenmedya. См. [NOTICE](NOTICE).

## Скриншоты

| Панель диска (Default Dark) — UI preview *(вымышленные демо-данные)* | Панель диска (Default Light через `look.json`) — UI preview *(вымышленные демо-данные)* |
| :---: | :---: |
| ![Превью панели диска в тёмной теме](docs/drive-demo.png) | ![Превью панели диска в светлой теме](docs/drive-light-demo.png) |

| Первый запуск и preflight *(чистый `--data-dir`)* | Настройки и оформление — UI preview *(вымышленные демо-данные)* |
| :---: | :---: |
| ![Первый запуск и проверка готовности](docs/login-preflight.png) | ![Превью настроек и выбора темы](docs/settings-demo.png) |

| Синхронизация и папки-каналы — UI preview *(вымышленные демо-данные)* |
| :---: |
| ![Превью вкладки синхронизации с вымышленными демо-данными](docs/sync-demo.png) |

*Примечание: `login-preflight.png` снят с реального состояния изолированного запуска на пустом `--data-dir` (без `.env` и сессии). `drive-demo.png`, `drive-light-demo.png`, `settings-demo.png` и `sync-demo.png` отрендерены из настоящих файлов `internal/webui/static/` с вымышленными демо-данными (без реального аккаунта, чатов или ключей).*

---

## Быстрая установка и автообновление (одной командой)

Скрипт **автоматически устанавливает и обновляет `CloudVault Drive`** (с проверкой SHA-256), **очищает папку установки от всего лишнего** (оставляя только бинарник, `deps/rclone`, `.env`, `CloudVault-data/` и ваши данные Telegram), и спрашивает `[y/N]` только перед установкой/обновлением системных зависимостей:
1. Проверяет системные зависимости и их версии (**WebView2 Runtime**, **rclone**, **WinFsp** на Windows; **fuse3 / macFUSE** и **rclone** на Linux/macOS).
2. Скачивает и автоматически ставит/обновляет последний релиз **CloudVault Drive** с GitHub (с проверкой SHA-256; в режиме `-CheckOnly` / `--check-only` ничего не меняет).
3. Автоматически удаляет только известный мусор (`*.exe~`, `*.download`, `*.tmp`, `*.old`, уже установленный `winfsp.msi`, временный `rclone-cache/tmp`), а для незнакомых лишних файлов спрашивает `[y/N]` (пользовательские/системные папки и репозитории пропускаются).
4. Никогда не трогает ваши ключи Telegram (`.env`), настройки (`%APPDATA%\CloudVaultDrive\config.json`), сессию и индекс.

*При интерактивном запуске скрипт предложит выбрать папку установки (`Enter` — путь по умолчанию; `-InstallDir` / `--dir` или `CLOUDVAULT_INSTALL_DIR` пропускает вопрос).*

### Windows (PowerShell)

**Одна команда:**
```powershell
irm https://raw.githubusercontent.com/aspensors/CloudVault-Drive/main/install.ps1 | iex
```

**Более безопасный вариант (скачать в `%TEMP%` и просмотреть — выполняйте по одной команде по порядку):**
```powershell
Invoke-WebRequest -Uri https://raw.githubusercontent.com/aspensors/CloudVault-Drive/main/install.ps1 -OutFile "$env:TEMP\install.ps1"
```
```powershell
notepad "$env:TEMP\install.ps1"
```
```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File "$env:TEMP\install.ps1"
```

**Дополнительные режимы:**
```powershell
# Только проверить установленные версии и наличие обновлений (ничего не менять)
powershell -NoProfile -ExecutionPolicy Bypass -File "$env:TEMP\install.ps1" -CheckOnly

# Установить в свою папку
powershell -NoProfile -ExecutionPolicy Bypass -File "$env:TEMP\install.ps1" -InstallDir "D:\Apps\CloudVault"
```

По умолчанию устанавливается в `%LOCALAPPDATA%\CloudVaultDrive\app\` (`CloudVault.exe` и `deps\`). Повторный запуск **той же самой команды** автоматически скачивает последний релиз, обновляет `CloudVault.exe` и удаляет всё лишнее (ключи `.env`, сессия Telegram, настройки и индекс сохраняются).

### Linux / macOS (Bash)

**Одна команда:**
```bash
curl -fsSL https://raw.githubusercontent.com/aspensors/CloudVault-Drive/main/install.sh | bash
```

**Только проверка без изменений / своя папка:**
```bash
curl -fsSL https://raw.githubusercontent.com/aspensors/CloudVault-Drive/main/install.sh -o install.sh
bash install.sh --check-only
bash install.sh --dir "$HOME/Apps/cloudvault"
```

По умолчанию устанавливается в `~/.local/share/cloudvault-drive/` (`cloudvault`, опционально `icon.png` и `deps/rclone`). На Linux `install.sh` проверяет (или предлагает установить) `webkit2gtk-4.1` и выбирает нативную сборку `cloudvault-linux-{amd64,arm64}-gui` (с fallback на статическую), а также предлагает создать симлинк `~/.local/bin/cloudvault` и ярлык `~/.local/share/applications/cloudvault-drive.desktop`. При пустом окне на проблемных GPU-драйверах доступен флаг `--software-gl`. Повторный запуск **той же самой команды** автоматически обновляет `cloudvault` и удаляет всё лишнее (ключи `.env`, сессия Telegram, настройки и индекс сохраняются).

### Установка через пакетные менеджеры и проверка подлинности (без `irm | iex`)

- **Windows (Scoop):**
  ```powershell
  scoop install https://raw.githubusercontent.com/aspensors/CloudVault-Drive/main/scoop/cloudvault-drive.json
  ```
- **Arch Linux (`PKGBUILD`):** см. [packaging/arch/PKGBUILD](packaging/arch/PKGBUILD) (`makepkg -si` в папке `packaging/arch/`).
- **Проверка сборки через GitHub Build Provenance** *(для релизов со включённой аттестацией)*:
  ```bash
  gh attestation verify CloudVault.exe -R aspensors/CloudVault-Drive
  ```

---

## Установка вручную (без команды, от и до)

### Шаг 1. Скачайте CloudVault Drive
Перейдите в [Releases → latest](https://github.com/aspensors/CloudVault-Drive/releases/latest) и скачайте файл для вашей системы (при наличии сверьте SHA-256 с `checksums.txt`):
- **Windows (64-bit):** `CloudVault.exe` *(либо `cloudvault-drive-<version>-x64.zip` с `cloudvault-drive.exe` прямо в корне архива для хостов add-on + `icon.png` 256×256)*
- **Linux (x86_64):** `cloudvault-linux-amd64-gui` *(нативное окно `webkit2gtk-4.1`)* либо `cloudvault-linux-amd64` *(статический `CGO_ENABLED=0` headless/браузер)* — переименуйте в `cloudvault` и выполните `chmod +x cloudvault`
- **Linux (ARM64):** `cloudvault-linux-arm64-gui` *(нативное окно `webkit2gtk-4.1`)* либо `cloudvault-linux-arm64` *(статический `CGO_ENABLED=0` headless/браузер)* — переименуйте в `cloudvault` и выполните `chmod +x cloudvault`
- **macOS (Apple Silicon):** `cloudvault-darwin-arm64` *(переименуйте в `cloudvault` и выполните `chmod +x cloudvault`)*
- **macOS (Intel):** `cloudvault-darwin-amd64` *(переименуйте в `cloudvault` и выполните `chmod +x cloudvault`)*

Создайте любую удобную папку (например, `C:\Apps\CloudVault\`) и положите туда исполняемый файл. Рядом создайте подпапку `deps\`.

### Шаг 2. Установите зависимости

#### Для Windows
1. **rclone** (обязательно — монтирует диск):
   - Скачайте `rclone-vX.Y.Z-windows-amd64.zip` с [rclone.org/downloads](https://rclone.org/downloads/) (или [github.com/rclone/rclone/releases](https://github.com/rclone/rclone/releases)).
   - Распакуйте `rclone.exe` в подпапку `deps\rclone.exe` рядом с `CloudVault.exe` *(либо добавьте `rclone.exe` в системный `PATH`)*.
2. **WinFsp** (обязательно для файлов крупнее 50 МБ):
   - Скачайте `winfsp-*.msi` с [github.com/winfsp/winfsp/releases](https://github.com/winfsp/winfsp/releases) и установите от имени администратора *(либо выполните `winget install WinFsp.WinFsp`)*.
   - При желании положите копию установщика в `deps\winfsp.msi`.
3. **Microsoft Edge WebView2 Runtime** (для отдельного окна приложения):
   - На Windows 11 и большинстве Windows 10 уже предустановлен.
   - Если отсутствует — скачайте с [developer.microsoft.com/microsoft-edge/webview2](https://developer.microsoft.com/en-us/microsoft-edge/webview2/) *(или `winget install Microsoft.EdgeWebView2Runtime`)*. Без него приложение всё равно работает через fallback в браузере.

#### Для Linux
1. **fuse3:** `sudo apt install fuse3` (Debian/Ubuntu), `sudo dnf install fuse3` (Fedora) или `sudo pacman -S fuse3` (Arch).
2. **rclone:** установите через пакетный менеджер или скачайте с [rclone.org/downloads](https://rclone.org/downloads/) и положите в `PATH` или `deps/rclone` (`chmod +x`).

#### Для macOS
1. **macFUSE:** скачайте с [osxfuse.github.io](https://osxfuse.github.io/) или `brew install --cask macfuse`.
2. **rclone:** `brew install rclone` (или бинарник в `deps/rclone`).

### Шаг 3. Получите `api_id` и `api_hash` в Telegram
1. Откройте [my.telegram.org](https://my.telegram.org) и войдите по номеру телефона (код придёт внутрь Telegram).
2. Перейдите в **API development tools** и создайте приложение:
   - **App title:** например `CloudVault Drive` *(без слова `Telegram`, от 5 символов)*
   - **Short name:** например `cloudvaultdrive` *(латиница/цифры, 5–32 символа)*
   - **URL:** можно оставить пустым
   - **Platform:** `Desktop`
   - **Description:** короткое описание *(необязательно)*
3. Скопируйте **`App api_id`** (число) и **`App api_hash`** (32 hex-символа).
   > Если `my.telegram.org` пишет `Too many attempts. Please try again later.`, не кликайте повторно — выждите 24 часа и попробуйте с мобильного интернета без VPN/прокси в режиме инкогнито. Никогда не используйте чужие ключи официальных клиентов и никому не передавайте свой `api_hash`.

### Шаг 4. Первый запуск и настройка
1. Запустите `CloudVault.exe` (или `./cloudvault`).
   - *Примечание Windows SmartScreen:* у программы нет платной подписи кода, поэтому при первом запуске Windows может показать «Система Windows защитила ваш компьютер» → нажмите **Подробнее → Выполнить в любом случае**.
2. Вставьте `api_id` и `api_hash` в поля на первом экране и нажмите **Проверить и сохранить**.
   - Ключ проверяется через Telegram и сохраняется зашифрованным через **Windows DPAPI** (или локальный `AES-256-GCM` с правами `0600` на Linux/macOS).
   - Альтернатива для разработчиков: создать файл `.env` рядом с `.exe` по шаблону [.env.example](.env.example).
3. Войдите в аккаунт Telegram по **QR-коду** (`Telegram → Настройки → Устройства → Подключить устройство`) или по **номеру телефона** (поддерживается облачный пароль 2FA).
4. После входа автоматически:
   - создаётся приватный канал хранения **`CloudVault Drive`**,
   - создаётся отдельная вкладка чатов **`CloudVault`** в Telegram и (по умолчанию) каналы диска убираются в архив, чтобы не засорять «Все чаты»,
   - монтируется виртуальный диск (на Windows по умолчанию **`T:`**).
5. **По желанию:**
   - Во вкладке **Настройки** включите **шифрование** (`Chunked AES-256-GCM` + шифрованный индекс имён). Запомните пароль — восстановить данные без него невозможно.
   - Во вкладке **Синхронизация** загрузите список чатов и включите автоимпорт из **Избранного (`Saved Messages`)** / групп / каналов в `/Telegram/<Чат>/<Категория>` (при желании отметьте раскладку «Избранного» по отдельным каналам-категориям во вкладке `CloudVault` — пересланные файлы не шифруются).

---

## Все зависимости проекта

### 1. Системные (нужны для запуска)

| Компонент | ОС | Обязателен | Назначение | Лицензия |
|---|---|---|---|---|
| **rclone** | Windows, Linux, macOS | Да | Монтирует локальный WebDAV-сервер (`127.0.0.1`) как диск / папку | MIT |
| **WinFsp 2.x** | Windows | Для файлов > 50 МБ | Драйвер пользовательских ФС для Windows | GPLv3 + FLOSS |
| **Microsoft Edge WebView2 Runtime** | Windows | Рекомендуется | Отдельное нативное окно приложения (без него — браузер) | Microsoft |
| **FUSE3** (`fuse3`) | Linux | Да | Драйвер монтирования ФС в Linux | GPL/LGPL |
| **macFUSE** | macOS | Да | Драйвер монтирования ФС в macOS | Custom / BSD |
| **Аккаунт Telegram + `api_id`/`api_hash`** | Все | Да | Облачное хранилище (через официальный API `my.telegram.org`) | Telegram API ToS |

### 2. Прямые Go-зависимости (из [go.mod](go.mod))

Нужны **только при сборке из исходников** (в готовом бинарнике уже скомпилированы):

| Модуль | Версия | Назначение |
|---|---|---|
| `github.com/gotd/td` | `v0.122.0` | Чистый Go MTProto-клиент Telegram (QR, 2FA, параллельный upload/download, папки чатов) |
| `github.com/jchv/go-webview2` | `v0.0.0-20260205173254-56598839c808` | Нативное окно WebView2 на Windows без CGO (`go-winloader`) |
| `github.com/skip2/go-qrcode` | `v0.0.0-20200617195104-da1b6568686e` | Генерация PNG QR-кода для входа |
| `golang.org/x/crypto` | `v0.36.0` | `scrypt` и `HKDF-SHA256` для хранилища ключей и chunked AEAD |
| `golang.org/x/sys` | `v0.31.0` | Windows DPAPI (`CryptProtectData`), реестр автозапуска, Win32 API |
| `golang.org/x/text` | `v0.23.0` | Unicode NFC-нормализация пароля шифрования |

*Для сборки из исходников требуется **Go 1.23+** (тестировалось на Go 1.27.5, `CGO_ENABLED=0`).*

---

## Что улучшено по сравнению с Tele2Drive

- **Отдельное нативное окно на Windows:** `go-webview2` (системный Microsoft Edge WebView2, ~14 МБ вместо Electron), тёмный заголовок окна, встроенная иконка, сворачивание в трей по нажатию `×`.
- **Отдельная вкладка чатов в Telegram:** автоматически создаёт папку чатов **`CloudVault`** (рядом с «Все», «Контакты» и т. д.) и архивирует каналы диска (`FolderID: 1`), чтобы не засорять основной список чатов.
- **Сортировка «Избранного» по каналам-категориям (опция):** серверная пересылка в приватные каналы `Photos`, `Videos`, `Music`, `Documents`, `Programs`, `Archives`, `Other` во вкладке `CloudVault` (без перезагрузки файлов с ПК, оригиналы остаются в «Избранном», автоматический повтор при `FLOOD_WAIT` и прогресс в UI).
- **Без «мёртвых» дисков на Windows:** `rclone.exe` привязывается к Windows Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`), поэтому при любом закрытии или падении не остаётся зависших букв дисков.
- **Надёжный список чатов и перебор DC:** корректная MTProto-пагинация + кэш на 60 с (без циклов `FLOOD_WAIT` при 100+ диалогах), перебор `DC 2 → 4 → 1 → 5` при проверке ключа и понятные тексты ошибок.
- **Лёгкость и кроссплатформенность:** чистый Go (`CGO_ENABLED=0`), работает на Windows (`WinFsp`), macOS (`macFUSE`) и Linux (`FUSE3`).
- **Быстрое самовосстанавливающееся чтение:** явный старт с `DC: 2`, кэш рабочего DC на файл после `FILE_MIGRATE`, дочитывание коротких выровненных блоков (устранены ранние `EOF` и 20× повторы), валидация целостности кэша превью и тихие локальные отметки времени синхронизации (`UpdateMetaQuiet`) + дедупликация бэкапов индекса (`lastBackedRev`).
- **Аутентифицированное шифрование (Chunked `AES-256-GCM`):** вместо `AES-256-CTR` без контроля целостности каждый блок по `1 МБ` имеет свой GCM-тег (`HKDF-SHA256` ключ на часть + `AAD` с индексом чанка и флагом конца файла). Сохраняется мгновенный HTTP `Range` seek (перемотка видео, превью).
- **Шифрование индекса имён файлов:** при включённом шифровании `cloudvault-index.bin` загружается в Telegram в зашифрованном конверте (`AES-256-GCM`) — Telegram не видит даже имена файлов и названия папок.
- **Безопасная передача секретов в `rclone`:** WebDAV bearer-токен и учётные данные RC передаются через переменные окружения (`RCLONE_WEBDAV_BEARER_TOKEN`, `RCLONE_RC_USER`, `RCLONE_RC_PASS`), а не через CLI-аргументы, видимые в списке процессов.
- **Бэкап и восстановление метаданных:** экспорт и импорт конверта `cloudvault-index-v1` (Vault и индекс файлов) прямо в «Настройках» — при включённом шифровании всегда в зашифрованном виде, с проверкой пароля и совместимости Vault ID.
- **Проверка готовности при первом запуске:** экран входа наглядно показывает, чего не хватает (`rclone`, `WinFsp`/`FUSE`, `WebView2`, `api_id`/`api_hash`), со ссылками/установкой и кнопкой «Перепроверить».
- **Исправлен баг с многотомными файлами:** `folders.go` распознаёт оба формата подписи — `(part N/M)` и старый `(parte N/M)`.
- **Исправлен `net use`-конфликт:** локальный WebDAV-сервер принимает как `Bearer`-токен (для `rclone`), так и случайный Basic-логин/пароль.
- **Нативные миниатюры без PowerShell `Add-Type`:** прямой вызов COM `IShellItemImageFactory::GetImage` на Windows (без компиляции C# на лету и ложных срабатываний антивирусов).
- **Чистая работа с кэшем превью:** SHA-256 имена файлов, атомарная запись, LRU-очистка.
- **Защита локального Web UI:** `127.0.0.1:0`, случайный токен сессии, `HttpOnly; SameSite=Strict` cookie, проверка `Origin`, строгий CSP, отсутствие `innerHTML` с недоверенными строками.

---

## Сборка из исходников и тесты

```powershell
git clone https://github.com/aspensors/CloudVault-Drive.git
cd CloudVault-Drive

# Проверка и тесты
go vet ./...
go test -count=1 ./...

# Сборка для Windows (GUI без консольного окна)
$env:CGO_ENABLED="0"
go build -ldflags "-H=windowsgui -s -w -X cloudvault/internal/engine.AppVersion=dev" -o CloudVault.exe ./cmd/cloudvault

# Кросс-компиляция под Linux и macOS
$env:GOOS="linux";  $env:GOARCH="amd64"; go build -ldflags "-s -w -X cloudvault/internal/engine.AppVersion=dev" -o dist/cloudvault-linux-amd64 ./cmd/cloudvault
$env:GOOS="linux";  $env:GOARCH="arm64"; go build -ldflags "-s -w -X cloudvault/internal/engine.AppVersion=dev" -o dist/cloudvault-linux-arm64 ./cmd/cloudvault
$env:GOOS="darwin"; $env:GOARCH="arm64"; go build -ldflags "-s -w -X cloudvault/internal/engine.AppVersion=dev" -o dist/cloudvault-darwin-arm64 ./cmd/cloudvault
$env:GOOS="darwin"; $env:GOARCH="amd64"; go build -ldflags "-s -w -X cloudvault/internal/engine.AppVersion=dev" -o dist/cloudvault-darwin-amd64 ./cmd/cloudvault
```

Релизные бинарники и `checksums.txt` собираются автоматически через [GitHub Actions](.github/workflows/release.yml) при пуше тега `v*`.

## Флаги запуска и совместимость с `rustyfiles`

Неизвестные флаги CLI безопасно игнорируются (контракт add-on):
- `--hidden` — старт свёрнутым в системный трей
- `--no-tray` — запуск без иконки в трее (для Linux/серверов)
- `--data-dir <path>` — переопределить каталог данных
- `--theme <system|light|dark|black>` — резервная тема, если нет `look.json`
- `--lang <en|ru>` — резервный язык, если нет `look.json`
- `--uninstall` — корректно останавливает запущенный экземпляр (`WM_APP+4`, ждёт размонтирования), удаляет запись автозапуска `HKCU\...\Run\CloudVaultDrive`, сохраняет пользовательские данные и идемпотентно возвращает код `0`

### Оформление (`look.json` и `theme.toml`)
- **Живой `look.json` v1:** путь берётся из `RUSTYFILES_LOOK` (fallback: `<exeDir>/../../look.json`), проверка раз в секунду с переоткрытием после атомарного rename; при ошибке парсинга сохраняется последний валидный снимок. Обновления улетают в UI по SSE и в Windows DWM (`Mica` / `Mica Alt` / `Acrylic` / `Solid`; для `glass` честно используется `Acrylic` с таблицей прозрачности `surface` из `look.md`, на Windows 10/Linux/macOS — `Solid`).
- **Локальные темы:** кладите `theme.toml` (подмножество: `font`, `text_percent`, `[dark]`, `[light]`, `[appearance].backdrop`; лимит 256 КиБ, path traversal и symlinks отклоняются) в `<dataDir>/themes/<name>/theme.toml`. Встроены 5 пресетов: `Default Dark`, `Default Light`, `Black`, `Charcoal`, `Deep Tide`.
- **Режим add-on:** если задан `RUSTYFILES_LOOK` или бинарник находится в `addons/` / `rustyfiles-addons/`, встроенная проверка обновлений и баннер релиза отключаются.
- **Без сетевых загрузок тем:** темы берутся только из встроенных пресетов и локальных файлов.

### Фоновый сервис Linux (`systemd --user`)

Сохраните файл в `~/.config/systemd/user/cloudvault.service` (предварительно один раз войдите в аккаунт интерактивно, чтобы сохранилась сессия):

```ini
[Unit]
Description=CloudVault Drive (headless WebDAV/FUSE mount)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%h/.local/share/cloudvault-drive/cloudvault --no-tray --hidden
Restart=on-failure
RestartSec=10
NoNewPrivileges=true
Environment=XDG_CONFIG_HOME=%h/.config

[Install]
WantedBy=default.target
```

```bash
systemctl --user daemon-reload
systemctl --user enable --now cloudvault.service
journalctl --user -u cloudvault.service -f
```

## Удаление

1. Выполните `CloudVault.exe --uninstall` *(аккуратно останавливает запущенный экземпляр и размонтирует диск, снимает автозапуск `HKCU\...\Run\CloudVaultDrive`, не трогая данные пользователя)* — либо закройте **CloudVault Drive** через меню трея (**Выход**).
2. Удалите папку с программой (`%LOCALAPPDATA%\CloudVaultDrive\app\` или вашу папку).
3. Чтобы стереть локальные настройки, сессию и кэш, удалите `%APPDATA%\CloudVaultDrive\` (Windows) или `~/.config/CloudVaultDrive/` (Linux). Файлы в Telegram останутся нетронутыми; при необходимости завершите сессию в `Telegram → Настройки → Устройства`.

## Лицензия

Распространяется под лицензией [MIT](LICENSE). Сведения о происхождении проекта — в файле [NOTICE](NOTICE).

> **Важно:** Telegram не заменяет полноценный бэкап. Храните единственную копию критически важных файлов в нескольких местах.
