# Changelog

All notable changes to **CloudVault Drive** are documented in this file.

## [v1.2.1](https://github.com/aspensors/CloudVault-Drive/releases/tag/v1.2.1) — 2027-01-02

### Added
- **Native standalone Linux GUI (`cloudvault-linux-{amd64,arm64}-gui`, `//go:build linux && gui`):** minimal pure CGo host directly against `gtk+-3.0` and `webkit2gtk-4.1` (zero new Go dependencies; CI checks `ldd` links `libwebkit2gtk-4.1.so.0` and never `4.0`). Windows, macOS, and headless Linux static builds remain `CGO_ENABLED=0`.
  - Automatic headless fallback when `--no-tray` is set, both `DISPLAY` and `WAYLAND_DISPLAY` are empty, or `gtk_init_check` fails.
  - NVIDIA/Wayland blank-window guard (`WEBKIT_DISABLE_DMABUF_RENDERER=1` when unset and `/dev/nvidia0` or `/proc/driver/nvidia/version` exists) plus `--software-gl` (`WEBKIT_DISABLE_COMPOSITING_MODE=1`).
  - Window `1120×760` (min `880×580`), `Debug: false`, `g_set_prgname("cloudvault-drive")` matching `StartupWMClass=cloudvault-drive`, embedded `icon.png` via `GdkPixbufLoader`.
  - `decide-policy` keeps only `http://127.0.0.1:<port>` and `about:blank` inside the WebView; external links open via `xdg-open` (strict `http`/`https` validation).
- **Non-tray Quit button (`POST /api/quit`):** auth-protected endpoint and `hasTray` state flag show a subtle RU/EN Quit button in the sidebar footer when no system tray icon is active (headless, `--no-tray`, and Linux GUI without AppIndicator).
- **Unix domain socket wakeup (`cmd/cloudvault/single_other.go`):** `<dataDir>/instance.sock` (`0600`, SHA-256 `os.TempDir()` fallback for paths > 96 bytes) accepts strictly `"show\n"`, raises the existing GUI window (or re-opens browser in headless mode), and cleans up on exit.
- **CI / Release & Linux installer integration:**
  - Added `Build Linux GUI (webkit2gtk-4.1)` (`ubuntu-24.04` `amd64` + `ubuntu-24.04-arm` `arm64`) with `ldd` verification and `bash -n install.sh` check to `ci.yml` and `release.yml`; included both `-gui` binaries in `checksums.txt` and `attest-build-provenance@v4`.
  - `install.sh` checks/offers `webkit2gtk-4.1` (using `SIGPIPE`-safe `awk` on `ldconfig -p`), selects `-gui` when available (with static fallback), downloads verified `icon.png`, optionally links `~/.local/bin/cloudvault` (with `fish`/`bash`/`zsh` `PATH` tip) and creates `~/.local/share/applications/cloudvault-drive.desktop`, and reminds the user to restart if a running instance was stopped.
  - `packaging/arch/PKGBUILD` adds `optdepends` for `webkit2gtk-4.1`, `gtk3`, and `xdg-utils`.
- **Tests:** unit tests for `instance.sock` (`0600`, allowlist, long-path fallback), `--software-gl`, `shouldSkipFinalBackupLog`, `SetHasTray`, `OpenBrowserURL` error logging & scheme guard, and `POST /api/quit` auth.

### Fixed
- **Headless open error visibility:** `OpenAppWindow` and `OpenExternalURL` now log missing or failing `xdg-open` calls instead of silently discarding errors.
- **Clean shutdown logging:** `Engine.Shutdown()` sets `shuttingDown` so a final `BackupNow` hitting `engine was closed` logs `Skipped final index backup (connection already closed)` instead of `Index backup failed`.

## [v1.2.0](https://github.com/aspensors/CloudVault-Drive/releases/tag/v1.2.0) — 2027-01-02

### Added
- **Per-Monitor DPI Awareness V2 (Windows):** embedded application manifest (`rsrc_windows_amd64.syso` via `app.manifest` and `gen_syso.py`), runtime `SetProcessDpiAwarenessContext(PER_MONITOR_AWARE_V2)` fallback chain, and `WM_DPICHANGED` handling for razor-sharp rendering on HiDPI / 2.5K displays.
- **Native frameless Win32 WebView2 host (`window_windows.go`):** replaced the wrapper with direct `edge.Chromium` hosting featuring true transparent WebView2 (`COREWEBVIEW2_COLOR{A:0}`), live DWM `Mica` / `MicaAlt` / `Acrylic` backdrop with `DWMWCP_ROUND` corners, `WM_NCCALCSIZE` / `WM_NCHITTEST` resize & Snap Layouts, and a seamless 36 px HTML titlebar with custom SVG window controls (automatically hidden in `--no-tray` browser mode).
- **Translucent `rustyfiles`-style surfaces:** updated CSS variables (`--rf-*`) and backdrop washes so `mica`, `mica_alt`, `acrylic`, and `glass` cleanly reveal the underlying DWM material while `solid` and browser modes stay opaque.
- **Photo size reconciliation & diagnostics:** added `ShortReadError` (`io.ErrUnexpectedEOF`), WebDAV `written`/`expected` short-read diagnostics, `UpdateSinglePartSize`, and `ReconcilePhotoPartSize` hook for confirmed complete JPEG EOFs (`FF D8 ... FF D9`) without deleting files.
- **Tests:** added unit tests for `dcInvoker` single-flight & caller cancellation, `(previewKey, offset)` chunk single-flight, `FLOOD_WAIT` fail-fast, `isConfirmedShortJPEG` prefetch reconciliation, `extractForwardedIDs` `RandomID` mapping, and `ReconcilePhotoPartSize`.

### Fixed
- **Forwarded message ID scrambling (`extractForwardedIDs`):** mapped forwarded messages strictly via `UpdateMessageID.RandomID` (removing positional fallback for multi-item batches) so items sorted from Saved Messages never receive swapped Telegram message IDs, truncated JPEGs, or `unexpected EOF` errors.
- **Media download concurrency & timeouts (`internal/storage/telegram.go`):**
  - Rewrote `dcInvoker` with non-blocking per-`dcID` single-flight (`dcFlight`), detached `runCtx` dial context (20 s timeout), immediate caller cancellation, error logging, and transport-error eviction (no silent fallback to home DC).
  - Added per-`(previewKey, offset)` single-flight shared by live reads and `Prefetch`, lowered prefetch workers to 1 (pausing during active foreground reads), and bounded concurrent `UploadGetFile` RPCs (`maxConcurrentGF = 6`).
  - Added 18 s per-request timeouts on `fetchMessage`/`UploadGetFile` and foreground/prefetch `FLOOD_WAIT` fail-fast (`> 5 s` single or `> 15 s` cumulative wait) instead of blocking Explorer/`rustyfiles`.
  - Cached confirmed short complete JPEGs synchronously in `PreviewCache` so immediate retries avoid extra Telegram round-trips.
- **Mount retry responsiveness:** lowered `--low-level-retries` in `internal/mount/mounter.go` to `3` so transient read errors do not stall File Explorer / `rustyfiles`.
- **Env isolation:** unset `WEBVIEW2_DEFAULT_BACKGROUND_COLOR` immediately after `ch.Embed(hwnd)` so it is never inherited by `rclone.exe`.

## [v1.1.0](https://github.com/aspensors/CloudVault-Drive/releases/tag/v1.1.0) — 2026-12-31

### Added
- **Theme & appearance engine (`internal/appearance`):** pure-stdlib support for the `rustyfiles` `look.json` v1 contract (`RUSTYFILES_LOOK` or `<exeDir>/../../look.json`) with live atomic-rename reload (1 s polling, keeps last valid snapshot on errors), `theme.toml` local theme scanning (`<dataDir>/themes/<name>/theme.toml`, 256 KiB limit, traversal/symlink rejection), 5 built-in presets (`Default Dark`, `Default Light`, `Black`, `Charcoal`, `Deep Tide`), and strict Go-side CSS color/font validation. No external network fetches.
- **`rustyfiles`-style sidebar UI redesign:** replaced the top navigation bar with a fixed left sidebar (`Drive` / `Sync` / `Settings` / `Logs`, connection status, user badge, `RU / EN` toggle), flat bordered cards, `:focus-visible` keyboard rings, and full `--rf-*` CSS variable theming (`text_percent` scaling, hover/pressed/selection/accent/danger).
- **Appearance settings & live SSE sync:** added an Appearance card in Settings (theme preset/local theme selector, window material selector, accent preview, "Open themes folder" button), `GET/POST /api/appearance`, `GET /api/themes`, `POST /api/themes/open`, and SSE `event: appearance` updates.
- **Windows DWM window materials:** applies `DWMWA_USE_IMMERSIVE_DARK_MODE` and `DWMWA_SYSTEMBACKDROP_TYPE` (`None`, `Mica`, `Acrylic`, `MicaAlt`) live without restart, with honest `Acrylic` + `glass_washes` opacity fallback for `material: "glass"` and clean `Solid` fallback on Windows 10, Linux, and macOS.
- **`rustyfiles` add-on contract:** tolerant CLI argument parser supporting `--hidden`, `--no-tray`, `--data-dir`, `--theme`, `--lang`, and `--uninstall` while ignoring unknown flags; idempotent `--uninstall` stops the running instance via `WM_APP+4`, waits for clean unmount, and removes the Windows autostart registry entry without touching user data. Add-on mode (`RUSTYFILES_LOOK` or `addons/`/`rustyfiles-addons/` path) suppresses `updater.go` checks and hides the update banner.
- **Release packaging for add-on hosts:** `release.yml` now also attaches and attests `cloudvault-drive-<version>-x64.zip` (`cloudvault-drive.exe` at ZIP root) and `icon.png` (256×256 PNG, extracted from `app.ico`).
- **Tests & visual docs:** added unit tests for `internal/appearance`, tolerant CLI parsing, `/api/appearance` & `/api/themes`, and add-on update suppression; refreshed `docs/` screenshots with dark and light sidebar views.

## [v1.0.7](https://github.com/aspensors/CloudVault-Drive/releases/tag/v1.0.7) — 2026-12-29

### Added
- **GitHub Build Provenance:** `release.yml` now runs `actions/attest-build-provenance@v4` for all 5 release binaries and `checksums.txt` (verifiable via `gh attestation verify CloudVault.exe -R aspensors/CloudVault-Drive`).
- **Package manifests (no `irm | iex`):** added Scoop manifest ([scoop/cloudvault-drive.json](scoop/cloudvault-drive.json)) for Windows and Arch/AUR `PKGBUILD` ([packaging/arch/PKGBUILD](packaging/arch/PKGBUILD)) for `x86_64` and `aarch64`.
- **Live Windows tray tooltip:** shows mount state and active upload/download counts in EN/RU, updated via `WM_APP+3` on the tray thread only when the text changes.
- **Automated Disaster Recovery test:** `TestDisasterRecoveryEncryptedIndexAndFile` verifies clean-`DataDir` recovery from an encrypted remote index envelope, wrong-password rejection, disk reload, and chunked AEAD decryption across the 1 MiB chunk boundary.

### Fixed
- **Safer WebDAV auto-remove on `ErrNotFound`:** re-checks the backing Telegram message via uncached `MessagesExist` before deleting a file from the index (prevents transient MTProto errors from dropping multi-part files).
- **Dialog cap warning & `fileDCs` bound:** logs an explicit warning when `fetchDialogsUncached` hits the 1000-dialog cap per folder and caps `fileDCs` at 4096 entries.
- **Clipboard fallback in WebView2:** `btnUpdateCopy` now falls back to `textarea` + `document.execCommand('copy')` when `navigator.clipboard.writeText` rejects.

## [v1.0.6](https://github.com/aspensors/CloudVault-Drive/releases/tag/v1.0.6) — 2026-12-28

### Added
- **Multi-arch release builds:** added `cloudvault-linux-arm64` and `cloudvault-darwin-amd64` to GitHub Actions CI, Release workflow, `checksums.txt`, and `install.sh`.
- **Transfer speed & ETA:** active transfers now display live throughput (`MB/s` / `KB/s`), estimated time remaining, and queued state.
- **Copy update command button:** added a one-click copy button inside the new-release banner using the validated OS-specific installer command (`install.ps1` / `install.sh`).
- **Upload `mtime` preservation:** WebDAV `PUT` now preserves `X-OC-Mtime` / `Last-Modified` headers and `PROPPATCH` persists `getlastmodified` / `Win32LastModifiedTime`.
- **Tray EN/RU localization:** Windows system tray menu now follows the selected UI language.
- **Documentation:** added a `systemd --user` service example for `--no-tray` in `README.md` and `README_RU.md`, plus a UI/docs note clarifying that files forwarded from Saved Messages are not encrypted.

### Fixed
- **Double `PathUnescape` in WebDAV:** stopped double-decoding `r.URL.Path` and `Destination` headers so filenames containing `%` (e.g. `100%25.txt`) round-trip accurately.
- **WebDAV `Range` parsing:** anchored `bytes=` header regex and checked `strconv.ParseInt` errors so overflows and invalid bounds return `416 Range Not Satisfiable` instead of silently succeeding.
- **Preview cache concurrency:** replaced shared `target + ".tmp"` with `os.CreateTemp` in `PreviewCache.Put` to avoid concurrent write races.
- **Windows single-instance mutex & focus:** scoped the mutex and tray window class by normalized `dataDir` hash and raised the existing window via `AllowSetForegroundWindow` + `WM_APP+2` on repeat launch.
- **Autostart UI on Linux/macOS:** hid the Windows-only autostart checkbox via `autoStartSupported` when unsupported.
- **Installer (`install.sh`):** replaced `exit 1` with `return 1` in `verify_sha256` (so `$TMP_EXT` cleans up on rclone checksum mismatch) and avoided empty-array `set -u` failures on Bash 3.2 with `EXTRA_COUNT`.
- **Syncer `FLOOD_WAIT` error & logging:** `SortSavedToChannels` now returns contextual unrecovered `FLOOD_WAIT` errors without emitting duplicate log lines.

## [v1.0.5](https://github.com/aspensors/CloudVault-Drive/releases/tag/v1.0.5) — 2026-12-27

### Fixed
- **Media reads (`EOF` / slow loading):** `getChunk` now continues fetching aligned 4 KiB blocks when Telegram returns a short block mid-file instead of triggering premature `EOF` and 20× `rclone` retries.
- **Preview cache self-healing:** only complete chunks are stored in and served from the preview cache, automatically replacing previously truncated cached chunks.
- **Single-click category channel sorting:** `SortSavedToChannels` now waits out and retries short Telegram `FLOOD_WAIT` pauses (≤ 60 s, up to 3 attempts), paces channel creation by 2 s, and reports live progress in the UI.

### Changed
- Cached working Telegram DC IDs per file after `FILE_MIGRATE` so subsequent chunks skip the home-DC redirect round-trip.

## [v1.0.4](https://github.com/aspensors/CloudVault-Drive/releases/tag/v1.0.4) — 2026-12-27

### Fixed
- Passed a child path (`/<Category>/_`) to `folders.Manager.ChannelFor` in `SortSavedToChannels` instead of bare `/<Category>`, fixing skipped private category channel creation in Telegram.

## [v1.0.3](https://github.com/aspensors/CloudVault-Drive/releases/tag/v1.0.3) — 2026-12-27

### Fixed
- **Dialog list `FLOOD_WAIT` loop:** resolved real `offsetDate` and `InputPeer` from MTProto responses in `fetchDialogs` (fixing repeated page-1 requests for accounts with 100+ chats), added 150 ms page pacing, and stopped cleanly when offsets do not advance.
- **Orphaned drives on Windows:** bound `rclone.exe` to a Windows Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) so exiting or crashing `CloudVault.exe` automatically terminates `rclone.exe` and prevents frozen File Explorer drives.

## [v1.0.2](https://github.com/aspensors/CloudVault-Drive/releases/tag/v1.0.2) — 2026-12-27

### Added
- Opt-in **Sort Saved Messages into category channels** (`Photos`, `Videos`, `Music`, `Documents`, `Programs`, `Archives`, `Other`) inside the Telegram `CloudVault` tab using server-side `ForwardMessages` (zero re-upload, originals kept in Saved Messages, idempotent `SavedSorted` tracking).

### Fixed
- Added a 60 s single-flight cache for `fetchDialogs` to prevent concurrent `FLOOD_WAIT` bursts.
- Added `DC 2 → 4 → 1 → 5` fallback in `ValidateAPIKey` and human-readable error formatting for `FLOOD_WAIT`, `API_ID_INVALID`, and timeouts.
- Added `UpdateMetaQuiet` so idle sync ticks do not bump `rev` or upload empty index backups every 15 minutes.

## [v1.0.1](https://github.com/aspensors/CloudVault-Drive/releases/tag/v1.0.1) — 2026-12-27

### Added
- GitHub Actions **CI** (`go vet`, `go test -count=1 ./...` on Ubuntu & Windows, 3-target cross-compile) and tag-triggered **Release** workflow generating `checksums.txt` and injecting `AppVersion` via `-ldflags -X`.
- Encrypted Vault/index metadata export & import (`cloudvault-index-v1` envelope, password-gated decrypt, Vault ID compatibility check).
- First-run preflight checklist (`rclone`, `WinFsp`/`FUSE`, `WebView2`, `api_id`/`api_hash`) with allowlisted links and live re-check.
- English `README.md`, Russian `README_RU.md`, and separate `NOTICE` file.
- Default `UpdateRepo` set to `aspensors/CloudVault-Drive`.

### Security
- Moved `rclone` WebDAV bearer token and RC credentials out of CLI arguments into environment variables (`RCLONE_WEBDAV_BEARER_TOKEN`, `RCLONE_RC_USER`, `RCLONE_RC_PASS`).
- Fixed operator precedence in `hasDirtyMeta`.
- Cleaned `LICENSE` to standard MIT text so GitHub detects `MIT`.

## [v1.0.0](https://github.com/aspensors/CloudVault-Drive/releases/tag/v1.0.0) — 2026-12-27

### Added
- Initial clean-room Go rewrite (`gotd/td` + `go-webview2` + `rclone` + WinFsp/FUSE, `CGO_ENABLED=0`).
- Chunked `AES-256-GCM` encryption with `HKDF-SHA256` per-part keys and encrypted `cloudvault-index.bin`.
- Dedicated `CloudVault` Telegram chat folder tab with optional channel archiving.
- Bidirectional folder-to-channel mapping, Saved Messages/chat media import links, native Windows COM thumbnails, preview cache, and hardened loopback Web UI (`127.0.0.1`).
- Interactive PowerShell (`install.ps1`) and Bash (`install.sh`) installers (later updated on `main` to auto-update the app binary and clean obsolete files while preserving `.env` and Telegram data).
