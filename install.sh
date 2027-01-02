#!/usr/bin/env bash
set -euo pipefail

# CloudVault Drive — auto-updater & interactive dependency installer for Linux and macOS.
# Automatically installs/updates the cloudvault binary (SHA-256 verified) and cleans
# obsolete/temporary files in the install folder while preserving .env, Telegram
# session/config, index, and portable data. Asks [y/N] for system deps (FUSE, rclone).

REPO="aspensors/CloudVault-Drive"
DIR_EXPLICIT=0
if [ -n "${CLOUDVAULT_INSTALL_DIR:-}" ]; then
  INSTALL_DIR="$CLOUDVAULT_INSTALL_DIR"
  DIR_EXPLICIT=1
else
  INSTALL_DIR="$HOME/.local/share/cloudvault-drive"
fi
CHECK_ONLY=0

while [ $# -gt 0 ]; do
  case "$1" in
    --check-only) CHECK_ONLY=1 ;;
    --dir)
      if [ $# -lt 2 ] || [ -z "$2" ]; then
        echo "Missing path argument for --dir" >&2
        exit 1
      fi
      shift
      INSTALL_DIR="$1"
      DIR_EXPLICIT=1
      ;;
    *) echo "Unknown flag: $1" >&2; exit 1 ;;
  esac
  shift
done

is_protected_dir() {
  case "$1" in
    /|/usr|/usr/local|/usr/local/bin|/Applications|"$HOME"|"${XDG_DATA_HOME:-$HOME/.local/share}"|"$HOME/Desktop"|"$HOME/Downloads"|"$HOME/Documents"|"$HOME/Music"|"$HOME/Pictures"|"$HOME/Videos")
      return 0 ;;
  esac
  return 1
}

protected_dir_reason() {
  local cand="$1"
  if is_protected_dir "$cand"; then
    printf "'%s' is a protected user/system folder" "$cand"
    return 0
  fi
  if [ -d "$cand/.git" ] || [ -f "$cand/go.mod" ]; then
    printf "'%s' is a source repository (.git / go.mod)" "$cand"
    return 0
  fi
  return 1
}

normalize_install_dir() {
  python3 -c '
import os, sys
raw = sys.argv[1].strip()
if len(raw) >= 2 and ((raw[0] == "\"" and raw[-1] == "\"") or (raw[0] == "\x27" and raw[-1] == "\x27")):
    raw = raw[1:-1].strip()
if not raw:
    print(os.path.abspath(os.path.expanduser(sys.argv[2])))
    sys.exit(0)
if raw == "~":
    raw = os.environ.get("HOME", raw)
elif raw.startswith("~/"):
    raw = os.path.join(os.environ.get("HOME", "~"), raw[2:])
raw = os.path.expandvars(raw)
print(os.path.abspath(os.path.expanduser(raw)))
' "$1" "$2"
}

confirm() {
  if [ "$CHECK_ONLY" -eq 1 ]; then return 1; fi
  printf "%s [y/N] " "$1"
  read -r ans || return 1
  case "$ans" in
    y|Y|yes|YES|д|Д|да|ДА) return 0 ;;
    *) return 1 ;;
  esac
}

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
CV_GUI_ASSET=""
case "$OS-$ARCH" in
  linux-x86_64|linux-amd64)
    CV_ASSET="cloudvault-linux-amd64"
    CV_GUI_ASSET="cloudvault-linux-amd64-gui"
    RC_PATTERN="linux-amd64.zip"
    ;;
  linux-aarch64|linux-arm64)
    CV_ASSET="cloudvault-linux-arm64"
    CV_GUI_ASSET="cloudvault-linux-arm64-gui"
    RC_PATTERN="linux-arm64.zip"
    ;;
  darwin-arm64|darwin-aarch64)
    CV_ASSET="cloudvault-darwin-arm64"
    RC_PATTERN="osx-arm64.zip"
    ;;
  darwin-x86_64|darwin-amd64)
    CV_ASSET="cloudvault-darwin-amd64"
    RC_PATTERN="osx-amd64.zip"
    ;;
  *)
    echo "Prebuilt binaries are published for linux-amd64, linux-arm64, darwin-arm64, and darwin-amd64 (got $OS-$ARCH)."
    echo "Build from source: go build -o cloudvault ./cmd/cloudvault"
    exit 1
    ;;
esac

need_cmd() { command -v "$1" >/dev/null 2>&1; }
for tool in curl python3; do
  if ! need_cmd "$tool"; then
    echo "Missing required helper tool: $tool" >&2
    exit 1
  fi
done

# Bash 3.2-safe semver less-than comparison (avoids Bash 4+ parameter expansions).
ver_lt() {
  python3 -c '
import re, sys
def parse(v):
    m = re.search(r"(\d+)\.(\d+)\.(\d+)(?:\.(\d+))?", v or "")
    if not m:
        return None
    parts = [int(x) for x in m.groups() if x is not None]
    while len(parts) < 4:
        parts.append(0)
    return tuple(parts)
a, b = parse(sys.argv[1]), parse(sys.argv[2])
sys.exit(0 if (a is not None and b is not None and a < b) else 1)
' "$1" "$2"
}

# Bash 3.2-safe SHA-256 verification via python3 (no ${VAR,,}).
verify_sha256() {
  local file="$1"
  local digest="$2"
  local label="$3"
  case "$digest" in
    sha256:*)
      local exp="${digest#sha256:}"
      local act
      act="$(python3 -c '
import hashlib, sys
h = hashlib.sha256()
with open(sys.argv[1], "rb") as f:
    for chunk in iter(lambda: f.read(1048576), b""):
        h.update(chunk)
got = h.hexdigest()
print(got)
sys.exit(0 if got.lower() == sys.argv[2].lower() else 1)
' "$file" "$exp")" || {
        rm -f -- "$file"
        echo "SHA-256 mismatch for $label!" >&2
        return 1
      }
      echo "  [OK] SHA-256 verified: $act"
      ;;
  esac
}

DEFAULT_DIR="$(normalize_install_dir "$INSTALL_DIR" "$INSTALL_DIR")"
INSTALL_DIR="$DEFAULT_DIR"

if [ "$DIR_EXPLICIT" -eq 0 ] && [ "$CHECK_ONLY" -eq 0 ] && [ -t 0 ]; then
  echo "Default install folder: $DEFAULT_DIR"
  while true; do
    printf "Install folder [%s]: " "$DEFAULT_DIR"
    IFS= read -r RAW_DIR || { RAW_DIR=""; break; }
    CAND="$(normalize_install_dir "$RAW_DIR" "$DEFAULT_DIR")"
    if REASON="$(protected_dir_reason "$CAND")"; then
      echo "  [WARN] $REASON — please choose a dedicated subfolder (e.g. \$HOME/Apps/cloudvault)."
      continue
    fi
    if [ ! -e "$CAND" ]; then
      echo "  [INFO] Folder will be created: $CAND"
    fi
    echo "Install folder: $CAND"
    if [ "$CAND" != "$DEFAULT_DIR" ]; then
      printf "Continue? [Y/n] "
      IFS= read -r CONT_ANS || CONT_ANS=""
      case "$CONT_ANS" in
        n|N|no|NO|н|Н|нет|НЕТ) continue ;;
      esac
    fi
    INSTALL_DIR="$CAND"
    break
  done
fi

echo "================================================="
echo "  CloudVault Drive — Installer & Dependency Check"
echo "  Target folder: $INSTALL_DIR"
[ "$CHECK_ONLY" -eq 1 ] && echo "  Mode: CHECK ONLY (no changes will be made)"
echo "================================================="

# 1. Check FUSE driver
echo ""
echo "==> Checking FUSE driver"
if [ "$OS" = "linux" ]; then
  if [ -e /dev/fuse ] && (need_cmd fusermount3 || need_cmd fusermount); then
    echo "  [OK] FUSE is available."
  else
    echo "  [MISSING] fuse3 is not installed."
    if need_cmd apt-get && confirm "Install fuse3 via sudo apt-get install -y fuse3?"; then
      sudo apt-get update && sudo apt-get install -y fuse3
    elif need_cmd dnf && confirm "Install fuse3 via sudo dnf install -y fuse3?"; then
      sudo dnf install -y fuse3
    elif need_cmd pacman && confirm "Install fuse3 via sudo pacman -S --noconfirm fuse3?"; then
      sudo pacman -S --noconfirm fuse3
    else
      echo "  Install fuse3 with your package manager to mount drives."
    fi
  fi
else
  if [ -d /Library/Filesystems/macfuse.fs ] || [ -d /Library/Filesystems/osxfuse.fs ]; then
    echo "  [OK] macFUSE is installed."
  else
    echo "  [MISSING] macFUSE not found."
    if need_cmd brew && confirm "Install macFUSE via Homebrew (brew install --cask macfuse)?"; then
      brew install --cask macfuse
    else
      echo "  Install manually: https://osxfuse.github.io/"
    fi
  fi
fi

# Bash 3.2-safe check for WebKit2GTK 4.1 runtime availability on Linux.
has_webkit2gtk41() {
  if need_cmd pkg-config && pkg-config --exists webkit2gtk-4.1 2>/dev/null; then
    return 0
  fi
  if need_cmd ldconfig && ldconfig -p 2>/dev/null | awk '/libwebkit2gtk-4\.1\.so/{f=1} END{exit !f}'; then
    return 0
  fi
  local lib
  for lib in /usr/lib/libwebkit2gtk-4.1.so* /usr/lib64/libwebkit2gtk-4.1.so* /usr/lib/*/libwebkit2gtk-4.1.so*; do
    if [ -e "$lib" ]; then
      return 0
    fi
  done
  return 1
}

# Validate Exec/Icon path before writing a .desktop entry (reject control chars and %).
is_safe_desktop_path() {
  python3 -c '
import sys
p = sys.argv[1]
bad = any(ord(c) < 32 or c in "%\"\\\r\n" for c in p)
sys.exit(1 if (not p or bad) else 0)
' "$1"
}

# 2. Check / install / update CloudVault Drive
echo ""
echo "==> Checking CloudVault Drive release on GitHub"
CV_META="$(curl -fsSL -H 'Accept: application/vnd.github+json' "https://api.github.com/repos/$REPO/releases/latest")"
CV_TAG="$(printf '%s' "$CV_META" | python3 -c "import sys,json; print(json.load(sys.stdin)['tag_name'])")"
CV_URL="$(printf '%s' "$CV_META" | python3 -c "import sys,json; a=[x for x in json.load(sys.stdin)['assets'] if x['name']=='$CV_ASSET']; print(a[0]['browser_download_url'] if a else '')")"
CV_DIGEST="$(printf '%s' "$CV_META" | python3 -c "import sys,json; a=[x for x in json.load(sys.stdin)['assets'] if x['name']=='$CV_ASSET']; print(a[0].get('digest','') if a else '')")"
CV_ICON_URL="$(printf '%s' "$CV_META" | python3 -c "import sys,json; a=[x for x in json.load(sys.stdin)['assets'] if x['name']=='icon.png']; print(a[0]['browser_download_url'] if a else '')")"
CV_ICON_DIGEST="$(printf '%s' "$CV_META" | python3 -c "import sys,json; a=[x for x in json.load(sys.stdin)['assets'] if x['name']=='icon.png']; print(a[0].get('digest','') if a else '')")"

SELECTED_ASSET="$CV_ASSET"
SELECTED_URL="$CV_URL"
SELECTED_DIGEST="$CV_DIGEST"
SELECTED_VARIANT="static"

if [ "$OS" = "linux" ] && [ -n "$CV_GUI_ASSET" ]; then
  CV_GUI_URL="$(printf '%s' "$CV_META" | python3 -c "import sys,json; a=[x for x in json.load(sys.stdin)['assets'] if x['name']=='$CV_GUI_ASSET']; print(a[0]['browser_download_url'] if a else '')")"
  CV_GUI_DIGEST="$(printf '%s' "$CV_META" | python3 -c "import sys,json; a=[x for x in json.load(sys.stdin)['assets'] if x['name']=='$CV_GUI_ASSET']; print(a[0].get('digest','') if a else '')")"
  if [ -n "$CV_GUI_URL" ]; then
    if ! has_webkit2gtk41; then
      echo "  [INFO] webkit2gtk-4.1 not detected (needed for the native standalone Linux window)."
      if need_cmd pacman && confirm "Install webkit2gtk-4.1 and gtk3 via sudo pacman -S --needed webkit2gtk-4.1 gtk3?"; then
        sudo pacman -S --needed webkit2gtk-4.1 gtk3
      elif need_cmd apt-get && confirm "Install libwebkit2gtk-4.1-0 via sudo apt-get install -y libwebkit2gtk-4.1-0?"; then
        sudo apt-get update && sudo apt-get install -y libwebkit2gtk-4.1-0
      elif need_cmd dnf && confirm "Install webkit2gtk4.1 via sudo dnf install -y webkit2gtk4.1?"; then
        sudo dnf install -y webkit2gtk4.1
      fi
    fi
    if has_webkit2gtk41; then
      SELECTED_ASSET="$CV_GUI_ASSET"
      SELECTED_URL="$CV_GUI_URL"
      SELECTED_DIGEST="$CV_GUI_DIGEST"
      SELECTED_VARIANT="gui"
      echo "  [GUI] Native webkit2gtk-4.1 build selected ($SELECTED_ASSET)."
    else
      echo "  [INFO] webkit2gtk-4.1 is unavailable — falling back to static browser/headless build ($CV_ASSET)."
    fi
  else
    echo "  [INFO] $CV_GUI_ASSET is not in release $CV_TAG — falling back to static build ($CV_ASSET)."
  fi
fi

CV_BIN="$INSTALL_DIR/cloudvault"
VER_FILE="$INSTALL_DIR/.cloudvault-version"
VAR_FILE="$INSTALL_DIR/.cloudvault-variant"
LOCAL_VER=""
LOCAL_VAR=""
[ -f "$VER_FILE" ] && LOCAL_VER="$(head -n1 "$VER_FILE" | tr -d '[:space:]')"
[ -f "$VAR_FILE" ] && LOCAL_VAR="$(head -n1 "$VAR_FILE" | tr -d '[:space:]')"

NEED_CV=0
if [ ! -x "$CV_BIN" ]; then
  echo "  [INSTALL] cloudvault is not installed. Latest: $CV_TAG ($SELECTED_VARIANT)"
  [ "$CHECK_ONLY" -eq 0 ] && NEED_CV=1 || true
elif [ -z "$LOCAL_VER" ] || ver_lt "$LOCAL_VER" "$CV_TAG"; then
  echo "  [UPDATE] Auto-updating CloudVault Drive: ${LOCAL_VER:-unknown} -> $CV_TAG ($SELECTED_VARIANT)"
  [ "$CHECK_ONLY" -eq 0 ] && NEED_CV=1 || true
elif [ "$LOCAL_VAR" != "$SELECTED_VARIANT" ] && [ "$SELECTED_VARIANT" = "gui" ]; then
  echo "  [UPDATE] Upgrading static build to native GUI build ($SELECTED_ASSET, $CV_TAG)"
  [ "$CHECK_ONLY" -eq 0 ] && NEED_CV=1 || true
else
  echo "  [OK] CloudVault Drive is up to date ($LOCAL_VER, ${LOCAL_VAR:-static})."
fi

STOPPED_RUNNING=0
if [ "$NEED_CV" -eq 1 ]; then
  mkdir -p "$INSTALL_DIR"
  if command -v pkill >/dev/null 2>&1; then
    if command -v pgrep >/dev/null 2>&1 && pgrep -x cloudvault >/dev/null 2>&1; then
      STOPPED_RUNNING=1
    fi
    pkill -x cloudvault 2>/dev/null || true
    sleep 0.5 || true
  fi
  TMP_BIN="$CV_BIN.download"
  curl -fL "$SELECTED_URL" -o "$TMP_BIN"
  verify_sha256 "$TMP_BIN" "$SELECTED_DIGEST" "$SELECTED_ASSET" || exit 1
  chmod +x "$TMP_BIN"
  mv "$TMP_BIN" "$CV_BIN"
  printf '%s\n' "$CV_TAG" > "$VER_FILE"
  printf '%s\n' "$SELECTED_VARIANT" > "$VAR_FILE"
  echo "  [DONE] Installed $CV_BIN ($CV_TAG, $SELECTED_VARIANT)"
fi

# 3. Check / install / update rclone
echo ""
echo "==> Checking rclone"
DEPS_DIR="$INSTALL_DIR/deps"
LOCAL_RC="$DEPS_DIR/rclone"
ACTIVE_RC=""
[ -x "$LOCAL_RC" ] && ACTIVE_RC="$LOCAL_RC"
[ -z "$ACTIVE_RC" ] && need_cmd rclone && ACTIVE_RC="$(command -v rclone)"

RC_META="$(curl -fsSL -H 'Accept: application/vnd.github+json' "https://api.github.com/repos/rclone/rclone/releases/latest")"
RC_TAG="$(printf '%s' "$RC_META" | python3 -c "import sys,json; print(json.load(sys.stdin)['tag_name'])")"
RC_URL="$(printf '%s' "$RC_META" | python3 -c "import sys,json; a=[x for x in json.load(sys.stdin)['assets'] if x['name'].endswith('$RC_PATTERN')]; print(a[0]['browser_download_url'] if a else '')")"
RC_DIGEST="$(printf '%s' "$RC_META" | python3 -c "import sys,json; a=[x for x in json.load(sys.stdin)['assets'] if x['name'].endswith('$RC_PATTERN')]; print(a[0].get('digest','') if a else '')")"

LOCAL_RC_VER=""
if [ -n "$ACTIVE_RC" ]; then
  LOCAL_RC_VER="$("$ACTIVE_RC" version 2>/dev/null | head -n1 | grep -oE 'v?[0-9]+\.[0-9]+\.[0-9]+' || true)"
fi

NEED_RC=0
if [ -z "$ACTIVE_RC" ]; then
  echo "  [MISSING] rclone not found. Latest: $RC_TAG"
  confirm "Download rclone $RC_TAG into $DEPS_DIR?" && NEED_RC=1 || true
elif [ -n "$LOCAL_RC_VER" ] && ver_lt "$LOCAL_RC_VER" "$RC_TAG"; then
  echo "  [UPDATE] rclone: $LOCAL_RC_VER -> $RC_TAG ($ACTIVE_RC)"
  confirm "Download updated rclone $RC_TAG into $DEPS_DIR?" && NEED_RC=1 || true
else
  echo "  [OK] rclone ${LOCAL_RC_VER:-installed} ($ACTIVE_RC)"
fi

if [ "$NEED_RC" -eq 1 ]; then
  mkdir -p "$DEPS_DIR"
  TMP_ZIP="$(mktemp -t rclone-XXXXXX.zip)"
  TMP_EXT="$(mktemp -d -t rclone-ext-XXXXXX)"
  curl -fL "$RC_URL" -o "$TMP_ZIP"
  verify_sha256 "$TMP_ZIP" "$RC_DIGEST" "rclone" || { rm -rf "$TMP_EXT"; exit 1; }
  python3 -c "import zipfile,sys; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])" "$TMP_ZIP" "$TMP_EXT"
  RC_FOUND="$(find "$TMP_EXT" -type f -name rclone | head -n1)"
  cp "$RC_FOUND" "$LOCAL_RC"
  chmod +x "$LOCAL_RC"
  rm -rf "$TMP_ZIP" "$TMP_EXT"
  echo "  [DONE] Installed $LOCAL_RC ($RC_TAG)"
fi

# 4. Clean up known temporary leftovers automatically; ask [y/N] before removing unknown extra files.
echo ""
echo "==> Cleaning up obsolete/temporary files (preserving .env, Telegram session, config & index)"
REMOVED=0
remove_or_report() {
  local target="$1"
  [ -e "$target" ] || [ -L "$target" ] || return 0
  if [ "$CHECK_ONLY" -eq 1 ]; then
    echo "  [WOULD REMOVE] $target"
  else
    rm -rf -- "$target"
    echo "  [REMOVED] $target"
    REMOVED=$((REMOVED + 1))
  fi
}

if [ -d "$INSTALL_DIR" ]; then
  REAL_DIR="$(cd "$INSTALL_DIR" && pwd)"
  # Always remove known CloudVault temp leftovers.
  shopt -s nullglob
  for f in "$REAL_DIR"/*.download "$REAL_DIR"/*.tmp "$REAL_DIR"/*.old "$REAL_DIR"/cloudvault~; do
    [ -e "$f" ] || continue
    remove_or_report "$f"
  done
  shopt -u nullglob

  if REASON="$(protected_dir_reason "$REAL_DIR")"; then
    echo "  [SKIP] $REASON — only temp leftovers were cleaned."
  else
    EXTRA_ITEMS=()
    EXTRA_COUNT=0
    shopt -s nullglob dotglob
    for item in "$REAL_DIR"/*; do
      base="$(basename "$item")"
      case "$base" in
        .|..|cloudvault|.cloudvault-version|.cloudvault-variant|icon.png|.env|portable|CloudVault-data|deps|*.download|*.tmp|*.old|cloudvault~) ;;
        *) EXTRA_ITEMS+=("$item"); EXTRA_COUNT=$((EXTRA_COUNT + 1)) ;;
      esac
    done
    if [ -d "$REAL_DIR/deps" ]; then
      for item in "$REAL_DIR/deps"/*; do
        base="$(basename "$item")"
        case "$base" in
          .|..|rclone) ;;
          *) EXTRA_ITEMS+=("$item"); EXTRA_COUNT=$((EXTRA_COUNT + 1)) ;;
        esac
      done
    fi
    shopt -u nullglob dotglob

    if [ "$EXTRA_COUNT" -gt 0 ]; then
      echo "  Found extra file(s) outside the CloudVault allowlist:"
      for item in "${EXTRA_ITEMS[@]}"; do
        echo "    [EXTRA] $item"
      done
      if [ "$CHECK_ONLY" -eq 1 ]; then
        echo "  [INFO] Run without --check-only to review and optionally remove these items."
      elif confirm "Remove these $EXTRA_COUNT extra item(s) from $REAL_DIR?"; then
        for item in "${EXTRA_ITEMS[@]}"; do
          remove_or_report "$item"
        done
      else
        echo "  [KEPT] Extra items left untouched."
      fi
    fi
  fi
fi

# Clean only stale temp files inside data dir (never touch config.json*, local-key.bin, index*.json).
if [ -d "$INSTALL_DIR/CloudVault-data" ] || [ -f "$INSTALL_DIR/portable" ]; then
  DATA_DIR="$INSTALL_DIR/CloudVault-data"
else
  DATA_DIR="${XDG_CONFIG_HOME:-$HOME/.config}/CloudVaultDrive"
fi
if [ -d "$DATA_DIR/rclone-cache/tmp" ]; then
  shopt -s nullglob dotglob
  for item in "$DATA_DIR/rclone-cache/tmp"/*; do
    remove_or_report "$item"
  done
  shopt -u nullglob dotglob
fi
if [ "$CHECK_ONLY" -eq 0 ]; then
  echo "  [OK] Cleanup finished ($REMOVED item(s) removed). Preserved .env, config, Telegram session & index."
fi

# 5. Optional Linux desktop integration (icon, ~/.local/bin symlink, .desktop entry)
if [ "$OS" = "linux" ] && [ "$CHECK_ONLY" -eq 0 ]; then
  if confirm "Create app menu shortcut (~/.local/share/applications/cloudvault-drive.desktop), icon, and ~/.local/bin/cloudvault symlink?"; then
    ICON_PATH="$INSTALL_DIR/icon.png"
    if [ -n "$CV_ICON_URL" ]; then
      TMP_ICON="$ICON_PATH.download"
      if curl -fL "$CV_ICON_URL" -o "$TMP_ICON"; then
        if verify_sha256 "$TMP_ICON" "$CV_ICON_DIGEST" "icon.png"; then
          mv "$TMP_ICON" "$ICON_PATH"
          echo "  [OK] Downloaded $ICON_PATH"
        else
          rm -f -- "$TMP_ICON"
        fi
      else
        rm -f -- "$TMP_ICON"
      fi
    fi
    LOCAL_BIN="$HOME/.local/bin"
    mkdir -p "$LOCAL_BIN"
    ln -sf "$CV_BIN" "$LOCAL_BIN/cloudvault"
    echo "  [OK] Linked $LOCAL_BIN/cloudvault -> $CV_BIN"
    case ":${PATH:-}:" in
      *":$LOCAL_BIN:"*) ;;
      *)
        echo "  [TIP] $LOCAL_BIN is not in PATH. Add it:"
        echo "        fish: fish_add_path ~/.local/bin"
        echo "        bash/zsh: export PATH=\"\$HOME/.local/bin:\$PATH\""
        ;;
    esac
    if is_safe_desktop_path "$CV_BIN" && { [ ! -f "$ICON_PATH" ] || is_safe_desktop_path "$ICON_PATH"; }; then
      APPS_DIR="${XDG_DATA_HOME:-$HOME/.local/share}/applications"
      mkdir -p "$APPS_DIR"
      EXEC_LINE="$CV_BIN"
      case "$EXEC_LINE" in
        *" "*) EXEC_LINE="\"$EXEC_LINE\"" ;;
      esac
      DESKTOP_FILE="$APPS_DIR/cloudvault-drive.desktop"
      {
        printf '[Desktop Entry]\n'
        printf 'Type=Application\n'
        printf 'Name=CloudVault Drive\n'
        printf 'Comment=Mount Telegram as a virtual drive\n'
        printf 'Exec=%s\n' "$EXEC_LINE"
        if [ -f "$ICON_PATH" ]; then
          printf 'Icon=%s\n' "$ICON_PATH"
        fi
        printf 'Terminal=false\n'
        printf 'Categories=Network;Utility;FileTransfer;\n'
        printf 'StartupWMClass=cloudvault-drive\n'
      } > "$DESKTOP_FILE"
      echo "  [OK] Created $DESKTOP_FILE"
      if need_cmd update-desktop-database; then
        update-desktop-database "$APPS_DIR" >/dev/null 2>&1 || true
      fi
    else
      echo "  [WARN] Skipped .desktop entry (install path contains unsupported characters such as % or newline)."
    fi
  fi
fi

echo ""
echo "================================================="
echo "  Binary: $CV_BIN ($SELECTED_VARIANT)"
echo "  Data  : $DATA_DIR (preserved)"
echo "  Run   : $CV_BIN"
if [ "$STOPPED_RUNNING" -eq 1 ]; then
  echo "  [NOTE] CloudVault Drive was stopped for update — please start it again."
fi
echo "  Next  : enter api_id/api_hash from https://my.telegram.org and sign in."
echo "================================================="
