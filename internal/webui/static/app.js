(() => {
  'use strict';

  const I18N = {
    ru: {
      tab_drive: 'Диск', tab_sync: 'Синхронизация', tab_settings: 'Настройки', tab_logs: 'Журнал',
      update_open: 'Открыть релиз', update_skip: 'Пропустить', update_copy: 'Скопировать команду обновления',
      update_copied: 'Команда обновления скопирована — вставьте её в терминал',
      update_copy_fail: 'Не удалось скопировать команду',
      addon_updates_note: 'Обновления управляются rustyfiles.',
      queued: 'в очереди',
      status_mounted: 'Смонтирован', status_connected: 'Подключён', status_connecting: 'Подключение...', status_offline: 'Не выполнен вход',
      login_title: 'Подключение к Telegram',
      login_sub: 'Лёгкий клиент на Go (gotd/td + rclone). Ключи и сессия хранятся зашифрованно локально.',
      key_heading: 'Ключ приложения Telegram (api_id / api_hash)',
      key_desc: 'Создайте приложение на my.telegram.org (API development tools) и вставьте значения ниже. api_hash шифруется через DPAPI / AES-256-GCM.',
      api_id: 'api_id', api_hash: 'api_hash', save_key: 'Проверить и сохранить', cancel: 'Отмена',
      reconnecting: 'Вход по сохранённой сессии...', no_net: 'Нет связи с Telegram, повтор через несколько секунд...',
      other_account: 'Войти в другой аккаунт', auth_qr: 'QR-код', auth_phone: 'Телефон',
      qr_loading: 'Загрузка QR-кода...', qr_hint: 'Telegram → Настройки → Устройства → Подключить устройство',
      phone_label: 'Номер телефона (с кодом страны)', send_code: 'Получить код', change_key: 'Изменить api_id / api_hash',
      code_label: 'Код подтверждения', sign_in: 'Войти', pw_2fa_label: 'Облачный пароль Telegram (2FA)',
      index_locked_title: 'Индекс в облаке зашифрован',
      index_locked_desc: 'Введите пароль шифрования, чтобы расшифровать дерево файлов и открыть диск.',
      unlock: 'Разблокировать', driver_missing_title: 'WinFsp не установлен',
      driver_missing_desc: 'Для работы без лимита 50 МБ на Windows нужен драйвер WinFsp.',
      install_winfsp: 'Установить WinFsp', mount: 'Подключить', open_drive: 'Открыть диск', unmount: 'Отключить',
      stat_files: 'Файлов', stat_dirs: 'Папок', stat_used: 'Занято', stat_mode: 'Режим',
      transfers_title: 'Активные передачи', backup_now: 'Сохранить индекс', no_transfers: 'Сейчас передач нет.',
      sync_title: 'Импорт чатов и расписание',
      sync_desc: 'Медиафайлы появляются в /Telegram/<Чат>/<Категория> ссылками — без копирования и удаления оригиналов.',
      check_remote: 'Проверить другие ПК', sync_now: 'Синхронизировать',
      sync_auto: 'Автоматическая синхронизация', sync_mode_interval: 'По интервалу (мин)', sync_mode_schedule: 'Ежедневно в указанное время',
      sort_saved_channels: 'Раскладывать «Избранное» по каналам-категориям во вкладке CloudVault (серверная пересылка, оригиналы сохраняются — пересланные файлы не шифруются)',
      load_dialogs: 'Загрузить список чатов', save_sync: 'Сохранить расписание и чаты',
      folders_title: 'Папки = Приватные каналы',
      folders_desc: 'Каждая папка верхнего уровня (кроме /Telegram) связана с приватным каналом. При удалении папки канал сохраняется.',
      appear_title: 'Оформление',
      appear_desc: 'Совместимо с look.json (rustyfiles) и локальными папками тем theme.toml.',
      appear_theme: 'Тема', appear_material: 'Материал окна', appear_lang: 'Язык',
      appear_open_dir: 'Открыть папку тем',
      theme_auto: 'Авто (следовать rustyfiles)', theme_system: 'Системная', theme_light: 'Светлая',
      theme_dark: 'Тёмная', theme_black: 'Чёрная (AMOLED)',
      mat_auto: 'Авто', mat_solid: 'Сплошной (Solid)', lang_auto: 'Авто',
      vault_title: 'Шифрование (Chunked AES-256-GCM + индекс)',
      vault_desc: 'Шифруются файлы блоками по 1 МБ с проверкой целостности GCM и весь индекс имён файлов в канале.',
      vault_enable: 'Включить шифрование', vault_disable: 'Выключить для новых загрузок', vault_change: 'Сменить пароль',
      meta_backup_title: 'Резервная копия метаданных Vault и индекса',
      meta_backup_desc: 'Экспортирует дерево файлов и параметры Vault. Если шифрование включено, файл сохраняется в зашифрованном конверте AES-256-GCM (без открытых имён) — без пароля его невозможно расшифровать.',
      meta_export: 'Экспортировать метаданные', meta_import: 'Импортировать из файла',
      meta_import_unlock: 'Расшифровать и импортировать',
      preflight_title: 'Проверка готовности (чего не хватает)', preflight_refresh: 'Перепроверить',
      preflight_download: 'Скачать', rclone_missing_title: 'rclone не найден',
      rclone_missing_desc: 'Установите rclone в PATH или папку deps/ рядом с приложением, чтобы монтировать виртуальный диск.',
      storage_opts: 'Диск, кэш и автозапуск', opt_automount: 'Подключать диск при входе',
      opt_autostart: 'Запускать вместе с ОС', opt_thumbs: 'Прогрев миниатюр (native COM)',
      opt_tg_folder: 'Папка чатов «CloudVault» в Telegram',
      opt_archive_ch: 'Убирать каналы диска в архив (не засорять «Все чаты»)',
      opt_upload_mode: 'Режим загрузки', mode_direct: 'Прямой поток (без кэша на C:)', mode_cache: 'С дисковым кэшем (rclone full)',
      opt_cache_gb: 'Лимит кэша rclone (ГБ)', opt_preview_mb: 'Кэш превью (МБ, 0 = выкл)',
      opt_cache_dir: 'Папка кэша (пусто = по умолчанию)', save: 'Сохранить',
      clear_previews: 'Очистить кэш превью', open_data: 'Открыть папку данных',
      account_title: 'Аккаунт и обновления', check_update: 'Проверить обновления', logout: 'Выйти из аккаунта',
      quit_app: 'Выход', quitting: 'Завершение работы...',
      logs_title: 'Журнал событий',
    },
    en: {
      tab_drive: 'Drive', tab_sync: 'Sync', tab_settings: 'Settings', tab_logs: 'Logs',
      update_open: 'Open release', update_skip: 'Skip', update_copy: 'Copy update command',
      update_copied: 'Update command copied — paste it into your terminal',
      update_copy_fail: 'Could not copy command',
      addon_updates_note: 'Updates are managed by rustyfiles.',
      queued: 'queued',
      status_mounted: 'Mounted', status_connected: 'Connected', status_connecting: 'Connecting...', status_offline: 'Not signed in',
      login_title: 'Connect to Telegram',
      login_sub: 'Lightweight Go client (gotd/td + rclone). Keys and session are encrypted locally.',
      key_heading: 'Telegram App Key (api_id / api_hash)',
      key_desc: 'Create an app at my.telegram.org (API development tools) and paste below. api_hash is encrypted via DPAPI / AES-256-GCM.',
      api_id: 'api_id', api_hash: 'api_hash', save_key: 'Validate & Save', cancel: 'Cancel',
      reconnecting: 'Signing in with saved session...', no_net: 'No connection to Telegram, retrying...',
      other_account: 'Sign in with another account', auth_qr: 'QR Code', auth_phone: 'Phone',
      qr_loading: 'Loading QR code...', qr_hint: 'Telegram → Settings → Devices → Link Desktop Device',
      phone_label: 'Phone number (with country code)', send_code: 'Send code', change_key: 'Change api_id / api_hash',
      code_label: 'Verification code', sign_in: 'Sign in', pw_2fa_label: 'Two-step verification password (2FA)',
      index_locked_title: 'Remote index is encrypted',
      index_locked_desc: 'Enter your encryption password to decrypt the file tree and mount the drive.',
      unlock: 'Unlock', driver_missing_title: 'WinFsp is not installed',
      driver_missing_desc: 'WinFsp is required on Windows to lift the 50 MB WebDAV file limit.',
      install_winfsp: 'Install WinFsp', mount: 'Mount', open_drive: 'Open drive', unmount: 'Unmount',
      stat_files: 'Files', stat_dirs: 'Folders', stat_used: 'Used', stat_mode: 'Mode',
      transfers_title: 'Active Transfers', backup_now: 'Back up index', no_transfers: 'No transfers right now.',
      sync_title: 'Chat Import & Schedule',
      sync_desc: 'Media appears under /Telegram/<Chat>/<Category> by reference without copying or deleting originals.',
      check_remote: 'Check other PCs', sync_now: 'Sync now',
      sync_auto: 'Automatic sync', sync_mode_interval: 'Every N minutes', sync_mode_schedule: 'Daily at time',
      sort_saved_channels: 'Sort Saved Messages into category channels in CloudVault tab (server-side forward, originals kept — forwarded files are not encrypted)',
      load_dialogs: 'Load conversations', save_sync: 'Save schedule & chats',
      folders_title: 'Folders = Private Channels',
      folders_desc: 'Each top-level folder (except /Telegram) maps to a private channel. Deleting a folder preserves the channel.',
      appear_title: 'Appearance',
      appear_desc: 'Compatible with rustyfiles look.json and local theme.toml folders.',
      appear_theme: 'Theme', appear_material: 'Window material', appear_lang: 'Language',
      appear_open_dir: 'Open themes folder',
      theme_auto: 'Auto (follow rustyfiles)', theme_system: 'System', theme_light: 'Light',
      theme_dark: 'Dark', theme_black: 'Black (AMOLED)',
      mat_auto: 'Auto', mat_solid: 'Solid', lang_auto: 'Auto',
      vault_title: 'Encryption (Chunked AES-256-GCM + Index)',
      vault_desc: 'Encrypts both file chunks (1 MiB AEAD frames) and the entire filename index inside Telegram.',
      vault_enable: 'Enable encryption', vault_disable: 'Turn off for new uploads', vault_change: 'Change password',
      meta_backup_title: 'Vault & Index Metadata Backup',
      meta_backup_desc: 'Exports the file tree and Vault parameters. When encryption is enabled, it saves an AES-256-GCM encrypted envelope (no plaintext names) — it cannot be decrypted without your password.',
      meta_export: 'Export metadata', meta_import: 'Import from file',
      meta_import_unlock: 'Decrypt & import',
      preflight_title: 'First-Run Checklist (What Is Missing)', preflight_refresh: 'Re-check',
      preflight_download: 'Download', rclone_missing_title: 'rclone not found',
      rclone_missing_desc: 'Install rclone on PATH or in the deps/ folder next to the app to mount the virtual drive.',
      storage_opts: 'Drive, Cache & Startup', opt_automount: 'Auto-mount on sign-in',
      opt_autostart: 'Launch at OS login', opt_thumbs: 'Thumbnail warm-up (native COM)',
      opt_tg_folder: 'Dedicated "CloudVault" chat folder in Telegram',
      opt_archive_ch: 'Archive drive channels (keep "All Chats" clean)',
      opt_upload_mode: 'Upload mode', mode_direct: 'Direct stream (no C: cache)', mode_cache: 'Disk cache (rclone full)',
      opt_cache_gb: 'rclone cache limit (GB)', opt_preview_mb: 'Preview cache (MB, 0 = off)',
      opt_cache_dir: 'Cache folder (empty = default)', save: 'Save',
      clear_previews: 'Clear preview cache', open_data: 'Open data folder',
      account_title: 'Account & Updates', check_update: 'Check updates', logout: 'Sign out',
      quit_app: 'Quit', quitting: 'Shutting down...',
      logs_title: 'Event Log',
    },
  };

  const HEX_RE = /^#[0-9a-fA-F]{6}([0-9a-fA-F]{2})?$/;
  const FONT_RE = /^[\p{L}\p{N} _-]{1,64}$/u;
  const COLOR_VAR_MAP = {
    window: '--rf-window',
    sidebar: '--rf-sidebar',
    content: '--rf-content',
    card: '--rf-card',
    text: '--rf-text',
    text_secondary: '--rf-text-secondary',
    text_tertiary: '--rf-text-tertiary',
    border: '--rf-border',
    divider: '--rf-divider',
    accent: '--rf-accent',
    accent_text: '--rf-accent-text',
    hover: '--rf-hover',
    pressed: '--rf-pressed',
    selection: '--rf-selection',
    danger: '--rf-danger',
  };

  const $ = (id) => document.getElementById(id);
  let state = null;
  let lang = 'ru';
  let activeTab = 'drive';
  let authMode = 'qr';
  let editingKey = false;
  let qrRequested = false;
  let loadedDialogs = [];
  let loadedThemes = [];
  let settingsDirty = false;
  let syncDirty = false;
  let pendingBackupEnvelope = '';
  const transferSamples = new Map();

  const fmtBytes = (b) => {
    if (!b) return '0 B';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    const i = Math.min(Math.floor(Math.log(b) / Math.log(1024)), units.length - 1);
    return (b / Math.pow(1024, i)).toFixed(i ? 1 : 0) + ' ' + units[i];
  };

  const fmtSpeed = (bps) => {
    if (!bps || bps <= 0) return '';
    if (bps >= 1024 * 1024) return (bps / (1024 * 1024)).toFixed(1) + ' MB/s';
    if (bps >= 1024) return Math.round(bps / 1024) + ' KB/s';
    return Math.round(bps) + ' B/s';
  };

  const fmtETA = (sec) => {
    if (!Number.isFinite(sec) || sec <= 0) return '';
    const s = Math.round(sec);
    if (s < 60) return lang === 'ru' ? `~${s}с` : `ETA ${s}s`;
    const m = Math.floor(s / 60);
    const rs = s % 60;
    if (m < 60) return lang === 'ru' ? `~${m}м ${rs}с` : `ETA ${m}m ${rs}s`;
    const h = Math.floor(m / 60);
    const rm = m % 60;
    return lang === 'ru' ? `~${h}ч ${rm}м` : `ETA ${h}h ${rm}m`;
  };

  const t = (k) => (I18N[lang] && I18N[lang][k]) || I18N.en[k] || k;

  function applyI18n() {
    document.documentElement.lang = lang;
    for (const el of document.querySelectorAll('[data-i18n]')) {
      el.textContent = t(el.dataset.i18n);
    }
    populateThemeOptions(state && state.appearance ? state.appearance.themeSetting : 'auto');
  }

  function parseHexRGB(hex) {
    if (typeof hex !== 'string' || !HEX_RE.test(hex)) return null;
    const h = hex.slice(1);
    return [
      parseInt(h.slice(0, 2), 16),
      parseInt(h.slice(2, 4), 16),
      parseInt(h.slice(4, 6), 16),
    ];
  }

  function rgbaFromHex(hex, fallbackRgb, alpha) {
    const rgb = parseHexRGB(hex) || fallbackRgb;
    const a = Math.max(0, Math.min(1, alpha));
    return `rgba(${rgb[0]}, ${rgb[1]}, ${rgb[2]}, ${a.toFixed(3)})`;
  }

  const isDesktop = Boolean(window.__cvDesktop);
  function postWin(cmd) {
    if (!isDesktop) return;
    const allowed = ['win:minimize', 'win:maximize', 'win:close', 'win:drag', 'win:resize-n', 'win:resize-nw', 'win:resize-ne'];
    if (!allowed.includes(cmd)) return;
    if (window.chrome && window.chrome.webview && window.chrome.webview.postMessage) {
      window.chrome.webview.postMessage(cmd);
    }
  }

  window.__cvSetWindowState = (info) => {
    if (!isDesktop || !info || typeof info !== 'object') return;
    const root = document.documentElement;
    if (typeof info.active === 'boolean') {
      root.dataset.active = info.active ? 'true' : 'false';
    }
    if (typeof info.maximized === 'boolean') {
      root.dataset.maximized = info.maximized ? 'true' : 'false';
      const icoMax = $('icoMax');
      const icoRestore = $('icoRestore');
      if (icoMax && icoRestore) {
        icoMax.classList.toggle('hidden', info.maximized);
        icoRestore.classList.toggle('hidden', !info.maximized);
      }
    }
  };

  function setupDesktopChrome() {
    if (!isDesktop) return;
    document.documentElement.dataset.desktop = 'true';
    document.documentElement.dataset.active = 'true';
    const tb = $('titlebar');
    if (tb) tb.classList.remove('hidden');
    const minBtn = $('btnWinMin');
    const maxBtn = $('btnWinMax');
    const closeBtn = $('btnWinClose');
    const drag = $('titlebarDrag');
    const rN = $('resizeTop');
    const rNW = $('resizeTopLeft');
    const rNE = $('resizeTopRight');
    if (minBtn) minBtn.addEventListener('click', () => postWin('win:minimize'));
    if (maxBtn) maxBtn.addEventListener('click', () => postWin('win:maximize'));
    if (closeBtn) closeBtn.addEventListener('click', () => postWin('win:close'));
    if (drag) {
      drag.addEventListener('mousedown', (e) => {
        if (e.button === 0 && e.detail === 1) postWin('win:drag');
      });
      drag.addEventListener('dblclick', (e) => {
        if (e.button === 0) postWin('win:maximize');
      });
    }
    if (rN) rN.addEventListener('mousedown', (e) => { if (e.button === 0) postWin('win:resize-n'); });
    if (rNW) rNW.addEventListener('mousedown', (e) => { if (e.button === 0) postWin('win:resize-nw'); });
    if (rNE) rNE.addEventListener('mousedown', (e) => { if (e.button === 0) postWin('win:resize-ne'); });
  }

  function applySurfaceTokens(ap) {
    const root = document.documentElement;
    const isLight = ap.theme === 'light';
    const effective = (isDesktop && ap.effectiveBackdrop) ? ap.effectiveBackdrop : 'solid';
    root.dataset.backdrop = effective;

    if (!isDesktop || effective === 'solid') {
      root.style.setProperty('--rf-titlebar-bg', 'var(--rf-sidebar)');
      root.style.setProperty('--rf-sidebar-bg', 'var(--rf-sidebar)');
      root.style.setProperty('--rf-workspace-bg', 'var(--rf-content)');
      root.style.setProperty('--rf-card-bg', 'var(--rf-card)');
      root.style.setProperty('--rf-card-hover-border', 'var(--rf-border)');
      root.style.setProperty('--rf-ctrl-bg', 'var(--rf-content)');
      return;
    }

    const c = ap.colors || {};
    const fbSide = isLight ? [234, 234, 234] : [25, 25, 25];
    const fbContent = isLight ? [250, 250, 250] : [20, 20, 20];
    const fbCard = isLight ? [255, 255, 255] : [37, 37, 37];
    const isGlass = ap.material === 'glass';

    const sideAlpha = isGlass
      ? (typeof ap.glassWindowAlpha === 'number' ? Math.max(isLight ? 0.25 : 0.22, ap.glassWindowAlpha) : (isLight ? 0.28 : 0.26))
      : (isLight ? 0.42 : 0.34);
    const workAlpha = isGlass
      ? (typeof ap.glassContentAlpha === 'number' ? Math.max(isLight ? 0.35 : 0.32, ap.glassContentAlpha) : (isLight ? 0.42 : 0.38))
      : (isLight ? 0.60 : 0.50);
    const cardAlpha = isGlass
      ? (isLight ? 0.72 : 0.64)
      : (isLight ? 0.78 : 0.68);
    const ctrlAlpha = isLight ? 0.68 : 0.54;

    root.style.setProperty('--rf-titlebar-bg', rgbaFromHex(c.sidebar || c.window, fbSide, sideAlpha));
    root.style.setProperty('--rf-sidebar-bg', rgbaFromHex(c.sidebar || c.window, fbSide, sideAlpha));
    root.style.setProperty('--rf-workspace-bg', rgbaFromHex(c.content || c.window, fbContent, workAlpha));
    root.style.setProperty('--rf-card-bg', rgbaFromHex(c.card, fbCard, cardAlpha));
    root.style.setProperty('--rf-card-hover-border', isLight ? 'rgba(0, 0, 0, 0.16)' : 'rgba(255, 255, 255, 0.18)');
    root.style.setProperty('--rf-ctrl-bg', rgbaFromHex(c.content || c.window, fbContent, ctrlAlpha));
  }

  function applyAppearance(ap) {
    if (!ap || typeof ap !== 'object') return;
    const root = document.documentElement;
    if (ap.theme === 'light' || ap.theme === 'dark' || ap.theme === 'black') {
      root.dataset.theme = ap.theme;
    }
    const colors = ap.colors || {};
    for (const [key, cssVar] of Object.entries(COLOR_VAR_MAP)) {
      const val = colors[key];
      if (typeof val === 'string' && HEX_RE.test(val)) {
        root.style.setProperty(cssVar, val);
      }
    }
    applySurfaceTokens(ap);
    if (typeof ap.font === 'string' && FONT_RE.test(ap.font)) {
      root.style.setProperty('--rf-font', JSON.stringify(ap.font));
    }
    if (typeof ap.textPercent === 'number' && Number.isFinite(ap.textPercent)) {
      const pct = Math.min(125, Math.max(75, ap.textPercent));
      root.style.setProperty('--rf-text-scale', String(pct / 100));
    }
    if (ap.language && ap.language !== lang && (ap.language === 'ru' || ap.language === 'en')) {
      lang = ap.language;
      applyI18n();
    }
    $('appearSource').textContent = ap.source || '—';
    const matLabel = ap.material === 'glass'
      ? `glass → ${ap.effectiveBackdrop}`
      : (ap.effectiveBackdrop || ap.material || 'solid');
    $('appearMeta').textContent = `${ap.font || 'System'} · ${ap.textPercent || 100}% · ${matLabel}`;
    populateThemeOptions(ap.themeSetting || 'auto');
    if (document.activeElement !== $('selMaterial')) {
      $('selMaterial').value = ap.materialSetting || 'auto';
    }
    if (document.activeElement !== $('selLang')) {
      $('selLang').value = ap.languageSetting || 'auto';
    }
  }

  function populateThemeOptions(selected) {
    const sel = $('selTheme');
    if (!sel) return;
    const opts = [
      { value: 'auto', label: t('theme_auto') },
      { value: 'system', label: t('theme_system') },
      { value: 'light', label: t('theme_light') },
      { value: 'dark', label: t('theme_dark') },
      { value: 'black', label: t('theme_black') },
    ];
    for (const th of loadedThemes) {
      if (th.source === 'builtin' && th.id === 'black') continue;
      if (th.source === 'builtin' && (th.id === 'default-dark' || th.id === 'default-light')) {
        opts.push({ value: th.id, label: th.name });
      } else if (th.source === 'builtin') {
        opts.push({ value: th.id, label: th.name });
      } else {
        opts.push({ value: th.id, label: `${th.name} (theme.toml)` });
      }
    }
    const key = opts.map((o) => `${o.value}=${o.label}`).join('|');
    if (sel.dataset.k !== key) {
      sel.textContent = '';
      for (const o of opts) {
        const el = document.createElement('option');
        el.value = o.value;
        el.textContent = o.label;
        sel.appendChild(el);
      }
      sel.dataset.k = key;
    }
    if (document.activeElement !== sel && selected) {
      sel.value = selected;
    }
  }

  async function refreshThemes() {
    try {
      const r = await fetch('/api/themes');
      const j = await r.json();
      if (Array.isArray(j)) {
        loadedThemes = j;
        populateThemeOptions(state && state.appearance ? state.appearance.themeSetting : 'auto');
      }
    } catch (_) {}
  }

  let toastTimer;
  function toast(msg, isErr) {
    const el = $('toast');
    el.textContent = msg;
    el.className = 'toast' + (isErr ? ' err' : '');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => el.classList.add('hidden'), isErr ? 6500 : 3500);
  }

  async function post(url, body) {
    try {
      const r = await fetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: body ? JSON.stringify(body) : '{}',
      });
      const j = await r.json();
      if (!j.ok) {
        toast(j.error || 'Error', true);
        return { ok: false, error: j.error };
      }
      return j;
    } catch (e) {
      toast(e.message, true);
      return { ok: false, error: e.message };
    }
  }

  function showTab(tab) {
    activeTab = tab;
    for (const b of document.querySelectorAll('.nav-btn')) {
      b.classList.toggle('active', b.dataset.tab === tab);
    }
    $('viewDrive').classList.toggle('hidden', tab !== 'drive');
    $('viewSync').classList.toggle('hidden', tab !== 'sync');
    $('viewSettings').classList.toggle('hidden', tab !== 'settings');
    $('viewLogs').classList.toggle('hidden', tab !== 'logs');
  }

  function render(s) {
    state = s;
    if (s.appearance) {
      applyAppearance(s.appearance);
    } else if (s.language && s.language !== lang) {
      lang = s.language;
      applyI18n();
    }
    $('appMeta').textContent = `v${s.version} · ${s.os}`;
    const loggedIn = s.status === 'connected' || s.status === 'mounted';

    $('mainNav').classList.toggle('hidden', !loggedIn);
    $('userBadge').textContent = s.user ? (s.user.name || s.user.phone || s.user.username) : '';

    const sDot = $('sidebarDot');
    const sLbl = $('sidebarStatus');
    if (s.mounted) {
      sDot.className = 'status-dot mounted';
      sLbl.textContent = t('status_mounted');
    } else if (loggedIn) {
      sDot.className = 'status-dot connected';
      sLbl.textContent = t('status_connected');
    } else if (s.status === 'reconnecting') {
      sDot.className = 'status-dot';
      sLbl.textContent = t('status_connecting');
    } else {
      sDot.className = 'status-dot';
      sLbl.textContent = t('status_offline');
    }

    // Update banner (always suppressed in rustyfiles add-on mode)
    const isAddon = !!s.addonMode;
    $('btnQuit').classList.toggle('hidden', !!s.hasTray);
    $('btnCheckUpdate').classList.toggle('hidden', isAddon);
    $('addonUpdateNote').classList.toggle('hidden', !isAddon);
    const hasUpd = !isAddon && s.update && s.update.available;
    $('updateBanner').classList.toggle('hidden', !hasUpd);
    if (hasUpd) {
      $('updateText').textContent = lang === 'ru'
        ? `Доступна новая версия CloudVault Drive v${s.update.version} (текущая v${s.update.current})`
        : `New release available: CloudVault Drive v${s.update.version} (current v${s.update.current})`;
      $('btnUpdateCopy').classList.toggle('hidden', !s.update.command);
    }

    if (!loggedIn) {
      $('viewLogin').classList.remove('hidden');
      $('viewDrive').classList.add('hidden');
      $('viewSync').classList.add('hidden');
      $('viewSettings').classList.add('hidden');
      $('viewLogs').classList.add('hidden');

      const showKeyForm = !s.hasApi || editingKey;
      $('stepApiKey').classList.toggle('hidden', !showKeyForm);
      $('btnCancelKey').classList.toggle('hidden', !editingKey || !s.hasApi);
      $('stepReconnecting').classList.toggle('hidden', showKeyForm || s.status !== 'reconnecting');
      $('reconnText').textContent = s.noNetwork ? t('no_net') : t('reconnecting');

      const showAuth = !showKeyForm && (s.status === 'disconnected' || s.status === 'waiting-qr');
      $('stepAuth').classList.toggle('hidden', !showAuth);
      $('authQR').classList.toggle('hidden', authMode !== 'qr');
      $('authPhone').classList.toggle('hidden', authMode !== 'phone');
      $('stepCode').classList.toggle('hidden', s.status !== 'waiting-code');
      $('stepPassword').classList.toggle('hidden', s.status !== 'waiting-password');

      if (s.qrDataUrl) {
        $('qrImg').src = s.qrDataUrl;
        $('qrImg').classList.remove('hidden');
        $('qrLoading').classList.add('hidden');
      } else {
        $('qrImg').classList.add('hidden');
        $('qrLoading').classList.remove('hidden');
      }
      if (showAuth && authMode === 'qr' && s.status === 'disconnected' && !qrRequested) {
        qrRequested = true;
        post('/api/auth/qr/start');
      }
      if (s.status === 'waiting-qr') qrRequested = true;
      renderPreflight(s.preflight || [], s.os);
      return;
    }

    qrRequested = false;
    $('viewLogin').classList.add('hidden');
    showTab(activeTab);

    $('unlockIndexCard').classList.toggle('hidden', !s.needsIndexUnlock);
    $('rcloneWarn').classList.toggle('hidden', s.rcloneOk);
    $('driverWarn').classList.toggle('hidden', s.os !== 'windows' || s.driverOk);

    const m = s.mounted;
    $('mountDot').className = 'status-dot ' + (m ? 'mounted' : 'connected');
    $('driveTitle').textContent = m ? (s.os === 'windows' ? `CloudVault (${m.target}:)` : m.target) : 'CloudVault Drive';
    $('driveSub').textContent = m
      ? (lang === 'ru' ? 'Смонтирован — открывайте файлы в проводнике' : 'Mounted — browse files normally')
      : (lang === 'ru' ? 'Готов к подключению' : 'Ready to mount');
    $('driveUsage').textContent = `${fmtBytes(s.stats.bytes)} · ${s.channelTitle || '—'}`;
    $('btnMount').classList.toggle('hidden', !!m);
    $('btnOpenDrive').classList.toggle('hidden', !m);
    $('btnUnmount').classList.toggle('hidden', !m);

    if (s.os === 'windows') {
      $('selLetter').classList.remove('hidden');
      $('inMountPoint').classList.add('hidden');
      const letters = [...new Set([...(m ? [m.target] : []), ...(s.freeLetters || [])])].sort();
      const key = letters.join(',');
      if ($('selLetter').dataset.k !== key) {
        $('selLetter').textContent = '';
        for (const L of letters) {
          const opt = document.createElement('option');
          opt.value = L;
          opt.textContent = L + ':';
          $('selLetter').appendChild(opt);
        }
        $('selLetter').dataset.k = key;
      }
      $('selLetter').disabled = !!m;
      const curL = m ? m.target : (s.letter || letters[letters.length - 1]);
      if (letters.includes(curL)) $('selLetter').value = curL;
    } else {
      $('selLetter').classList.add('hidden');
      $('inMountPoint').classList.remove('hidden');
      if (document.activeElement !== $('inMountPoint')) $('inMountPoint').value = m ? m.target : (s.mountPoint || '');
    }

    $('statFiles').textContent = String(s.stats.files || 0);
    $('statDirs').textContent = String(s.stats.dirs || 0);
    $('statBytes').textContent = fmtBytes(s.stats.bytes || 0);
    $('statMode').textContent = m ? (m.mode === 'rclone' ? (s.uploadMode === 'cache' ? 'Cache' : 'Direct') : 'WebDAV') : '—';

    renderTransfers(s.transfers || []);
    renderFolders(s.sync.folders || []);

    if (s.sync.progress) {
      $('syncProgress').classList.remove('hidden');
      $('syncProgress').textContent = `${s.sync.progress.chat}: +${s.sync.progress.added} (${s.sync.progress.seen})`;
    } else {
      $('syncProgress').classList.add('hidden');
    }
    if (!syncDirty) {
      $('chkSyncAuto').checked = !!s.sync.auto;
      $('selSyncMode').value = s.sync.mode || 'interval';
      $('inSyncInterval').value = s.sync.intervalMin || 15;
      $('inSyncTime').value = s.sync.time || '03:00';
      $('chkSortSaved').checked = !!s.sync.sortSavedChannels;
    }

    // Vault UI
    const v = s.vault;
    $('vaultStatus').textContent = v.enabled
      ? (lang === 'ru' ? 'Включено (AEAD + шифрованный индекс)' : 'Enabled (AEAD + encrypted index)')
      : v.needsPassword
        ? (lang === 'ru' ? 'Требуется пароль' : 'Password required')
        : v.exists
          ? (lang === 'ru' ? 'Выключено для новых (старые читаются)' : 'Off for new uploads (existing readable)')
          : (lang === 'ru' ? 'Выключено' : 'Disabled');
    $('vaultEnableBox').classList.toggle('hidden', v.enabled || v.needsPassword);
    $('vaultActiveBox').classList.toggle('hidden', !v.enabled);
    $('vaultUnlockBox').classList.toggle('hidden', !v.needsPassword);
    $('vaultChangeBox').classList.toggle('hidden', !v.unlocked || !v.exists);
    $('btnExportBackup').disabled = !!v.needsPassword;

    $('wrapAutoStart').classList.toggle('hidden', s.autoStartSupported === false);
    if (!settingsDirty) {
      $('chkAutoMount').checked = !!s.autoMount;
      $('chkAutoStart').checked = !!s.autoStart;
      $('chkThumbs').checked = !!s.thumbsEnabled;
      $('chkTgFolder').checked = s.telegramFolder !== false;
      $('chkArchiveCh').checked = s.archiveChannels !== false;
      $('selUploadMode').value = s.uploadMode || 'direct';
      $('inCacheGB').value = s.cacheSizeGB || 10;
      $('inPreviewMB').value = s.previewCacheMB ?? 1024;
      $('inCacheDir').value = s.cacheDir || '';
    }
    $('previewInfo').textContent = lang === 'ru'
      ? `Кэш превью: ${fmtBytes(s.previews.bytes)} / ${fmtBytes(s.previews.limit)} (${s.previews.files} блоков)`
      : `Preview cache: ${fmtBytes(s.previews.bytes)} / ${fmtBytes(s.previews.limit)} (${s.previews.files} blocks)`;
    $('thumbsInfo').textContent = lang === 'ru'
      ? `Миниатюры: ${s.thumbnails.done} / ${s.thumbnails.total}${s.thumbnails.running ? ' (прогрев...)' : ''}`
      : `Thumbnails: ${s.thumbnails.done} / ${s.thumbnails.total}${s.thumbnails.running ? ' (warming...)' : ''}`;
    $('apiKeyInfo').textContent = `api_id: ${s.apiKey.apiId || '—'} (${s.apiKey.source})`;

    $('logView').textContent = (s.log || []).join('\n');
  }

  function preflightCopy(item, osName) {
    const ru = lang === 'ru';
    switch (item.id) {
      case 'rclone':
        return {
          title: 'rclone',
          desc: item.ok
            ? (ru ? 'Найден — готов к монтированию' : 'Found — ready to mount')
            : (ru ? 'Нужен для монтирования диска (в PATH или deps/)' : 'Required to mount the drive (PATH or deps/)'),
          btn: ru ? 'Скачать' : 'Download',
          target: 'rclone',
        };
      case 'driver':
        if (osName === 'windows') {
          return {
            title: 'WinFsp',
            desc: item.ok
              ? (ru ? 'Установлен — без лимита 50 МБ' : 'Installed — no 50 MB limit')
              : (ru ? 'Нужен для файлов крупнее 50 МБ на Windows' : 'Required for files over 50 MB on Windows'),
            btn: ru ? 'Установить' : 'Install',
            action: 'install-winfsp',
          };
        }
        return {
          title: osName === 'darwin' ? 'macFUSE' : 'FUSE3',
          desc: item.ok
            ? (ru ? 'Драйвер ФС найден' : 'FUSE driver available')
            : (ru ? 'Установите драйвер FUSE для монтирования' : 'Install FUSE driver to mount'),
          btn: ru ? 'Подробнее' : 'Details',
          target: 'fuse',
        };
      case 'webview2':
        return {
          title: 'WebView2 Runtime',
          desc: item.ok
            ? (ru ? 'Доступно нативное окно приложения' : 'Native desktop window available')
            : (ru ? 'Необязательно: без него откроется браузер' : 'Optional: browser fallback is used without it'),
          btn: ru ? 'Скачать' : 'Download',
          target: 'webview2',
        };
      default:
        return {
          title: 'Telegram api_id / api_hash',
          desc: item.ok
            ? (ru ? 'Ключ настроен' : 'App key configured')
            : (ru ? 'Получите на my.telegram.org и введите выше' : 'Get it at my.telegram.org and enter it above'),
          btn: ru ? 'Открыть' : 'Open',
          target: 'telegram',
        };
    }
  }

  function renderPreflight(items, osName) {
    const card = $('preflightLoginCard');
    const list = $('preflightLoginList');
    if (!items.length || items.every((i) => i.ok)) {
      card.classList.add('hidden');
      return;
    }
    card.classList.remove('hidden');
    list.textContent = '';
    for (const item of items) {
      const info = preflightCopy(item, osName);
      const row = document.createElement('div');
      row.className = 'preflight-row';
      const left = document.createElement('div');
      left.className = 'preflight-left';
      const badge = document.createElement('div');
      badge.className = 'pf-badge ' + (item.ok ? 'ok' : (item.required ? 'miss' : 'opt'));
      badge.textContent = item.ok ? '✓' : (item.required ? '!' : 'i');
      const txt = document.createElement('div');
      const title = document.createElement('div');
      title.textContent = info.title;
      const desc = document.createElement('div');
      desc.className = 'muted small';
      desc.textContent = info.desc;
      txt.append(title, desc);
      left.append(badge, txt);
      row.appendChild(left);
      if (!item.ok) {
        const btn = document.createElement('button');
        btn.className = 'btn ghost sm';
        btn.type = 'button';
        btn.textContent = info.btn;
        btn.addEventListener('click', async () => {
          if (info.action === 'install-winfsp') {
            const r = await post('/api/install-winfsp');
            if (!r.ok) post('/api/preflight/open', { target: 'winfsp' });
          } else {
            post('/api/preflight/open', { target: info.target });
          }
        });
        row.appendChild(btn);
      }
      list.appendChild(row);
    }
  }

  function renderTransfers(list) {
    const box = $('transfersList');
    box.textContent = '';
    const alive = new Set(list.map((tr) => tr.id));
    for (const id of transferSamples.keys()) {
      if (!alive.has(id)) transferSamples.delete(id);
    }
    if (!list.length) {
      box.className = 'list-empty muted small';
      box.textContent = t('no_transfers');
      return;
    }
    box.className = '';
    const now = Date.now();
    for (const tr of list) {
      const item = document.createElement('div');
      item.className = 'transfer-item';
      const top = document.createElement('div');
      top.className = 'transfer-top';
      const title = document.createElement('span');
      const arrow = tr.type === 'upload' ? '↑ ' : '↓ ';
      title.textContent = arrow + tr.name;
      const right = document.createElement('div');
      right.className = 'btn-row';
      const stat = document.createElement('span');
      stat.className = 'muted small';

      let bps = 0;
      if (tr.started > 0 && tr.done > 0) {
        const prev = transferSamples.get(tr.id);
        if (prev && now - prev.at >= 400 && tr.done >= prev.done) {
          const inst = (tr.done - prev.done) / ((now - prev.at) / 1000);
          bps = prev.bps > 0 ? prev.bps * 0.65 + inst * 0.35 : inst;
          transferSamples.set(tr.id, { at: now, done: tr.done, bps });
        } else if (prev && prev.bps > 0) {
          bps = prev.bps;
        } else {
          const elapsed = (now - tr.started) / 1000;
          if (elapsed >= 0.4) {
            bps = tr.done / elapsed;
            transferSamples.set(tr.id, { at: now, done: tr.done, bps });
          }
        }
      }
      const parts = [tr.total ? `${fmtBytes(tr.done)} / ${fmtBytes(tr.total)}` : fmtBytes(tr.done)];
      if (tr.id && tr.id.startsWith('rc:') && !tr.done) {
        parts.push(t('queued'));
      } else if (bps > 0) {
        parts.push(fmtSpeed(bps));
        if (tr.total > tr.done) {
          const eta = fmtETA((tr.total - tr.done) / bps);
          if (eta) parts.push(eta);
        }
      }
      stat.textContent = parts.join(' · ');
      right.appendChild(stat);
      if (tr.cancelable) {
        const cbtn = document.createElement('button');
        cbtn.className = 'btn danger sm';
        cbtn.type = 'button';
        cbtn.textContent = lang === 'ru' ? 'Отменить' : 'Cancel';
        cbtn.addEventListener('click', () => post('/api/transfer/cancel', { id: tr.id }));
        right.appendChild(cbtn);
      }
      top.append(title, right);
      const prog = document.createElement('div');
      prog.className = 'progress';
      const bar = document.createElement('div');
      bar.className = 'progress-bar';
      bar.style.width = (tr.total ? Math.min(100, (tr.done / tr.total) * 100) : 10) + '%';
      prog.appendChild(bar);
      item.append(top, prog);
      box.appendChild(item);
    }
  }

  function renderFolders(list) {
    const box = $('foldersList');
    box.textContent = '';
    if (!list.length) {
      const p = document.createElement('p');
      p.className = 'muted small';
      p.textContent = lang === 'ru' ? 'Пока нет привязанных папок-каналов.' : 'No linked folder channels yet.';
      box.appendChild(p);
      return;
    }
    for (const f of list) {
      const row = document.createElement('div');
      row.className = 'dialog-row';
      const left = document.createElement('div');
      const name = document.createElement('div');
      name.textContent = `${f.path} (${f.files})`;
      const meta = document.createElement('div');
      meta.className = 'muted small';
      meta.textContent = f.off ? (lang === 'ru' ? 'Отключена от диска (канал сохранён)' : 'Detached (channel preserved)') : f.title;
      left.append(name, meta);
      const actions = document.createElement('div');
      actions.className = 'btn-row';
      if (f.off) {
        const rb = document.createElement('button');
        rb.className = 'btn primary sm';
        rb.type = 'button';
        rb.textContent = lang === 'ru' ? 'Вернуть' : 'Restore';
        rb.addEventListener('click', () => post('/api/folder/reactivate', { key: f.key }));
        actions.appendChild(rb);
      }
      const fb = document.createElement('button');
      fb.className = 'btn ghost sm';
      fb.type = 'button';
      fb.textContent = lang === 'ru' ? 'Забыть' : 'Forget';
      fb.addEventListener('click', () => post('/api/folder/forget', { key: f.key }));
      actions.appendChild(fb);
      row.append(left, actions);
      box.appendChild(row);
    }
  }

  function renderDialogs(list) {
    const box = $('dialogsList');
    box.textContent = '';
    for (const d of list) {
      const row = document.createElement('div');
      row.className = 'dialog-row';
      const left = document.createElement('label');
      left.className = 'dialog-left';
      const chk = document.createElement('input');
      chk.type = 'checkbox';
      chk.checked = !!d.on;
      chk.addEventListener('change', () => { d.on = chk.checked; syncDirty = true; });
      const title = document.createElement('span');
      title.textContent = `${d.title} (${d.kind})`;
      left.append(chk, title);
      row.appendChild(left);
      box.appendChild(row);
    }
  }

  // Event wiring
  for (const b of document.querySelectorAll('.nav-btn')) {
    b.addEventListener('click', () => {
      showTab(b.dataset.tab);
      if (b.dataset.tab === 'settings') refreshThemes();
    });
  }
  for (const b of document.querySelectorAll('.tab-btn')) {
    b.addEventListener('click', () => {
      authMode = b.dataset.auth;
      for (const x of document.querySelectorAll('.tab-btn')) x.classList.toggle('active', x === b);
      $('authQR').classList.toggle('hidden', authMode !== 'qr');
      $('authPhone').classList.toggle('hidden', authMode !== 'phone');
      if (authMode === 'phone') {
        post('/api/auth/qr/cancel');
        qrRequested = false;
      } else if (state && state.status === 'disconnected') {
        qrRequested = true;
        post('/api/auth/qr/start');
      }
    });
  }

  $('btnLang').addEventListener('click', () => {
    const next = lang === 'ru' ? 'en' : 'ru';
    lang = next;
    applyI18n();
    post('/api/appearance', { languageSetting: next });
  });

  async function saveAppearancePref(patch) {
    const cur = (state && state.appearance) || {};
    const res = await post('/api/appearance', {
      themeSetting: patch.themeSetting ?? cur.themeSetting ?? 'auto',
      materialSetting: patch.materialSetting ?? cur.materialSetting ?? 'auto',
      languageSetting: patch.languageSetting ?? cur.languageSetting ?? 'auto',
    });
    if (res.ok && res.data) applyAppearance(res.data);
  }
  $('selTheme').addEventListener('change', () => saveAppearancePref({ themeSetting: $('selTheme').value }));
  $('selMaterial').addEventListener('change', () => saveAppearancePref({ materialSetting: $('selMaterial').value }));
  $('selLang').addEventListener('change', () => saveAppearancePref({ languageSetting: $('selLang').value }));
  $('btnOpenThemes').addEventListener('click', async () => {
    await post('/api/themes/open');
    refreshThemes();
  });

  $('btnSaveKey').addEventListener('click', async () => {
    const apiId = Number($('inApiId').value.trim());
    const apiHash = $('inApiHash').value.trim();
    const res = await post('/api/key/save', { apiId, apiHash });
    if (res.ok) {
      editingKey = false;
      $('inApiHash').value = '';
      toast(lang === 'ru' ? 'Ключ сохранён' : 'App key saved');
    }
  });
  $('btnCancelKey').addEventListener('click', () => { editingKey = false; if (state) render(state); });
  $('btnEditKey').addEventListener('click', () => { editingKey = true; if (state) render(state); });
  $('btnStopReconn').addEventListener('click', () => post('/api/auth/reconnect/stop'));
  $('btnSendCode').addEventListener('click', () => post('/api/auth/phone/send', { phone: $('inPhone').value }));
  $('btnVerifyCode').addEventListener('click', () => post('/api/auth/phone/verify', { code: $('inCode').value }));
  $('btnVerify2FA').addEventListener('click', () => post('/api/auth/password', { password: $('in2FA').value }));

  $('btnMount').addEventListener('click', () => {
    const target = state && state.os === 'windows' ? $('selLetter').value : $('inMountPoint').value;
    post('/api/mount', { target });
  });
  $('btnUnmount').addEventListener('click', () => post('/api/unmount'));
  $('btnOpenDrive').addEventListener('click', () => post('/api/open-drive'));
  $('btnInstallWinfsp').addEventListener('click', () => post('/api/install-winfsp'));
  $('btnPreflightRefresh').addEventListener('click', () => post('/api/preflight/refresh'));
  $('btnOpenRclone').addEventListener('click', () => post('/api/preflight/open', { target: 'rclone' }));
  $('btnRcloneRecheck').addEventListener('click', () => post('/api/preflight/refresh'));

  async function submitBackupImport(envelope, password) {
    const r = await fetch('/api/backup/import', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ envelope, password: password || '' }),
    });
    const j = await r.json();
    if (j.ok) {
      pendingBackupEnvelope = '';
      $('inBackupImportPw').value = '';
      $('backupImportPwBox').classList.add('hidden');
      const kind = j.data.encrypted ? (lang === 'ru' ? 'зашифрованный' : 'encrypted') : (lang === 'ru' ? 'обычный' : 'unencrypted');
      toast(lang === 'ru'
        ? `Импортировано (${kind}): ${j.data.files} файлов, ${j.data.dirs} папок`
        : `Imported (${kind}): ${j.data.files} files, ${j.data.dirs} folders`);
      return;
    }
    if (j.needsPassword) {
      pendingBackupEnvelope = envelope;
      $('backupImportPwBox').classList.remove('hidden');
      $('inBackupImportPw').focus();
      toast(lang === 'ru' ? 'Введите пароль от зашифрованного бэкапа' : 'Enter the encrypted backup password', true);
      return;
    }
    toast(j.error || 'Import failed', true);
  }

  $('btnExportBackup').addEventListener('click', async () => {
    try {
      const r = await fetch('/api/backup/export');
      if (!r.ok) {
        let msg = 'Export failed';
        try { const j = await r.json(); if (j.error) msg = j.error; } catch (_) {}
        toast(msg, true);
        return;
      }
      const disp = r.headers.get('Content-Disposition') || '';
      const m = disp.match(/filename="([^"]+)"/);
      const fname = m ? m[1] : 'cloudvault-metadata.json';
      const encrypted = r.headers.get('X-CloudVault-Encrypted') === 'true';
      const blob = await r.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = fname;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      toast(encrypted
        ? (lang === 'ru' ? 'Экспортирован зашифрованный бэкап (не теряйте пароль!)' : 'Encrypted backup exported (keep your password safe!)')
        : (lang === 'ru' ? 'Экспортирован бэкап метаданных' : 'Metadata backup exported'));
    } catch (e) {
      toast(e.message, true);
    }
  });
  $('btnImportBackup').addEventListener('click', () => {
    $('inImportFile').value = '';
    $('inImportFile').click();
  });
  $('inImportFile').addEventListener('change', async () => {
    const file = $('inImportFile').files && $('inImportFile').files[0];
    if (!file) return;
    if (file.size > 30 * 1024 * 1024) {
      toast(lang === 'ru' ? 'Файл бэкапа слишком большой (>30 МБ)' : 'Backup file too large (>30 MB)', true);
      return;
    }
    const text = await file.text();
    await submitBackupImport(text, '');
  });
  $('btnBackupImportUnlock').addEventListener('click', async () => {
    if (!pendingBackupEnvelope) return;
    await submitBackupImport(pendingBackupEnvelope, $('inBackupImportPw').value);
  });
  $('btnBackupImportCancel').addEventListener('click', () => {
    pendingBackupEnvelope = '';
    $('inBackupImportPw').value = '';
    $('backupImportPwBox').classList.add('hidden');
  });

  $('btnBackup').addEventListener('click', async () => {
    const r = await post('/api/backup');
    if (r.ok) toast(lang === 'ru' ? 'Индекс сохранён в Telegram' : 'Index backed up');
  });

  $('btnUnlockIndex').addEventListener('click', async () => {
    const r = await post('/api/vault/unlock', { password: $('inUnlockIndexPw').value });
    if (r.ok) $('inUnlockIndexPw').value = '';
  });

  $('btnCheckRemote').addEventListener('click', () => post('/api/sync/check-remote'));
  $('btnSyncNow').addEventListener('click', () => post('/api/sync/now'));
  $('btnLoadDialogs').addEventListener('click', async () => {
    const r = await fetch('/api/dialogs');
    const j = await r.json();
    if (Array.isArray(j)) {
      loadedDialogs = j;
      renderDialogs(j);
    } else if (j.error) toast(j.error, true);
  });
  for (const id of ['chkSyncAuto', 'selSyncMode', 'inSyncInterval', 'inSyncTime', 'chkSortSaved']) {
    $(id).addEventListener('change', () => { syncDirty = true; });
  }
  $('btnSaveSync').addEventListener('click', async () => {
    const r = await post('/api/sync/save', {
      chats: loadedDialogs,
      auto: $('chkSyncAuto').checked,
      mode: $('selSyncMode').value,
      intervalMin: Number($('inSyncInterval').value) || 15,
      time: $('inSyncTime').value || '03:00',
      sortSavedChannels: $('chkSortSaved').checked,
    });
    if (r.ok) {
      syncDirty = false;
      toast(lang === 'ru' ? 'Настройки синхронизации сохранены' : 'Sync settings saved');
    }
  });

  $('btnVaultEnable').addEventListener('click', async () => {
    const r = await post('/api/vault/enable', { password: $('inVaultPw').value });
    if (r.ok) { $('inVaultPw').value = ''; toast(lang === 'ru' ? 'Шифрование включено' : 'Encryption enabled'); }
  });
  $('btnVaultDisable').addEventListener('click', () => post('/api/vault/disable'));
  $('btnVaultUnlock').addEventListener('click', async () => {
    const r = await post('/api/vault/unlock', { password: $('inVaultUnlock').value });
    if (r.ok) $('inVaultUnlock').value = '';
  });
  $('btnVaultChange').addEventListener('click', async () => {
    const r = await post('/api/vault/change-password', { current: $('inVaultCur').value, next: $('inVaultNew').value });
    if (r.ok) { $('inVaultCur').value = ''; $('inVaultNew').value = ''; toast(lang === 'ru' ? 'Пароль обновлён' : 'Password updated'); }
  });

  for (const id of ['chkAutoMount', 'chkAutoStart', 'chkThumbs', 'chkTgFolder', 'chkArchiveCh', 'selUploadMode', 'inCacheGB', 'inPreviewMB', 'inCacheDir']) {
    $(id).addEventListener('change', () => { settingsDirty = true; });
  }
  $('btnSaveSettings').addEventListener('click', async () => {
    const r = await post('/api/settings', {
      autoMount: $('chkAutoMount').checked,
      autoStart: $('chkAutoStart').checked,
      thumbsEnabled: $('chkThumbs').checked,
      telegramFolder: $('chkTgFolder').checked,
      archiveChannels: $('chkArchiveCh').checked,
      uploadMode: $('selUploadMode').value,
      cacheSizeGB: Number($('inCacheGB').value) || 10,
      previewCacheMB: Number($('inPreviewMB').value),
      cacheDir: $('inCacheDir').value.trim(),
    });
    if (r.ok) {
      settingsDirty = false;
      toast(lang === 'ru' ? 'Настройки сохранены' : 'Settings saved');
    }
  });
  $('btnClearPreviews').addEventListener('click', () => post('/api/previews/clear'));
  $('btnOpenData').addEventListener('click', () => post('/api/open-data'));
  $('btnCheckUpdate').addEventListener('click', async () => {
    const r = await post('/api/update/check');
    if (r.ok && !r.data.available) toast(lang === 'ru' ? 'Установлена последняя версия' : 'Up to date');
  });

  function fallbackCopyText(text) {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try { ok = document.execCommand('copy'); } catch (_) { ok = false; }
    ta.remove();
    return ok;
  }
  $('btnUpdateCopy').addEventListener('click', async () => {
    const cmd = state && state.update && state.update.command;
    if (!cmd) return;
    let copied = false;
    try {
      if (navigator.clipboard && navigator.clipboard.writeText) {
        await navigator.clipboard.writeText(cmd);
        copied = true;
      }
    } catch (_) {
      copied = false;
    }
    if (!copied) copied = fallbackCopyText(cmd);
    toast(copied ? t('update_copied') : t('update_copy_fail'), !copied);
  });
  $('btnUpdateOpen').addEventListener('click', () => post('/api/update/open'));
  $('btnUpdateSkip').addEventListener('click', () => state && state.update && post('/api/update/ignore', { version: state.update.version }));
  $('btnLogout').addEventListener('click', () => post('/api/auth/logout'));
  $('btnQuit').addEventListener('click', async () => {
    toast(t('quitting'));
    await post('/api/quit');
  });

  setupDesktopChrome();
  applyI18n();
  refreshThemes();

  const es = new EventSource('/api/events');
  es.onmessage = (ev) => {
    try { render(JSON.parse(ev.data)); } catch (_) {}
  };
  es.addEventListener('appearance', (ev) => {
    try { applyAppearance(JSON.parse(ev.data)); } catch (_) {}
  });
  es.onerror = () => {
    // Reconnects automatically.
  };
})();
