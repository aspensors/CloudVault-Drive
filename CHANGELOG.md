# Changelog

All notable changes to **CloudVault Drive** are documented in this file.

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
