# CloudVault Drive

**English** | [Русский](README_RU.md)

[![CI](https://github.com/aspensors/CloudVault-Drive/actions/workflows/ci.yml/badge.svg)](https://github.com/aspensors/CloudVault-Drive/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/aspensors/CloudVault-Drive)](https://github.com/aspensors/CloudVault-Drive/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

A lightweight cross-platform (Windows / macOS / Linux) **Go** client (`gotd/td` + `rclone` + WinFsp/FUSE) that mounts your Telegram account as a virtual drive with no file-size limit and full authenticated encryption for both file contents and the filename index.

Written from scratch in pure Go (no Electron, `CGO_ENABLED=0` for static builds) — a single **~14 MB** binary featuring a native **Per-Monitor DPI V2** frameless **WebView2** window on Windows with live DWM **Mica / Acrylic** transparency, native **`webkit2gtk-4.1`** standalone Linux GUI builds (`cloudvault-linux-{amd64,arm64}-gui`), system tray / `Quit` support, `instance.sock` single-instance wakeup, `rustyfiles`-compatible sidebar theming (`look.json` v1 / `theme.toml`), and a local `127.0.0.1` UI (EN / RU). See [CHANGELOG.md](CHANGELOG.md) for release history (latest: **v1.2.1**).

> **Origin & attribution:** inspired by the architecture of [dimzfrantic/Tele2Drive](https://github.com/dimzfrantic/Tele2Drive) (English fork of [XerifeTech-code/xerife-teledisco](https://github.com/XerifeTech-code/xerife-teledisco) by **Xerife Tech**), rewritten from scratch in Go with its own name and the improvements listed below. Appearance contract (`look.json` v1 / `theme.toml`) and sidebar styling tokens follow [gelenmedya/rustyfiles](https://github.com/gelenmedya/rustyfiles) (MIT). Not affiliated with Telegram, Xerife Tech, dimzfrantic, or gelenmedya. See [NOTICE](NOTICE).

## Screenshots

| Drive dashboard (Default Dark) — UI preview *(fictional demo data)* | Drive dashboard (Default Light via `look.json`) — UI preview *(fictional demo data)* |
| :---: | :---: |
| ![Drive dashboard dark sidebar UI preview](docs/drive-demo.png) | ![Drive dashboard light sidebar UI preview](docs/drive-light-demo.png) |

| First-run setup & preflight *(isolated empty `--data-dir`)* | Appearance & settings — UI preview *(fictional demo data)* |
| :---: | :---: |
| ![First-run setup and preflight checklist](docs/login-preflight.png) | ![Settings and Appearance UI preview](docs/settings-demo.png) |

| Chat import & folder-channel sync — UI preview *(fictional demo data)* |
| :---: |
| ![Sync tab UI preview with fictional demo data](docs/sync-demo.png) |

*Note: `login-preflight.png` uses the real state from a clean isolated launch (no `.env`, no session). `drive-demo.png`, `drive-light-demo.png`, `settings-demo.png`, and `sync-demo.png` are rendered from the real `internal/webui/static/` frontend using fictional demo state (no real account, chats, or credentials).*

---

## Quick Install & Auto-Update (One Command)

The installer **automatically installs/updates `CloudVault Drive`** (with SHA-256 verification), **cleans up obsolete/temporary files** in the install folder (leaving only the binary, `deps/rclone`, `.env`, portable `CloudVault-data/`, and your Telegram session/config/index untouched), and asks `[y/N]` before installing or updating system dependencies:
1. Checks installed system dependencies and versions (**WebView2 Runtime**, **rclone**, **WinFsp** on Windows; **fuse3 / macFUSE** and **rclone** on Linux/macOS).
2. Fetches and installs/updates the latest **CloudVault Drive** release from GitHub (SHA-256 verified; skipped in `-CheckOnly` / `--check-only` mode).
3. Automatically cleans known leftovers (`*.exe~`, `*.download`, `*.tmp`, `*.old`, used `winfsp.msi`, and stale `rclone-cache/tmp`), and asks `[y/N]` before removing any other unexpected files (while skipping user/system folders and source repos).
4. Never deletes your Telegram keys (`.env`), config (`%APPDATA%\CloudVaultDrive\config.json`), session, or index.

*Interactive runs let you choose the install folder (press `Enter` for the default path; pass `-InstallDir` / `--dir` or set `CLOUDVAULT_INSTALL_DIR` to skip the prompt).*

### Windows (PowerShell)

**One command:**
```powershell
irm https://raw.githubusercontent.com/aspensors/CloudVault-Drive/main/install.ps1 | iex
```

**Safer option (download to `%TEMP%` and inspect first — run one step at a time):**
```powershell
Invoke-WebRequest -Uri https://raw.githubusercontent.com/aspensors/CloudVault-Drive/main/install.ps1 -OutFile "$env:TEMP\install.ps1"
```
```powershell
notepad "$env:TEMP\install.ps1"
```
```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File "$env:TEMP\install.ps1"
```

**Extra flags:**
```powershell
# Only check installed versions and updates (make no changes)
powershell -NoProfile -ExecutionPolicy Bypass -File "$env:TEMP\install.ps1" -CheckOnly

# Install into a custom directory
powershell -NoProfile -ExecutionPolicy Bypass -File "$env:TEMP\install.ps1" -InstallDir "D:\Apps\CloudVault"
```

Default install path: `%LOCALAPPDATA%\CloudVaultDrive\app\` (`CloudVault.exe` and `deps\`). Re-run the **exact same command** anytime to automatically download the latest release, update `CloudVault.exe`, and remove obsolete files (keeping `.env`, Telegram session, config, and index untouched).

### Linux / macOS (Bash)

**One command:**
```bash
curl -fsSL https://raw.githubusercontent.com/aspensors/CloudVault-Drive/main/install.sh | bash
```

**Check only / custom directory:**
```bash
curl -fsSL https://raw.githubusercontent.com/aspensors/CloudVault-Drive/main/install.sh -o install.sh
bash install.sh --check-only
bash install.sh --dir "$HOME/Apps/cloudvault"
```

Default install path: `~/.local/share/cloudvault-drive/` (`cloudvault`, optional `icon.png`, and `deps/rclone`). On Linux, `install.sh` detects (or offers to install) `webkit2gtk-4.1` and selects the native `cloudvault-linux-{amd64,arm64}-gui` build (falling back to the static build if unavailable), and can optionally create `~/.local/bin/cloudvault` plus `~/.local/share/applications/cloudvault-drive.desktop`. Pass `--software-gl` if a GPU driver renders a blank WebKit window. Re-run the **exact same command** anytime to automatically update `cloudvault` and remove obsolete files (keeping `.env`, Telegram session, config, and index untouched).

### Package Managers & Build Provenance (No `irm | iex`)

- **Windows (Scoop):**
  ```powershell
  scoop install https://raw.githubusercontent.com/aspensors/CloudVault-Drive/main/scoop/cloudvault-drive.json
  ```
- **Arch Linux (`PKGBUILD`):** see [packaging/arch/PKGBUILD](packaging/arch/PKGBUILD) (`makepkg -si` inside `packaging/arch/`).
- **Verify build provenance** *(releases starting from the provenance-enabled release)*:
  ```bash
  gh attestation verify CloudVault.exe -R aspensors/CloudVault-Drive
  ```

---

## Manual Install (Step by Step)

### Step 1. Download CloudVault Drive
Open [Releases → latest](https://github.com/aspensors/CloudVault-Drive/releases/latest) and download the binary for your OS (and verify against `checksums.txt` when present):
- **Windows (64-bit):** `CloudVault.exe` *(or `cloudvault-drive-<version>-x64.zip`, containing `cloudvault-drive.exe` at ZIP root for add-on hosts, plus `icon.png` 256×256)*
- **Linux (x86_64):** `cloudvault-linux-amd64-gui` *(native `webkit2gtk-4.1` window)* or `cloudvault-linux-amd64` *(static `CGO_ENABLED=0` headless/browser)* — rename to `cloudvault` and run `chmod +x cloudvault`
- **Linux (ARM64):** `cloudvault-linux-arm64-gui` *(native `webkit2gtk-4.1` window)* or `cloudvault-linux-arm64` *(static `CGO_ENABLED=0` headless/browser)* — rename to `cloudvault` and run `chmod +x cloudvault`
- **macOS (Apple Silicon):** `cloudvault-darwin-arm64` *(rename to `cloudvault` and run `chmod +x cloudvault`)*
- **macOS (Intel):** `cloudvault-darwin-amd64` *(rename to `cloudvault` and run `chmod +x cloudvault`)*

Place the executable in any folder (for example, `C:\Apps\CloudVault\`) and create a `deps\` subfolder next to it.

### Step 2. Install Dependencies

#### Windows
1. **rclone** (required — mounts the drive):
   - Download `rclone-vX.Y.Z-windows-amd64.zip` from [rclone.org/downloads](https://rclone.org/downloads/) (or [github.com/rclone/rclone/releases](https://github.com/rclone/rclone/releases)).
   - Extract `rclone.exe` into `deps\rclone.exe` next to `CloudVault.exe` *(or add `rclone.exe` to `PATH`)*.
2. **WinFsp** (required for files larger than 50 MB):
   - Download `winfsp-*.msi` from [github.com/winfsp/winfsp/releases](https://github.com/winfsp/winfsp/releases) and install as administrator *(or run `winget install WinFsp.WinFsp`)*.
   - Optionally keep a copy of the installer in `deps\winfsp.msi`.
3. **Microsoft Edge WebView2 Runtime** (recommended — native desktop window):
   - Already preinstalled on Windows 11 and most Windows 10 systems.
   - If missing, install from [developer.microsoft.com/microsoft-edge/webview2](https://developer.microsoft.com/en-us/microsoft-edge/webview2/) *(or `winget install Microsoft.EdgeWebView2Runtime`)*. Without it, the app falls back to your browser.

#### Linux
1. **fuse3:** `sudo apt install fuse3` (Debian/Ubuntu), `sudo dnf install fuse3` (Fedora), or `sudo pacman -S fuse3` (Arch).
2. **rclone:** install via your package manager or download from [rclone.org/downloads](https://rclone.org/downloads/) and place it in `PATH` or `deps/rclone` (`chmod +x`).

#### macOS
1. **macFUSE:** download from [osxfuse.github.io](https://osxfuse.github.io/) or run `brew install --cask macfuse`.
2. **rclone:** `brew install rclone` (or place the binary in `deps/rclone`).

### Step 3. Obtain Telegram `api_id` and `api_hash`
1. Sign in to [my.telegram.org](https://my.telegram.org) with your phone number (the login code arrives inside Telegram).
2. Open **API development tools** and create an app:
   - **App title:** e.g. `CloudVault Drive` *(avoid the word `Telegram`, at least 5 characters)*
   - **Short name:** e.g. `cloudvaultdrive` *(alphanumeric, 5–32 characters)*
   - **URL:** can be left empty
   - **Platform:** `Desktop`
   - **Description:** short description *(optional)*
3. Copy **`App api_id`** (integer) and **`App api_hash`** (32-character hex string).
   > If `my.telegram.org` shows `Too many attempts. Please try again later.`, stop retrying — wait 24 hours and try from a mobile connection without VPN/proxy in an incognito window. Never use official client keys or share your `api_hash`.

### Step 4. First Launch & Setup
1. Launch `CloudVault.exe` (or `./cloudvault`).
   - *Windows SmartScreen note:* the binary is not code-signed, so Windows may warn on first run — click **More info → Run anyway**.
2. Paste your `api_id` and `api_hash` on the setup screen and click **Verify & Save**.
   - Credentials are verified against Telegram and stored encrypted with **Windows DPAPI** (or local `AES-256-GCM` with mode `0600` on Linux/macOS).
   - Developer alternative: create a `.env` file next to the binary based on [.env.example](.env.example).
3. Sign in to Telegram via **QR code** (`Telegram → Settings → Devices → Link Desktop Device`) or **phone number** (2FA cloud password supported).
4. After login, CloudVault Drive automatically:
   - creates a private storage channel named **`CloudVault Drive`**,
   - creates a dedicated **`CloudVault`** chat folder tab in Telegram and (by default) archives drive channels so your main chat list stays clean,
   - mounts the virtual drive (default **`T:`** on Windows).
5. **Optional:**
   - In **Settings**, enable **encryption** (`Chunked AES-256-GCM` + encrypted filename index). Save your password safely — lost passwords cannot be recovered.
   - In **Sync**, load your dialogs and enable auto-import from **Saved Messages**, groups, or channels into `/Telegram/<Chat>/<Category>` (and optionally enable **Sort Saved Messages into category channels** to forward them server-side into private channels inside the `CloudVault` tab — note: forwarded files are not encrypted).

---

## Project Dependencies

### 1. System Dependencies (Runtime)

| Component | OS | Required | Purpose | License |
|---|---|---|---|---|
| **rclone** | Windows, Linux, macOS | Yes | Mounts the loopback WebDAV server (`127.0.0.1`) as a drive / folder | MIT |
| **WinFsp 2.x** | Windows | For files > 50 MB | User-mode filesystem driver for Windows | GPLv3 + FLOSS |
| **Microsoft Edge WebView2 Runtime** | Windows | Recommended | Native standalone app window (browser fallback otherwise) | Microsoft |
| **FUSE3** (`fuse3`) | Linux | Yes | Filesystem mounting driver on Linux | GPL/LGPL |
| **macFUSE** | macOS | Yes | Filesystem mounting driver on macOS | Custom / BSD |
| **Telegram account + `api_id`/`api_hash`** | All | Yes | Cloud storage via official API (`my.telegram.org`) | Telegram API ToS |

### 2. Direct Go Dependencies (from [go.mod](go.mod))

Needed **only when building from source** (already compiled into release binaries):

| Module | Version | Purpose |
|---|---|---|
| `github.com/gotd/td` | `v0.122.0` | Pure-Go Telegram MTProto client (QR, 2FA, parallel upload/download, chat folders) |
| `github.com/jchv/go-webview2` | `v0.0.0-20260205173254-56598839c808` | Native WebView2 window on Windows without CGO (`go-winloader`) |
| `github.com/skip2/go-qrcode` | `v0.0.0-20200617195104-da1b6568686e` | PNG QR code generation for login |
| `golang.org/x/crypto` | `v0.36.0` | `scrypt` and `HKDF-SHA256` for vault key wrapping and chunked AEAD |
| `golang.org/x/sys` | `v0.31.0` | Windows DPAPI (`CryptProtectData`), autostart registry, Win32 API |
| `golang.org/x/text` | `v0.23.0` | Unicode NFC normalization for vault passwords |

*Building from source requires **Go 1.23+** (`CGO_ENABLED=0`, tested on Go 1.27.5).*

---

## Improvements Over Tele2Drive

- **Native standalone window on Windows:** `go-webview2` (system Edge WebView2, ~14 MB instead of Electron), dark title bar, embedded icon, hide-to-tray on close.
- **Dedicated Telegram chat folder:** automatically creates a **`CloudVault`** dialog filter tab (alongside All, Contacts, etc.) and archives drive channels (`FolderID: 1`) so they don't clutter your main chat list.
- **Optional Saved Messages channel sorter:** forwards Saved Messages items server-side (zero re-upload, originals kept) into per-category private channels (`Photos`, `Videos`, `Music`, `Documents`, `Programs`, `Archives`, `Other`) inside the `CloudVault` tab, with automatic `FLOOD_WAIT` retry and live progress.
- **Zero orphaned drives on Windows:** binds `rclone.exe` to a Windows Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) so exiting or crashing never leaves stale drive letters behind or freezes File Explorer.
- **Reliable dialog loading & DC fallback:** real MTProto pagination + 60 s single-flight cache (no `FLOOD_WAIT` loops on 100+ dialogs), `DC 2 → 4 → 1 → 5` fallback during key validation, and human-readable errors.
- **Lightweight & cross-platform:** pure Go (`CGO_ENABLED=0`), runs on Windows (`WinFsp`), macOS (`macFUSE`), and Linux (`FUSE3`).
- **Faster, self-healing reads:** explicit `DC: 2` startup, per-file DC caching after `FILE_MIGRATE`, continuation of short aligned Telegram blocks (eliminating premature `EOF` retries), complete-chunk preview cache validation, and quiet idle sync timestamps (`UpdateMetaQuiet`) with deduplicated index backups (`lastBackedRev`).
- **Authenticated encryption (Chunked `AES-256-GCM`):** replaces unauthenticated `AES-256-CTR`; each `1 MiB` block has its own GCM tag (`HKDF-SHA256` per-part key + `AAD` binding salt, chunk index, and final-chunk flag) while preserving instant HTTP `Range` seeking.
- **Encrypted filename index:** when encryption is enabled, `cloudvault-index.bin` is uploaded inside an `AES-256-GCM` envelope so Telegram cannot even read file or folder names.
- **Process secret hygiene:** `rclone` WebDAV bearer token and RC credentials are passed via environment variables (`RCLONE_WEBDAV_BEARER_TOKEN`, `RCLONE_RC_USER`, `RCLONE_RC_PASS`) rather than CLI flags exposed in process listings.
- **Metadata backup & restore:** export and import the `cloudvault-index-v1` Vault/index envelope from Settings (always encrypted when encryption is enabled, with password-gated import and compatibility checks).
- **First-run preflight checklist:** the setup screen clearly shows missing prerequisites (`rclone`, `WinFsp`/`FUSE`, `WebView2`, `api_id`/`api_hash`) with quick links and a live re-check button.
- **Fixed multi-part caption bug:** `folders.go` parses both `(part N/M)` and legacy `(parte N/M)` captions.
- **Fixed `net use` auth conflict:** the local WebDAV server accepts both Bearer tokens (for `rclone`) and random Basic credentials.
- **Native thumbnails without PowerShell `Add-Type`:** direct COM `IShellItemImageFactory::GetImage` calls on Windows (no runtime C# compilation or AV false positives).
- **Clean preview cache:** SHA-256 filenames, atomic writes, and LRU eviction.
- **Hardened local Web UI:** loopback `127.0.0.1:0`, random session token exchanged for an `HttpOnly; SameSite=Strict` cookie, `Origin` check, strict CSP, and no `innerHTML` with untrusted strings.

---

## Building From Source & Testing

```powershell
git clone https://github.com/aspensors/CloudVault-Drive.git
cd CloudVault-Drive

# Vet and run unit tests
go vet ./...
go test -count=1 ./...

# Windows GUI build (no console window)
$env:CGO_ENABLED="0"
go build -ldflags "-H=windowsgui -s -w -X cloudvault/internal/engine.AppVersion=dev" -o CloudVault.exe ./cmd/cloudvault

# Cross-compile for Linux and macOS
$env:GOOS="linux";  $env:GOARCH="amd64"; go build -ldflags "-s -w -X cloudvault/internal/engine.AppVersion=dev" -o dist/cloudvault-linux-amd64 ./cmd/cloudvault
$env:GOOS="linux";  $env:GOARCH="arm64"; go build -ldflags "-s -w -X cloudvault/internal/engine.AppVersion=dev" -o dist/cloudvault-linux-arm64 ./cmd/cloudvault
$env:GOOS="darwin"; $env:GOARCH="arm64"; go build -ldflags "-s -w -X cloudvault/internal/engine.AppVersion=dev" -o dist/cloudvault-darwin-arm64 ./cmd/cloudvault
$env:GOOS="darwin"; $env:GOARCH="amd64"; go build -ldflags "-s -w -X cloudvault/internal/engine.AppVersion=dev" -o dist/cloudvault-darwin-amd64 ./cmd/cloudvault
```

Release binaries and `checksums.txt` are built automatically by [GitHub Actions](.github/workflows/release.yml) whenever a `v*` tag is pushed.

## Launch Flags & `rustyfiles` Compatibility

Unknown CLI flags are silently ignored for host add-on compatibility:
- `--hidden` — start minimized to the system tray
- `--no-tray` — run without a tray icon (useful on headless Linux)
- `--data-dir <path>` — override the data directory
- `--theme <system|light|dark|black>` — initial theme fallback when `look.json` is absent
- `--lang <en|ru>` — initial language fallback when `look.json` is absent
- `--uninstall` — cleanly stops a running instance (via `WM_APP+4`, waits for unmount/exit), removes the Windows autostart registry entry, preserves user data, and returns exit `0` idempotently

### Appearance (`look.json` & `theme.toml`)
- **Live `look.json` v1 sync:** reads `RUSTYFILES_LOOK` (fallback: `<exeDir>/../../look.json`), polls every second reopening on atomic rename, keeps the last valid snapshot on parse errors, and pushes live updates over SSE and Windows DWM (`Mica` / `Mica Alt` / `Acrylic` / `Solid`; `glass` falls back honestly to `Acrylic` with the `look.md` surface wash table, and Windows 10/Linux/macOS fall back to `Solid`).
- **Local themes:** place `theme.toml` files (subset: top-level `font`, `text_percent`, `[dark]`, `[light]`, `[appearance].backdrop`; 256 KiB cap, traversal/symlinks rejected) under `<dataDir>/themes/<name>/theme.toml`. Five built-in presets are included (`Default Dark`, `Default Light`, `Black`, `Charcoal`, `Deep Tide`).
- **Add-on mode:** when `RUSTYFILES_LOOK` is set or the executable lives under `addons/` or `rustyfiles-addons/`, built-in update checks and the update banner are disabled automatically.
- **No external theme downloads:** all themes are built-in or local; CloudVault Drive never fetches themes from the internet.

### Linux Background Service (`systemd --user`)

Save the unit below to `~/.config/systemd/user/cloudvault.service` (after signing in once interactively so your session is stored):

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

## Uninstall

1. Run `CloudVault.exe --uninstall` *(stops the running instance cleanly so the drive unmounts, removes the Windows `HKCU\...\Run\CloudVaultDrive` autostart entry, and leaves user data untouched)* — or close **CloudVault Drive** from the tray menu (**Quit**).
2. Delete the app folder (`%LOCALAPPDATA%\CloudVaultDrive\app\` or your custom path).
3. To wipe local settings, session, and cache, remove `%APPDATA%\CloudVaultDrive\` (Windows) or `~/.config/CloudVaultDrive/` (Linux). Your files in Telegram remain untouched; revoke the session in `Telegram → Settings → Devices` if desired.

## License

Released under the [MIT License](LICENSE). See [NOTICE](NOTICE) for attribution.

> **Disclaimer:** Telegram is not a substitute for dedicated backups. Keep additional copies of critical files in more than one place.
