package engine

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"cloudvault/internal/appearance"
	"cloudvault/internal/cache"
	"cloudvault/internal/config"
	"cloudvault/internal/crypto"
	"cloudvault/internal/folders"
	"cloudvault/internal/index"
	"cloudvault/internal/mount"
	"cloudvault/internal/storage"
	"cloudvault/internal/syncer"
	"cloudvault/internal/thumbs"
	"cloudvault/internal/updater"
	"cloudvault/internal/webdav"
)

var AppVersion = "1.0.0"

// Options configures a new Engine instance.
type Options struct {
	DataDir    string
	RclonePath string
	WinFspMSI  string
	Config     *config.Config
	LogFile    string
	CLITheme   string
	CLILang    string
	LookPath   string
	AddonMode  *bool
}

// VaultState describes encryption status returned to the UI.
type VaultState struct {
	Enabled       bool `json:"enabled"`
	Exists        bool `json:"exists"`
	Unlocked      bool `json:"unlocked"`
	NeedsPassword bool `json:"needsPassword"`
}

// APIKeyState reports which Telegram app key source is active (never exposes api_hash).
type APIKeyState struct {
	Source string `json:"source"` // "user" | "env" | "none"
	APIID  int    `json:"apiId,omitempty"`
}

// SyncState describes conversation import and folder-channel state.
type SyncState struct {
	Running     bool                 `json:"running"`
	Progress    *syncer.Progress     `json:"progress,omitempty"`
	Last        int64                `json:"last,omitempty"`
	Enabled     int                  `json:"enabled"`
	Auto        bool                 `json:"auto"`
	Mode              string               `json:"mode"`
	IntervalMin       int                  `json:"intervalMin"`
	Time              string               `json:"time"`
	SortSavedChannels bool                 `json:"sortSavedChannels"`
	Next              int64                `json:"next,omitempty"`
	LastCheck   int64                `json:"lastCheck,omitempty"`
	Folders     []folders.FolderView `json:"folders"`
}

// PreflightItem reports readiness of a single runtime dependency.
type PreflightItem struct {
	ID       string `json:"id"`       // "rclone" | "driver" | "webview2" | "api"
	OK       bool   `json:"ok"`
	Required bool   `json:"required"`
	Action   string `json:"action,omitempty"` // "open-rclone" | "install-winfsp" | "open-fuse" | "open-webview2" | "api-key"
}

// State is the full UI snapshot sent over HTTP/SSE.
type State struct {
	Version        string            `json:"version"`
	OS             string            `json:"os"`
	Status         string            `json:"status"` // disconnected | reconnecting | waiting-qr | waiting-code | waiting-password | connected | mounted
	NoNetwork      bool              `json:"noNetwork"`
	User           *storage.UserInfo `json:"user,omitempty"`
	APIKey         APIKeyState       `json:"apiKey"`
	HasAPI         bool              `json:"hasApi"`
	QRDataURL      string            `json:"qrDataUrl,omitempty"`
	QRExpires      int64             `json:"qrExpires,omitempty"`
	ChannelTitle   string            `json:"channelTitle,omitempty"`
	Mounted        *mount.MountInfo  `json:"mounted,omitempty"`
	Letter         string            `json:"letter"`
	MountPoint     string            `json:"mountPoint"`
	FreeLetters    []string          `json:"freeLetters"`
	DriverOK         bool              `json:"driverOk"`
	RcloneOK         bool              `json:"rcloneOk"`
	WebView2OK       bool              `json:"webview2Ok"`
	Preflight        []PreflightItem   `json:"preflight"`
	UploadMode     string            `json:"uploadMode"`
	CacheSizeGB    int               `json:"cacheSizeGB"`
	CacheDir       string            `json:"cacheDir"`
	PreviewCacheMB int               `json:"previewCacheMB"`
	AutoMount          bool              `json:"autoMount"`
	AutoStart          bool              `json:"autoStart"`
	AutoStartSupported bool              `json:"autoStartSupported"`
	HasTray            bool              `json:"hasTray"`
	Language           string              `json:"language"`
	Appearance         appearance.Resolved `json:"appearance"`
	AddonMode          bool                `json:"addonMode"`
	Vault          VaultState        `json:"vault"`
	Stats          index.Stats       `json:"stats"`
	Transfers      []webdav.Transfer `json:"transfers"`
	Previews       cache.Info        `json:"previews"`
	Thumbnails     thumbs.Info       `json:"thumbnails"`
	ThumbsEnabled   bool              `json:"thumbsEnabled"`
	TelegramFolder  bool              `json:"telegramFolder"`
	ArchiveChannels bool              `json:"archiveChannels"`
	Sync            SyncState         `json:"sync"`
	Update         updater.ReleaseInfo `json:"update"`
	DataDir        string            `json:"dataDir"`
	Log            []string          `json:"log"`
	NeedsIndexUnlock bool            `json:"needsIndexUnlock"`
	PendingVault   *crypto.VaultMeta `json:"-"`
}

// Engine ties Telegram MTProto, encrypted index, WebDAV, rclone mount, sync, folders, and UI together.
type Engine struct {
	dataDir    string
	rclonePath string
	winfspMSI  string
	logFile    string

	mu           sync.Mutex
	cfg          *config.Config
	status       string
	noNetwork    bool
	user         *storage.UserInfo
	qrDataURL    string
	qrExpires    int64
	qrCancel     context.CancelFunc
	reconnCancel context.CancelFunc
	freeLetters  []string
	logLines     []string
	lastCheck    int64
	lastAutoSync int64
	syncing      bool
	syncProg     *syncer.Progress
	syncCancel   context.CancelFunc
	queueItems   []mount.QueueItem
	backingUp     bool
	backupTimer   *time.Timer
	lastBackedRev int64
	tgFolderReady bool
	timersStop    chan struct{}
	serialMu     sync.Mutex
	lastRecon    time.Time
	indexLocked  bool
	pendingVault *crypto.VaultMeta
	lastRemoteID int

	webdavToken string
	basicUser   string
	basicPass   string

	index       *index.Store
	previews    *cache.PreviewCache
	tg          *storage.TelegramClient
	webdav      *webdav.Server
	mounter     *mount.Mounter
	folders     *folders.Manager
	thumbs      *thumbs.Manager
	appearance  *appearance.Manager
	addonMode    bool
	hasTray      bool
	shuttingDown bool
	onAppearCB   func(appearance.Resolved)

	subMu sync.Mutex
	subs  map[chan struct{}]struct{}
}

// New constructs an Engine. Call Start() to begin auto-reconnect and background timers.
func New(opts Options) *Engine {
	cfg := opts.Config
	if cfg == nil {
		cfg = &config.Config{}
	}
	cfg.Defaults()

	e := &Engine{
		dataDir:     opts.DataDir,
		rclonePath:  opts.RclonePath,
		winfspMSI:   opts.WinFspMSI,
		logFile:     opts.LogFile,
		cfg:         cfg,
		status:      "disconnected",
		hasTray:     runtime.GOOS == "windows",
		subs:        map[chan struct{}]struct{}{},
		webdavToken: config.RandomHex(24),
		basicUser:   "cv",
		basicPass:   config.RandomHex(16),
	}

	e.index = index.NewStore(filepath.Join(opts.DataDir, "index.json"))
	e.index.SetOnChange(func() {
		e.scheduleBackup()
		e.emit()
	})

	limMB := *cfg.PreviewCacheMB
	e.previews = cache.NewPreviewCache(filepath.Join(e.effectiveCacheDir(), "previews"), int64(limMB)*1024*1024)
	e.mounter = mount.NewMounter(opts.RclonePath, filepath.Join(e.effectiveCacheDir(), "rclone-cache"), e.Log)
	e.mounter.SetOnUnexpectedExit(func(_ error) {
		e.thumbs.Stop()
		e.Log("Drive unmounted unexpectedly.")
		e.emit()
	})

	e.folders = folders.NewManager(
		e.index,
		func() storage.Backend {
			e.mu.Lock()
			defer e.mu.Unlock()
			if e.tg == nil {
				return nil
			}
			return e.tg
		},
		e.Log,
		func(parts []index.PartRef) {
			e.mu.Lock()
			srv := e.webdav
			e.mu.Unlock()
			if srv != nil {
				srv.DeleteOrphans(parts, 0)
			}
		},
	)

	e.thumbs = thumbs.NewManager(
		e.index,
		func() string {
			info := e.mounter.Info()
			if info != nil && info.Mode == "rclone" {
				return info.Target
			}
			return ""
		},
		e.Log,
		e.emit,
	)

	_, _, src := cfg.EffectiveAPI()
	if cfg.Session != "" && src != "none" {
		e.status = "reconnecting"
	}

	exePath, _ := os.Executable()
	e.appearance = appearance.NewManager(appearance.Options{
		ExePath:      exePath,
		DataDir:      opts.DataDir,
		LookPath:     opts.LookPath,
		CLITheme:     opts.CLITheme,
		CLILang:      opts.CLILang,
		FallbackLang: cfg.Language,
		AddonMode:    opts.AddonMode,
		Prefs: appearance.Preferences{
			ThemeSetting:    cfg.ThemeSetting,
			MaterialSetting: cfg.MaterialSetting,
			LanguageSetting: cfg.LanguageSetting,
		},
	})
	e.addonMode = e.appearance.AddonMode()
	e.appearance.SetOnChange(func(res appearance.Resolved) {
		e.mu.Lock()
		cb := e.onAppearCB
		e.mu.Unlock()
		if cb != nil {
			cb(res)
		}
		e.emit()
	})
	return e
}

func (e *Engine) effectiveCacheDir() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cfg.CacheDir != "" {
		return e.cfg.CacheDir
	}
	return e.dataDir
}

// Log appends a timestamped line to memory ring buffer and persistent log file.
func (e *Engine) Log(msg string) {
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg)
	e.mu.Lock()
	e.logLines = append(e.logLines, line)
	if len(e.logLines) > 300 {
		e.logLines = e.logLines[len(e.logLines)-300:]
	}
	lf := e.logFile
	e.mu.Unlock()
	if lf != "" {
		if info, err := os.Stat(lf); err == nil && info.Size() > 1024*1024 {
			_ = os.Rename(lf, lf+".1")
		}
		if f, err := os.OpenFile(lf, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			_, _ = f.WriteString(line + "\n")
			_ = f.Close()
		}
	}
	e.emit()
}

// Subscribe returns a channel signaled whenever Engine state updates.
func (e *Engine) Subscribe() (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	e.subMu.Lock()
	e.subs[ch] = struct{}{}
	e.subMu.Unlock()
	return ch, func() {
		e.subMu.Lock()
		delete(e.subs, ch)
		e.subMu.Unlock()
	}
}

func (e *Engine) emit() {
	e.subMu.Lock()
	for ch := range e.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	e.subMu.Unlock()
}

// Start refreshes available drive letters and tries resuming a saved session.
func (e *Engine) Start() {
	if e.appearance != nil {
		e.appearance.Start()
	}
	go e.RefreshLetters()
	go func() {
		_ = e.Resume()
		e.RefreshLetters()
	}()
	if !e.addonMode {
		go func() {
			_, _ = e.CheckUpdate(false)
		}()
	}
}

// State builds a thread-safe UI snapshot with zero secrets exposed.
func (e *Engine) State() State {
	e.mu.Lock()
	apiID, _, apiSrc := e.cfg.EffectiveAPI()
	var chTitle string
	if e.cfg.Channel != nil {
		chTitle = e.cfg.Channel.Title
	}
	meta := e.index.Meta()
	hasKey := len(e.cfg.MasterKey) == 32
	vaultExists := meta.Vault != nil || e.pendingVault != nil
	vaultSt := VaultState{
		Enabled:       e.cfg.EncryptUploads && hasKey && meta.Vault != nil,
		Exists:        vaultExists,
		Unlocked:      hasKey,
		NeedsPassword: vaultExists && !hasKey,
	}
	var transfers []webdav.Transfer
	activePaths := map[string]struct{}{}
	if e.webdav != nil {
		for _, tr := range e.webdav.Active() {
			// Hide tiny thumbnail/header reads from the Transfers card.
			if tr.Type == "download" && tr.Done < 8*1024*1024 {
				continue
			}
			transfers = append(transfers, tr)
			if tr.Type == "upload" && tr.Path != "" {
				activePaths[tr.Path] = struct{}{}
			}
		}
	}
	for _, q := range e.queueItems {
		vp := "/" + strings.TrimPrefix(q.Name, "/")
		if q.Uploading {
			continue
		}
		if _, dup := activePaths[vp]; dup {
			continue
		}
		transfers = append(transfers, webdav.Transfer{
			ID:         "rc:" + q.Name,
			Type:       "upload",
			Name:       q.Name,
			Path:       vp,
			Done:       0,
			Total:      q.Size,
			Cancelable: true,
		})
	}
	enabledChats := 0
	var lastSync int64
	if meta.Sync != nil {
		lastSync = meta.Sync.Last
		for _, c := range meta.Sync.Chats {
			if c != nil && c.On {
				enabledChats++
			}
		}
	}
	var sp *syncer.Progress
	if e.syncProg != nil {
		cp := *e.syncProg
		sp = &cp
	}
	upd := updater.ReleaseInfo{Available: false, Current: AppVersion}
	if !e.addonMode {
		upd = updater.Evaluate(AppVersion, e.cfg.UpdateRepo, e.cfg.UpdateTag, e.cfg.UpdateURL, e.cfg.UpdateIgnored)
	}
	ap := e.appearance.Resolve()
	logTail := make([]string, len(e.logLines))
	copy(logTail, e.logLines)
	if len(logTail) > 100 {
		logTail = logTail[len(logTail)-100:]
	}
	letters := append([]string(nil), e.freeLetters...)
	var usr *storage.UserInfo
	if e.user != nil {
		cp := *e.user
		usr = &cp
	}
	nextSync := e.nextSyncLocked(meta)
	cacheDir := e.cfg.CacheDir
	if cacheDir == "" {
		cacheDir = e.dataDir
	}
	driverOK := mount.NativeDriverInstalled()
	rcloneOK := e.mounter.HasRclone()
	webview2OK := mount.WebView2Installed()
	preflight := buildPreflight(runtime.GOOS, rcloneOK, driverOK, webview2OK, apiSrc != "none")
	st := State{
		Version:          AppVersion,
		OS:               runtime.GOOS,
		Status:           e.status,
		NoNetwork:        e.noNetwork,
		User:             usr,
		APIKey:           APIKeyState{Source: apiSrc, APIID: apiID},
		HasAPI:           apiSrc != "none",
		QRDataURL:        e.qrDataURL,
		QRExpires:        e.qrExpires,
		ChannelTitle:     chTitle,
		Mounted:          e.mounter.Info(),
		Letter:           e.cfg.Letter,
		MountPoint:       e.cfg.MountPoint,
		FreeLetters:      letters,
		DriverOK:         driverOK,
		RcloneOK:         rcloneOK,
		WebView2OK:       webview2OK,
		Preflight:        preflight,
		UploadMode:       e.cfg.UploadMode,
		CacheSizeGB:      e.cfg.CacheSizeGB,
		CacheDir:         cacheDir,
		PreviewCacheMB:   *e.cfg.PreviewCacheMB,
		AutoMount:          *e.cfg.AutoMount,
		AutoStart:          e.cfg.AutoStart,
		AutoStartSupported: autostartSupported(),
		HasTray:            e.hasTray,
		Language:           ap.Language,
		Appearance:         ap,
		AddonMode:          e.addonMode,
		Vault:              vaultSt,
		Stats:            e.index.Stats(),
		Transfers:        transfers,
		Previews:         e.previews.Info(),
		Thumbnails:       e.thumbs.Info(),
		ThumbsEnabled:    *e.cfg.ThumbnailsEnabled,
		TelegramFolder:   *e.cfg.TelegramFolder,
		ArchiveChannels:  *e.cfg.ArchiveChannels,
		Update:           upd,
		DataDir:          e.dataDir,
		Log:              logTail,
		NeedsIndexUnlock: e.indexLocked,
		Sync: SyncState{
			Running:     e.syncing,
			Progress:    sp,
			Last:        lastSync,
			Enabled:     enabledChats,
			Auto:              *e.cfg.SyncAuto,
			Mode:              e.cfg.SyncMode,
			IntervalMin:       e.cfg.SyncIntervalMin,
			Time:              e.cfg.SyncTime,
			SortSavedChannels: e.cfg.SortSavedChannels,
			Next:              nextSync,
			LastCheck:   e.lastCheck,
			Folders:     e.folders.List(),
		},
	}
	e.mu.Unlock()
	return st
}

func (e *Engine) saveConfigLocked() {
	if err := config.Save(e.dataDir, e.cfg); err != nil {
		go e.Log("Failed to save config: " + err.Error())
	}
}

func (e *Engine) newClientLocked(sess string) (*storage.TelegramClient, error) {
	if e.tg != nil {
		e.tg.Disconnect()
		e.tg = nil
	}
	apiID, apiHash, src := e.cfg.EffectiveAPI()
	if src == "none" {
		return nil, fmt.Errorf("Telegram app key (api_id/api_hash) is not configured")
	}
	c := storage.NewTelegramClient(apiID, apiHash, sess, e.previews, e.Log)
	c.SetOnPhotoSizeReconcile(func(part index.PartRef, newSize int64) {
		if n := e.index.ReconcilePhotoPartSize(part, newSize); n > 0 {
			e.Log(fmt.Sprintf("Prefetch reconciled photo size (msg=%d, thumb=%q): %d -> %d bytes", part.MsgID, part.Thumb, part.Size, newSize))
		}
	})
	if len(e.cfg.MasterKey) == 32 {
		c.SetMasterKey(e.cfg.MasterKey)
	}
	e.tg = c
	return c, nil
}

// RefreshLetters updates the free Windows drive letter list asynchronously.
func (e *Engine) RefreshLetters() []string {
	skip := ""
	if info := e.mounter.Info(); info != nil {
		skip = info.Target
	}
	free := mount.FreeLetters(skip)
	e.mu.Lock()
	e.freeLetters = free
	e.mu.Unlock()
	e.emit()
	return free
}

// ---------- API Key Management ----------

func (e *Engine) SetAPIKey(ctx context.Context, apiID int, apiHash string) error {
	apiHash = strings.ToLower(strings.TrimSpace(apiHash))
	if err := storage.ValidateAPIKey(ctx, apiID, apiHash); err != nil {
		return err
	}
	e.mu.Lock()
	changed := e.cfg.APIID != apiID || e.cfg.APIHash != apiHash
	hadSession := e.cfg.Session != ""
	e.cfg.APIID = apiID
	e.cfg.APIHash = apiHash
	e.cfg.ClearUnreadable("apiHashEnc")
	e.saveConfigLocked()
	e.mu.Unlock()
	if changed && hadSession {
		_ = e.Logout()
	} else {
		e.Log(fmt.Sprintf("Telegram app key saved (api_id=%d).", apiID))
		e.emit()
	}
	return nil
}

func (e *Engine) ClearAPIKey() error {
	e.mu.Lock()
	hadSession := e.cfg.Session != ""
	e.cfg.APIID = 0
	e.cfg.APIHash = ""
	e.cfg.ClearUnreadable("apiHashEnc")
	e.saveConfigLocked()
	e.mu.Unlock()
	if hadSession {
		return e.Logout()
	}
	e.emit()
	return nil
}

// ---------- Authentication ----------

func (e *Engine) Resume() bool {
	e.mu.Lock()
	_, _, src := e.cfg.EffectiveAPI()
	sess := e.cfg.Session
	if src == "none" || sess == "" {
		e.status = "disconnected"
		e.mu.Unlock()
		e.emit()
		return false
	}
	e.status = "reconnecting"
	ctx, cancel := context.WithCancel(context.Background())
	e.reconnCancel = cancel
	e.mu.Unlock()
	e.Log("Signing in with saved session...")
	e.emit()

	for attempt := 0; ctx.Err() == nil; attempt++ {
		e.mu.Lock()
		if e.status != "reconnecting" {
			e.mu.Unlock()
			return false
		}
		c, err := e.newClientLocked(sess)
		e.mu.Unlock()
		if err != nil {
			e.Log("Reconnect aborted: " + err.Error())
			e.mu.Lock()
			e.status = "disconnected"
			e.mu.Unlock()
			e.emit()
			return false
		}
		connCtx, ccancel := context.WithTimeout(ctx, 25*time.Second)
		err = c.Connect(connCtx)
		ccancel()
		if err == nil {
			checkCtx, chcancel := context.WithTimeout(ctx, 25*time.Second)
			valid, verr := c.CheckSession(checkCtx)
			chcancel()
			if verr == nil && !valid {
				e.Log("Telegram ended this session (removed in Devices?). Please sign in again.")
				e.mu.Lock()
				e.cfg.Session = ""
				e.cfg.ClearUnreadable("sessionEnc")
				e.status = "disconnected"
				e.noNetwork = false
				e.saveConfigLocked()
				e.mu.Unlock()
				e.emit()
				return false
			}
			if verr == nil && valid {
				e.mu.Lock()
				e.noNetwork = false
				e.mu.Unlock()
				if aerr := e.afterLogin(ctx, c); aerr == nil {
					return true
				} else {
					err = aerr
				}
			} else {
				err = verr
			}
		}
		if ctx.Err() != nil {
			return false
		}
		wait := time.Duration(minInt((attempt+1)*5, 30)) * time.Second
		e.mu.Lock()
		e.noNetwork = true
		e.mu.Unlock()
		e.Log(fmt.Sprintf("No connection to Telegram (%v). Retrying in %s...", err, wait))
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return false
		}
	}
	return false
}

func (e *Engine) StopReconnect() {
	e.mu.Lock()
	cancel := e.reconnCancel
	e.reconnCancel = nil
	if e.status == "reconnecting" {
		e.status = "disconnected"
		e.noNetwork = false
	}
	tg := e.tg
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if tg != nil {
		tg.Disconnect()
	}
	e.emit()
}

func (e *Engine) StartQR() error {
	e.mu.Lock()
	if e.qrCancel != nil || e.status == "reconnecting" {
		e.mu.Unlock()
		return nil
	}
	c, err := e.newClientLocked("")
	if err != nil {
		e.mu.Unlock()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.qrCancel = cancel
	e.status = "waiting-qr"
	e.qrDataURL = ""
	e.mu.Unlock()
	e.emit()

	go func() {
		defer func() {
			e.mu.Lock()
			e.qrCancel = nil
			e.qrDataURL = ""
			e.mu.Unlock()
			e.emit()
		}()
		connCtx, ccancel := context.WithTimeout(ctx, 25*time.Second)
		err := c.Connect(connCtx)
		ccancel()
		if err != nil {
			e.Log("QR connect failed: " + err.Error())
			e.mu.Lock()
			if e.status == "waiting-qr" {
				e.status = "disconnected"
			}
			e.mu.Unlock()
			return
		}
		needPW, err := c.QRLogin(ctx, func(url string, expiresMs int64) {
			png, qerr := qrcode.Encode(url, qrcode.Medium, 320)
			if qerr != nil {
				return
			}
			dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
			e.mu.Lock()
			e.qrDataURL = dataURL
			e.qrExpires = expiresMs
			e.mu.Unlock()
			e.emit()
		})
		if err != nil {
			if ctx.Err() == nil {
				e.Log("QR login error: " + err.Error())
			}
			e.mu.Lock()
			if e.status == "waiting-qr" {
				e.status = "disconnected"
			}
			e.mu.Unlock()
			return
		}
		if needPW {
			e.mu.Lock()
			e.status = "waiting-password"
			e.mu.Unlock()
			e.emit()
			return
		}
		if err := e.afterLogin(context.Background(), c); err != nil {
			e.Log("Post-login error: " + err.Error())
		}
	}()
	return nil
}

func (e *Engine) CancelQR() {
	e.mu.Lock()
	cancel := e.qrCancel
	e.qrCancel = nil
	e.qrDataURL = ""
	if e.status == "waiting-qr" {
		e.status = "disconnected"
	}
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	e.emit()
}

func (e *Engine) SendCode(ctx context.Context, phone string) (bool, error) {
	e.CancelQR()
	clean := normalizePhone(phone)
	if clean == "" {
		return false, fmt.Errorf("include full international phone number, e.g. +1 555 000 0000")
	}
	e.mu.Lock()
	c, err := e.newClientLocked("")
	e.mu.Unlock()
	if err != nil {
		return false, err
	}
	if err := c.Connect(ctx); err != nil {
		return false, err
	}
	viaApp, err := c.SendCode(ctx, clean)
	if err != nil {
		return false, err
	}
	e.mu.Lock()
	e.status = "waiting-code"
	e.mu.Unlock()
	e.Log("Verification code sent to " + clean)
	e.emit()
	return viaApp, nil
}

func (e *Engine) SignIn(ctx context.Context, code string) (bool, error) {
	e.mu.Lock()
	c := e.tg
	e.mu.Unlock()
	if c == nil {
		return false, fmt.Errorf("request a verification code first")
	}
	needPW, err := c.SignIn(ctx, code)
	if err != nil {
		return false, err
	}
	if needPW {
		e.mu.Lock()
		e.status = "waiting-password"
		e.mu.Unlock()
		e.emit()
		return true, nil
	}
	if err := e.afterLogin(ctx, c); err != nil {
		return false, err
	}
	return false, nil
}

func (e *Engine) CheckPassword(ctx context.Context, pw string) error {
	e.mu.Lock()
	c := e.tg
	e.mu.Unlock()
	if c == nil {
		return fmt.Errorf("not awaiting 2FA password")
	}
	if err := c.CheckPassword(ctx, pw); err != nil {
		return err
	}
	return e.afterLogin(ctx, c)
}

func (e *Engine) afterLogin(ctx context.Context, c *storage.TelegramClient) error {
	me, err := c.Me(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.cfg.Session = c.SessionString()
	e.user = me
	savedCh := e.cfg.Channel
	e.saveConfigLocked()
	e.mu.Unlock()
	e.Log("Signed in as " + me.Name)

	ch, created, err := c.EnsureChannel(ctx, savedCh)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.cfg.Channel = ch
	e.saveConfigLocked()
	e.mu.Unlock()
	if created {
		e.Log("Created private storage channel: " + ch.Title)
	} else {
		e.Log("Using storage channel: " + ch.Title)
	}

	e.loadIndex(ctx, c, created)
	go e.syncTelegramFolder(context.Background())
	if err := e.startWebDAV(); err != nil {
		return err
	}
	e.mu.Lock()
	e.status = "connected"
	autoMount := *e.cfg.AutoMount
	e.mu.Unlock()
	e.startTimers()
	e.emit()
	if autoMount && !e.indexLocked {
		go func() {
			if err := e.Mount(""); err != nil {
				e.Log("Auto-mount failed: " + err.Error())
			}
			e.RefreshLetters()
		}()
	}
	return nil
}

// ---------- Encrypted Index & 3-Way Merge ----------

func (e *Engine) baseIndexPath() string { return filepath.Join(e.dataDir, "index-base.json") }

func (e *Engine) loadBaseIndex() *index.Snapshot {
	b, err := os.ReadFile(e.baseIndexPath())
	if err != nil {
		return nil
	}
	var snap index.Snapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		return nil
	}
	return &snap
}

func (e *Engine) saveBaseIndex(snap index.Snapshot) {
	if b, err := json.Marshal(snap); err == nil {
		_ = os.WriteFile(e.baseIndexPath(), b, 0o600)
	}
}

func (e *Engine) loadIndex(ctx context.Context, c *storage.TelegramClient, fresh bool) {
	hasLocal := e.index.Load()
	if fresh {
		if !hasLocal {
			_ = e.index.SaveNow()
		}
		return
	}
	e.mu.Lock()
	knownID := 0
	if hasLocal {
		knownID = e.cfg.LastBackupMsgID
	}
	mk := e.cfg.MasterKey
	e.mu.Unlock()

	rem, err := c.FindLatestIndex(ctx, knownID)
	if err != nil {
		e.Log("Could not fetch remote index: " + err.Error())
	} else if rem != nil && !rem.Unchanged {
		plain, vaultMeta, perr := crypto.ParseIndexEnvelope(rem.Raw, mk)
		if perr != nil {
			if vaultMeta != nil {
				e.mu.Lock()
				e.indexLocked = true
				e.pendingVault = vaultMeta
				e.lastRemoteID = rem.MsgID
				e.mu.Unlock()
				e.Log("Remote index is encrypted: enter your encryption password in Settings to unlock.")
				return
			}
			e.Log("Could not decrypt remote index: " + perr.Error())
		} else {
			var snap index.Snapshot
			if uerr := json.Unmarshal(plain, &snap); uerr == nil {
				if !hasLocal {
					e.index.FromSnapshot(snap)
					_ = e.index.SaveNow()
					e.saveBaseIndex(snap)
					e.mu.Lock()
					e.cfg.LastBackupMsgID = rem.MsgID
					e.saveConfigLocked()
					e.mu.Unlock()
					e.Log(fmt.Sprintf("Index restored from Telegram (%d files).", e.index.Stats().Files))
				} else {
					e.applyRemoteSnapshot(rem.MsgID, snap)
				}
			}
		}
	}
	e.validateStoredKey()
	st := e.index.Stats()
	e.Log(fmt.Sprintf("Index ready: %d files, %d folders.", st.Files, st.Dirs))
}

func (e *Engine) applyRemoteSnapshot(msgID int, remote index.Snapshot) {
	e.mu.Lock()
	if e.cfg.LastBackupMsgID > 0 && msgID <= e.cfg.LastBackupMsgID {
		e.mu.Unlock()
		return
	}
	e.mu.Unlock()

	var prevOwned []index.PartRef
	for _, n := range e.index.WalkFiles("") {
		for _, pt := range n.Parts {
			if pt.Chat == nil || pt.Owner {
				prevOwned = append(prevOwned, pt)
			}
		}
	}
	merged, equalRemote := index.MergeSnapshots(e.loadBaseIndex(), e.index.Snapshot(), remote)
	before := e.index.Stats().Files
	e.index.FromSnapshot(merged)
	_ = e.index.SaveNow()
	e.saveBaseIndex(remote)
	e.mu.Lock()
	e.cfg.LastBackupMsgID = msgID
	e.saveConfigLocked()
	srv := e.webdav
	e.mu.Unlock()

	if !equalRemote {
		e.scheduleBackup()
	}
	if len(prevOwned) > 0 && srv != nil {
		srv.DeleteOrphans(prevOwned, 0)
	}
	e.validateStoredKey()
	after := e.index.Stats().Files
	e.Log(fmt.Sprintf("Merged changes from another PC (%+d files).", after-before))
	e.emit()
}

func (e *Engine) validateStoredKey() {
	meta := e.index.Meta()
	e.mu.Lock()
	mk := e.cfg.MasterKey
	if len(mk) == 32 && meta.Vault != nil && meta.Vault.ID != "" && !crypto.FingerprintMatches(mk, meta.Vault.ID) {
		e.cfg.MasterKey = nil
		mk = nil
	}
	if e.tg != nil {
		e.tg.SetMasterKey(mk)
	}
	e.mu.Unlock()
}

// CheckRemoteChanges fetches and 3-way merges any newer remote index backup.
func (e *Engine) CheckRemoteChanges(ctx context.Context) (bool, error) {
	e.serialMu.Lock()
	defer e.serialMu.Unlock()
	e.mu.Lock()
	c := e.tg
	known := e.cfg.LastBackupMsgID
	mk := e.cfg.MasterKey
	e.mu.Unlock()
	if c == nil {
		return false, nil
	}
	rem, err := c.FindLatestIndex(ctx, known)
	e.mu.Lock()
	e.lastCheck = time.Now().UnixMilli()
	e.mu.Unlock()
	if err != nil || rem == nil || rem.Unchanged {
		e.emit()
		return false, err
	}
	plain, vaultMeta, perr := crypto.ParseIndexEnvelope(rem.Raw, mk)
	if perr != nil {
		if vaultMeta != nil {
			e.mu.Lock()
			e.indexLocked = true
			e.pendingVault = vaultMeta
			e.lastRemoteID = rem.MsgID
			e.mu.Unlock()
			e.emit()
		}
		return false, perr
	}
	var snap index.Snapshot
	if err := json.Unmarshal(plain, &snap); err != nil {
		return false, err
	}
	e.applyRemoteSnapshot(rem.MsgID, snap)
	return true, nil
}

func (e *Engine) scheduleBackup() {
	e.mu.Lock()
	if e.backupTimer != nil {
		e.backupTimer.Stop()
	}
	e.backupTimer = time.AfterFunc(25*time.Second, func() {
		_ = e.BackupNow(context.Background())
	})
	e.mu.Unlock()
}

// SetHasTray tells the UI whether a native system tray icon is active.
// When false (e.g. --no-tray, headless, or Linux GUI without AppIndicator), the UI shows a Quit button.
func (e *Engine) SetHasTray(v bool) {
	e.mu.Lock()
	e.hasTray = v
	e.mu.Unlock()
}

func shouldSkipFinalBackupLog(shuttingDown bool, err error) bool {
	if !shuttingDown || err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "engine was closed") ||
		strings.Contains(msg, "client is closed") ||
		strings.Contains(msg, "connection closed")
}

// BackupNow encrypts (if vault active) and uploads the index snapshot to Telegram.
func (e *Engine) BackupNow(ctx context.Context) error {
	e.mu.Lock()
	if e.tg == nil || e.backingUp || e.indexLocked {
		e.mu.Unlock()
		return nil
	}
	e.backingUp = true
	if e.backupTimer != nil {
		e.backupTimer.Stop()
		e.backupTimer = nil
	}
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.backingUp = false
		e.mu.Unlock()
	}()

	_, _ = e.CheckRemoteChanges(ctx)

	e.serialMu.Lock()
	defer e.serialMu.Unlock()
	e.mu.Lock()
	c := e.tg
	oldID := e.cfg.LastBackupMsgID
	mk := e.cfg.MasterKey
	e.mu.Unlock()
	if c == nil {
		return nil
	}
	snap := e.index.Snapshot()
	e.mu.Lock()
	alreadySaved := e.lastBackedRev == snap.Rev && oldID > 0
	e.mu.Unlock()
	if alreadySaved {
		return nil
	}
	plainJSON, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	var payload []byte
	if snap.Meta.Vault != nil && len(mk) == 32 {
		payload, err = crypto.EncryptIndexEnvelope(mk, snap.Meta.Vault, plainJSON)
	} else {
		payload, err = crypto.PlainIndexEnvelope(plainJSON)
	}
	if err != nil {
		return err
	}
	newID, err := c.BackupIndex(ctx, payload, snap.Rev)
	if err != nil {
		e.mu.Lock()
		closing := e.shuttingDown
		e.mu.Unlock()
		if shouldSkipFinalBackupLog(closing, err) {
			e.Log("Skipped final index backup (connection already closed)")
		} else {
			e.Log("Index backup failed: " + err.Error())
		}
		return err
	}
	e.mu.Lock()
	e.cfg.LastBackupMsgID = newID
	e.lastBackedRev = snap.Rev
	e.saveConfigLocked()
	e.mu.Unlock()
	e.saveBaseIndex(snap)
	if oldID > 0 && oldID != newID {
		_ = c.DeleteMessages(ctx, []int{oldID}, nil)
	}
	e.Log(fmt.Sprintf("Index backed up to Telegram (rev %d%s).", snap.Rev, map[bool]string{true: ", encrypted", false: ""}[snap.Meta.Vault != nil && len(mk) == 32]))
	return nil
}

func buildPreflight(goos string, rcloneOK, driverOK, webview2OK, apiOK bool) []PreflightItem {
	driverAction := "open-fuse"
	driverRequired := true
	if goos == "windows" {
		driverAction = "install-winfsp"
		driverRequired = true
	}
	items := []PreflightItem{
		{ID: "rclone", OK: rcloneOK, Required: true, Action: "open-rclone"},
		{ID: "driver", OK: driverOK, Required: driverRequired, Action: driverAction},
	}
	if goos == "windows" {
		items = append(items, PreflightItem{ID: "webview2", OK: webview2OK, Required: false, Action: "open-webview2"})
	}
	items = append(items, PreflightItem{ID: "api", OK: apiOK, Required: true, Action: "api-key"})
	return items
}

// RefreshPreflight pushes an updated state snapshot with fresh dependency checks.
func (e *Engine) RefreshPreflight() {
	e.emit()
}

// ExportMetadata exports the current index (and VaultMeta when encryption is enabled)
// in the standard cloudvault-index-v1 envelope. When a Vault exists, export refuses
// to proceed unless the master key is unlocked so plaintext filenames are never leaked.
func (e *Engine) ExportMetadata() (filename string, data []byte, encrypted bool, err error) {
	e.mu.Lock()
	locked := e.indexLocked
	mk := append([]byte(nil), e.cfg.MasterKey...)
	e.mu.Unlock()
	if locked {
		return "", nil, false, crypto.ErrVaultLocked
	}
	snap := e.index.Snapshot()
	plainJSON, err := json.Marshal(snap)
	if err != nil {
		return "", nil, false, err
	}
	ts := time.Now().UTC().Format("20060102-150405")
	if snap.Meta.Vault != nil {
		if len(mk) != 32 || (snap.Meta.Vault.ID != "" && !crypto.FingerprintMatches(mk, snap.Meta.Vault.ID)) {
			return "", nil, false, crypto.ErrVaultLocked
		}
		data, err = crypto.EncryptIndexEnvelope(mk, snap.Meta.Vault, plainJSON)
		if err != nil {
			return "", nil, false, err
		}
		return fmt.Sprintf("cloudvault-metadata-%s.vault.json", ts), data, true, nil
	}
	data, err = crypto.PlainIndexEnvelope(plainJSON)
	if err != nil {
		return "", nil, false, err
	}
	return fmt.Sprintf("cloudvault-metadata-%s.json", ts), data, false, nil
}

// ImportMetadata validates and merges an exported cloudvault-index-v1 backup envelope
// into the local index. Encrypted backups require either the matching unlocked key or
// the backup password.
func (e *Engine) ImportMetadata(raw []byte, password string) (files int, dirs int, encrypted bool, err error) {
	var env crypto.IndexEnvelope
	if uerr := json.Unmarshal(raw, &env); uerr != nil || env.Format != "cloudvault-index-v1" {
		return 0, 0, false, fmt.Errorf("invalid backup format: expected cloudvault-index-v1 envelope")
	}

	e.serialMu.Lock()
	defer e.serialMu.Unlock()

	e.mu.Lock()
	mk := append([]byte(nil), e.cfg.MasterKey...)
	curLocked := e.indexLocked
	pendVault := e.pendingVault
	hasTG := e.tg != nil
	e.mu.Unlock()

	curSnap := e.index.Snapshot()
	curVault := curSnap.Meta.Vault
	if curVault == nil {
		curVault = pendVault
	}

	var plain []byte
	var importedVault *crypto.VaultMeta
	if env.Encrypted {
		encrypted = true
		if password != "" && env.Vault != nil {
			mk, err = crypto.OpenVault(env.Vault, password)
			if err != nil {
				return 0, 0, true, err
			}
		}
		plain, importedVault, err = crypto.ParseIndexEnvelope(raw, mk)
		if err != nil {
			return 0, 0, true, err
		}
	} else {
		if curVault != nil {
			return 0, 0, false, fmt.Errorf("cannot import an unencrypted backup into an encrypted vault")
		}
		plain = env.Data
	}

	var imported index.Snapshot
	if err := json.Unmarshal(plain, &imported); err != nil {
		return 0, 0, encrypted, fmt.Errorf("corrupted backup payload: %w", err)
	}
	if imported.App != "cloudvault-drive" || imported.Version != 1 {
		return 0, 0, encrypted, fmt.Errorf("unsupported backup app/version: %s v%d", imported.App, imported.Version)
	}
	if importedVault == nil {
		importedVault = imported.Meta.Vault
	} else if imported.Meta.Vault == nil {
		v := *importedVault
		imported.Meta.Vault = &v
	}
	if curVault != nil && importedVault != nil && curVault.ID != "" && importedVault.ID != "" && curVault.ID != importedVault.ID {
		return 0, 0, encrypted, fmt.Errorf("backup belongs to a different encryption vault")
	}

	merged, _ := index.MergeSnapshots(nil, curSnap, imported)
	e.index.FromSnapshot(merged)
	if err := e.index.SaveNow(); err != nil {
		return 0, 0, encrypted, err
	}

	e.mu.Lock()
	if len(mk) == 32 && importedVault != nil && (importedVault.ID == "" || crypto.FingerprintMatches(mk, importedVault.ID)) {
		e.cfg.MasterKey = mk
		e.cfg.ClearUnreadable("masterKeyEnc")
		if e.tg != nil {
			e.tg.SetMasterKey(mk)
		}
		if curLocked {
			e.indexLocked = false
			e.pendingVault = nil
		}
		e.saveConfigLocked()
	}
	e.mu.Unlock()

	if hasTG {
		e.scheduleBackup()
	}
	st := e.index.Stats()
	e.Log(fmt.Sprintf("Imported metadata backup (%d files, %d folders%s).", st.Files, st.Dirs, map[bool]string{true: ", encrypted", false: ""}[encrypted]))
	e.emit()
	return st.Files, st.Dirs, encrypted, nil
}

// ---------- Encryption Vault ----------

func (e *Engine) EnableEncryption(ctx context.Context, password string) error {
	e.mu.Lock()
	if e.tg == nil {
		e.mu.Unlock()
		return fmt.Errorf("sign in to Telegram first")
	}
	e.mu.Unlock()
	_, _ = e.CheckRemoteChanges(ctx)
	meta := e.index.Meta()
	var mk []byte
	var err error
	e.mu.Lock()
	curMK := e.cfg.MasterKey
	e.mu.Unlock()

	if meta.Vault != nil && len(curMK) == 32 && password == "" {
		mk = curMK
	} else if meta.Vault != nil {
		mk, err = crypto.OpenVault(meta.Vault, password)
		if err != nil {
			return err
		}
	} else {
		var vault *crypto.VaultMeta
		mk, vault, err = crypto.CreateVault(password)
		if err != nil {
			return err
		}
		e.index.UpdateMeta(func(m *index.Meta) { m.Vault = vault })
		e.Log("Encryption vault created. Store your password safely — without it files and the encrypted index cannot be recovered.")
	}
	e.mu.Lock()
	e.cfg.MasterKey = mk
	e.cfg.EncryptUploads = true
	e.saveConfigLocked()
	if e.tg != nil {
		e.tg.SetMasterKey(mk)
	}
	e.mu.Unlock()
	e.Log("Encryption enabled for all new uploads and the remote index.")
	e.emit()
	go func() { _ = e.BackupNow(context.Background()) }()
	return nil
}

func (e *Engine) DisableEncryption() {
	e.mu.Lock()
	e.cfg.EncryptUploads = false
	e.saveConfigLocked()
	e.mu.Unlock()
	e.Log("Encryption disabled for new uploads (existing encrypted files still open).")
	e.emit()
}

func (e *Engine) UnlockEncryption(password string) error {
	e.mu.Lock()
	vault := e.pendingVault
	e.mu.Unlock()
	if vault == nil {
		vault = e.index.Meta().Vault
	}
	if vault == nil {
		return fmt.Errorf("no encryption vault exists in this account")
	}
	mk, err := crypto.OpenVault(vault, password)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.cfg.MasterKey = mk
	e.cfg.ClearUnreadable("masterKeyEnc")
	e.saveConfigLocked()
	if e.tg != nil {
		e.tg.SetMasterKey(mk)
	}
	wasLocked := e.indexLocked
	e.indexLocked = false
	e.pendingVault = nil
	c := e.tg
	e.mu.Unlock()
	if wasLocked && c != nil {
		e.loadIndex(context.Background(), c, false)
		if *e.cfg.AutoMount {
			go func() { _ = e.Mount("") }()
		}
	}
	e.Log("Encryption vault unlocked on this device.")
	e.emit()
	return nil
}

func (e *Engine) ChangeEncryptionPassword(current, next string) error {
	meta := e.index.Meta()
	if meta.Vault == nil {
		return fmt.Errorf("encryption is not initialized yet")
	}
	mk, err := crypto.OpenVault(meta.Vault, current)
	if err != nil {
		return err
	}
	newVault, err := crypto.WrapKey(mk, next)
	if err != nil {
		return err
	}
	e.index.UpdateMeta(func(m *index.Meta) { m.Vault = newVault })
	e.mu.Lock()
	e.cfg.MasterKey = mk
	e.saveConfigLocked()
	if e.tg != nil {
		e.tg.SetMasterKey(mk)
	}
	e.mu.Unlock()
	e.Log("Encryption password changed.")
	e.emit()
	go func() { _ = e.BackupNow(context.Background()) }()
	return nil
}

// ---------- WebDAV & Mount ----------

func (e *Engine) startWebDAV() error {
	e.mu.Lock()
	if e.webdav != nil {
		e.mu.Unlock()
		return nil
	}
	c := e.tg
	tok := e.webdavToken
	bu, bp := e.basicUser, e.basicPass
	e.mu.Unlock()

	srv := webdav.NewServer(e.index, c, tok, bu, bp, webdav.Hooks{
		MasterKey: func() []byte {
			e.mu.Lock()
			defer e.mu.Unlock()
			if e.cfg.EncryptUploads && len(e.cfg.MasterKey) == 32 {
				return e.cfg.MasterKey
			}
			return nil
		},
		CanReadCrypt: func() bool {
			e.mu.Lock()
			defer e.mu.Unlock()
			return len(e.cfg.MasterKey) == 32
		},
		ChannelFor:     e.folders.ChannelFor,
		OnCreateFolder: e.folders.OnCreateFolder,
		OnMove:         e.folders.OnMove,
		BeforeDelete:   e.folders.BeforeDelete,
		OnList: func(files []index.Node) {
			e.mu.Lock()
			tg := e.tg
			e.mu.Unlock()
			if tg != nil {
				tg.Prefetch(files)
			}
			e.thumbs.Prioritize(files)
		},
	}, e.Log, e.emit)
	port, err := srv.Listen(0)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.webdav = srv
	e.mu.Unlock()
	e.Log(fmt.Sprintf("Local WebDAV server listening on 127.0.0.1:%d", port))
	return nil
}

// Mount attaches the local WebDAV server via rclone + WinFsp/FUSE.
func (e *Engine) Mount(target string) error {
	e.mu.Lock()
	srv := e.webdav
	if srv == nil {
		e.mu.Unlock()
		return fmt.Errorf("sign in to Telegram first")
	}
	if e.mounter.Info() != nil {
		e.mu.Unlock()
		return nil
	}
	if runtime.GOOS == "windows" {
		if target != "" {
			e.cfg.Letter = strings.ToUpper(strings.TrimSuffix(target, ":"))
			e.saveConfigLocked()
		} else {
			free := mount.FreeLetters("")
			pref := e.cfg.Letter
			if pref == "" {
				pref = "T"
			}
			if !contains(free, pref) && len(free) > 0 {
				if contains(free, "T") {
					e.cfg.Letter = "T"
				} else {
					e.cfg.Letter = free[len(free)-1]
				}
				e.saveConfigLocked()
			}
		}
	} else if target != "" {
		e.cfg.MountPoint = target
		e.saveConfigLocked()
	}
	opts := mount.Options{
		Letter:      e.cfg.Letter,
		MountPoint:  e.cfg.MountPoint,
		Port:        srv.Port(),
		Token:       e.webdavToken,
		Label:       "CloudVault",
		CacheSizeGB: e.cfg.CacheSizeGB,
		UseCache:    e.cfg.UploadMode == "cache",
	}
	thumbsOn := *e.cfg.ThumbnailsEnabled
	cacheDir := e.mounter.CacheDir()
	e.mu.Unlock()

	info, err := e.mounter.Mount(context.Background(), opts)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.status = "mounted"
	e.mu.Unlock()
	if info.Mode == "rclone" && thumbsOn {
		e.thumbs.Start()
	}
	go e.cleanOldCache(cacheDir, opts.UseCache)
	e.Log(fmt.Sprintf("Mounted %s (%s mode).", info.Target, info.Mode))
	e.emit()
	return nil
}

func (e *Engine) cleanOldCache(cacheDir string, inUse bool) {
	keep := ""
	if inUse {
		vfs := filepath.Join(cacheDir, "vfs")
		entries, _ := os.ReadDir(vfs)
		var newest time.Time
		for _, de := range entries {
			if info, err := de.Info(); err == nil && info.ModTime().After(newest) {
				newest = info.ModTime()
				keep = de.Name()
			}
		}
	}
	del, bytes, kept := mount.CleanOldCache(cacheDir, keep)
	if del > 0 {
		e.Log(fmt.Sprintf("Freed %.1f MiB from %d old cache folder(s).", float64(bytes)/1048576.0, del))
	}
	if kept > 0 {
		e.Log(fmt.Sprintf("Kept %d old cache folder(s) with unfinished uploads.", kept))
	}
}

func (e *Engine) Unmount() error {
	e.thumbs.Stop()
	err := e.mounter.Unmount()
	e.mu.Lock()
	if e.status == "mounted" {
		e.status = "connected"
	}
	e.queueItems = nil
	e.mu.Unlock()
	e.Log("Drive unmounted.")
	e.emit()
	return err
}

func (e *Engine) CancelTransfer(id string) error {
	if strings.HasPrefix(id, "rc:") {
		rel := strings.TrimPrefix(id, "rc:")
		e.mu.Lock()
		srv := e.webdav
		e.mu.Unlock()
		if srv != nil {
			srv.CancelByPath("/" + rel)
		}
		if err := e.mounter.CancelQueued(rel); err != nil {
			return err
		}
		e.Log("Cancelled queued upload: " + rel)
		e.refreshQueue()
		return nil
	}
	e.mu.Lock()
	srv := e.webdav
	useCache := e.cfg.UploadMode == "cache"
	e.mu.Unlock()
	if srv == nil {
		return nil
	}
	p, ok := srv.Cancel(id)
	if !ok {
		return fmt.Errorf("transfer not found or not cancelable")
	}
	if useCache && e.mounter.HasRC() && p != "" {
		_ = e.mounter.CancelQueued(strings.TrimPrefix(p, "/"))
		e.refreshQueue()
	}
	return nil
}

func (e *Engine) refreshQueue() {
	if !e.mounter.HasRC() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	q, err := e.mounter.Queue(ctx)
	cancel()
	if err == nil {
		e.mu.Lock()
		e.queueItems = q
		e.mu.Unlock()
		e.emit()
	}
}

// ---------- Sync & Folders ----------

func (e *Engine) ListDialogs(ctx context.Context) ([]DialogView, error) {
	e.mu.Lock()
	c := e.tg
	e.mu.Unlock()
	if c == nil {
		return nil, fmt.Errorf("sign in to Telegram first")
	}
	dialogs, err := c.ListDialogs(ctx)
	if err != nil {
		return nil, err
	}
	meta := e.index.Meta()
	folderIDs := map[string]struct{}{}
	for _, f := range meta.Folders {
		if f != nil && f.Ref != nil {
			folderIDs[f.Ref.ID] = struct{}{}
		}
	}
	var savedChats map[string]*index.SyncChatMeta
	if meta.Sync != nil {
		savedChats = meta.Sync.Chats
	}
	var out []DialogView
	for _, d := range dialogs {
		if d.Ref.Type == "channel" {
			if _, isFolder := folderIDs[d.Ref.ID]; isFolder {
				continue
			}
			if d.Kind == "channel" && d.Creator && d.Private {
				continue
			}
		}
		sc := savedChats[d.Key]
		on := false
		synced := false
		if sc != nil {
			on = sc.On
			synced = sc.LastID > 0
		} else if len(savedChats) == 0 && (d.Kind == "saved" || d.Creator) {
			on = true
		}
		out = append(out, DialogView{
			DialogInfo: d,
			On:         on,
			Synced:     synced,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind == "saved" {
			return true
		}
		if out[j].Kind == "saved" {
			return false
		}
		return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
	})
	return out, nil
}

// DialogView enriches DialogInfo with sync toggle state.
type DialogView struct {
	storage.DialogInfo
	On     bool `json:"on"`
	Synced bool `json:"synced"`
}

// SaveSyncSettings updates conversation toggles and schedule.
type SyncUpdate struct {
	Chats             []DialogView `json:"chats"`
	Auto              *bool        `json:"auto"`
	Mode              *string      `json:"mode"`
	IntervalMin       *int         `json:"intervalMin"`
	Time              *string      `json:"time"`
	SortSavedChannels *bool        `json:"sortSavedChannels"`
}

func (e *Engine) SaveSyncSettings(u SyncUpdate) {
	e.mu.Lock()
	if u.Auto != nil {
		e.cfg.SyncAuto = u.Auto
	}
	if u.Mode != nil {
		if *u.Mode == "schedule" {
			e.cfg.SyncMode = "schedule"
		} else {
			e.cfg.SyncMode = "interval"
		}
	}
	if u.IntervalMin != nil {
		v := *u.IntervalMin
		if v < 5 {
			v = 5
		}
		if v > 1440 {
			v = 1440
		}
		e.cfg.SyncIntervalMin = v
	}
	if u.Time != nil && len(*u.Time) == 5 {
		e.cfg.SyncTime = *u.Time
	}
	if u.SortSavedChannels != nil {
		e.cfg.SortSavedChannels = *u.SortSavedChannels
	}
	e.saveConfigLocked()
	e.mu.Unlock()

	if len(u.Chats) > 0 {
		now := time.Now().UnixMilli()
		e.index.UpdateMeta(func(m *index.Meta) {
			if m.Sync == nil {
				m.Sync = &index.SyncMeta{}
			}
			if m.Sync.Chats == nil {
				m.Sync.Chats = map[string]*index.SyncChatMeta{}
			}
			for _, c := range u.Chats {
				old := m.Sync.Chats[c.Key]
				if old != nil && old.On == c.On && old.Title == c.Title {
					continue
				}
				if old == nil && !c.On {
					continue
				}
				next := &index.SyncChatMeta{Key: c.Key, Title: c.Title, Kind: c.Kind, Ref: c.Ref, On: c.On, At: now}
				if old != nil {
					next.LastID = old.LastID
					next.Synced = old.Synced
				}
				m.Sync.Chats[c.Key] = next
			}
		})
	}
	e.emit()
}

func (e *Engine) SyncNow() error {
	e.mu.Lock()
	if e.syncing || e.tg == nil {
		e.mu.Unlock()
		return nil
	}
	e.syncing = true
	ctx, cancel := context.WithCancel(context.Background())
	e.syncCancel = cancel
	c := e.tg
	e.mu.Unlock()
	e.emit()

	go func() {
		defer func() {
			e.mu.Lock()
			e.syncing = false
			e.syncProg = nil
			e.syncCancel = nil
			e.mu.Unlock()
			e.emit()
		}()
		_, _ = e.CheckRemoteChanges(ctx)
		_ = e.runFolderCycle(ctx, true)
		e.mu.Lock()
		sortSaved := e.cfg.SortSavedChannels
		e.mu.Unlock()

		meta := e.index.Meta()
		var chats []*index.SyncChatMeta
		if meta.Sync != nil {
			for _, ch := range meta.Sync.Chats {
				if ch != nil && ch.On {
					chats = append(chats, ch)
				}
			}
		}
		added := 0
		if len(chats) > 0 {
			e.Log(fmt.Sprintf("Synchronizing %d conversation(s)...", len(chats)))
			n, err := syncer.ImportChats(ctx, c, e.index, chats, e.Log, func(p syncer.Progress) {
				e.mu.Lock()
				cp := p
				e.syncProg = &cp
				e.mu.Unlock()
				e.emit()
			})
			if err != nil {
				e.Log("Sync error: " + storage.FormatError(err).Error())
				return
			}
			added = n
			e.Log(fmt.Sprintf("Sync complete: %d new file(s) linked under /Telegram.", n))
		}
		forwarded := 0
		if sortSaved {
			fwd, ferr := syncer.SortSavedToChannels(ctx, c, e.index, e.folders.ChannelFor, e.Log, func(p syncer.Progress) {
				e.mu.Lock()
				cp := p
				e.syncProg = &cp
				e.mu.Unlock()
				e.emit()
			})
			if ferr != nil && ctx.Err() == nil {
				msg := storage.FormatError(ferr).Error()
				if strings.HasPrefix(msg, "Sort saved (") {
					e.Log(msg)
				} else {
					e.Log("Sort saved error: " + msg)
				}
			}
			forwarded = fwd
			if forwarded > 0 {
				e.syncTelegramFolder(ctx)
			}
		}
		now := time.Now().UnixMilli()
		e.mu.Lock()
		e.lastAutoSync = now
		e.mu.Unlock()
		if added > 0 || forwarded > 0 {
			e.index.UpdateMeta(func(m *index.Meta) {
				if m.Sync == nil {
					m.Sync = &index.SyncMeta{}
				}
				m.Sync.Last = now
			})
		} else {
			e.index.UpdateMetaQuiet(func(m *index.Meta) {
				if m.Sync == nil {
					m.Sync = &index.SyncMeta{}
				}
				m.Sync.Last = now
			})
		}
	}()
	return nil
}

func (e *Engine) runFolderCycle(ctx context.Context, full bool) error {
	e.serialMu.Lock()
	defer e.serialMu.Unlock()
	meta := e.index.Meta()
	if !meta.FoldersMigrated {
		for _, n := range e.index.List("/") {
			if n.Type == "dir" {
				if top := e.folders.Top(n.Path); top != "" {
					e.folders.OnCreateFolder(top)
				}
			}
		}
		e.index.UpdateMeta(func(m *index.Meta) { m.FoldersMigrated = true })
	}
	_ = e.folders.ProcessPending(ctx)
	_ = e.folders.DetectChannels(ctx)
	_, _ = e.folders.ImportNew(ctx)

	e.mu.Lock()
	needRec := full || time.Since(e.lastRecon) >= 5*time.Minute
	if needRec {
		e.lastRecon = time.Now()
	}
	e.mu.Unlock()
	if needRec {
		_ = e.folders.ReconcileDeleted(ctx)
		_ = e.folders.ReconcileMainChannel(ctx)
	}
	e.syncTelegramFolder(ctx)
	e.emit()
	return nil
}

// syncTelegramFolder creates/updates the dedicated "CloudVault" chat folder tab in Telegram
// and optionally archives app-managed channels so they don't clutter "All Chats".
func (e *Engine) syncTelegramFolder(ctx context.Context) {
	e.mu.Lock()
	c := e.tg
	enabled := *e.cfg.TelegramFolder
	archive := *e.cfg.ArchiveChannels
	e.mu.Unlock()
	if c == nil || !enabled {
		return
	}
	meta := e.index.Meta()
	var refs []*config.ChatRef
	for _, f := range meta.Folders {
		if f != nil && f.Ref != nil && f.Ref.Type == "channel" {
			refs = append(refs, f.Ref)
		}
	}
	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := c.EnsureChatFolder(tctx, "CloudVault", refs, archive); err != nil {
		e.Log("Telegram folder sync warning: " + err.Error())
		return
	}
	e.mu.Lock()
	already := e.tgFolderReady
	e.tgFolderReady = true
	e.mu.Unlock()
	if !already {
		if archive {
			e.Log("Created/updated Telegram chat folder \"CloudVault\" and archived drive channels.")
		} else {
			e.Log("Created/updated Telegram chat folder \"CloudVault\".")
		}
	}
}

func (e *Engine) ReactivateFolder(key string) error {
	fm, err := e.folders.Reactivate(key)
	if err != nil {
		return err
	}
	e.Log(fmt.Sprintf("Folder %s restored (channel %q).", fm.Path, fm.Title))
	go func() { _ = e.runFolderCycle(context.Background(), false) }()
	return nil
}

func (e *Engine) ForgetFolder(key string) error {
	err := e.folders.Forget(key)
	e.emit()
	return err
}

func (e *Engine) nextSyncLocked(meta index.Meta) int64 {
	if !*e.cfg.SyncAuto {
		return 0
	}
	last := e.lastAutoSync
	if meta.Sync != nil && meta.Sync.Last > last {
		last = meta.Sync.Last
	}
	if e.cfg.SyncMode == "schedule" {
		parts := strings.Split(e.cfg.SyncTime, ":")
		var h, m int
		if len(parts) == 2 {
			_, _ = fmt.Sscanf(e.cfg.SyncTime, "%d:%d", &h, &m)
		}
		now := time.Now()
		target := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
		if last >= target.UnixMilli() || now.Sub(target) > 6*time.Hour {
			target = target.Add(24 * time.Hour)
		}
		return target.UnixMilli()
	}
	return last + int64(e.cfg.SyncIntervalMin)*60*1000
}

func (e *Engine) startTimers() {
	e.stopTimers()
	stopCh := make(chan struct{})
	e.mu.Lock()
	e.timersStop = stopCh
	e.mu.Unlock()

	go func() {
		remoteTick := time.NewTicker(60 * time.Second)
		folderTick := time.NewTicker(2 * time.Minute)
		syncTick := time.NewTicker(30 * time.Second)
		queueTick := time.NewTicker(2 * time.Second)
		defer remoteTick.Stop()
		defer folderTick.Stop()
		defer syncTick.Stop()
		defer queueTick.Stop()

		// Initial folder cycle soon after login.
		go func() {
			select {
			case <-time.After(8 * time.Second):
				_ = e.runFolderCycle(context.Background(), false)
			case <-stopCh:
			}
		}()

		for {
			select {
			case <-stopCh:
				return
			case <-remoteTick.C:
				e.mu.Lock()
				busy := e.syncing
				e.mu.Unlock()
				if !busy {
					_, _ = e.CheckRemoteChanges(context.Background())
				}
			case <-folderTick.C:
				e.mu.Lock()
				busy := e.syncing
				e.mu.Unlock()
				if !busy {
					_ = e.runFolderCycle(context.Background(), false)
				}
			case <-syncTick.C:
				e.mu.Lock()
				next := e.nextSyncLocked(e.index.Meta())
				busy := e.syncing
				e.mu.Unlock()
				if !busy && next > 0 && time.Now().UnixMilli() >= next {
					e.mu.Lock()
					e.lastAutoSync = time.Now().UnixMilli()
					e.mu.Unlock()
					_ = e.SyncNow()
				}
			case <-queueTick.C:
				e.refreshQueue()
			}
		}
	}()
}

func (e *Engine) stopTimers() {
	e.mu.Lock()
	ch := e.timersStop
	e.timersStop = nil
	e.mu.Unlock()
	if ch != nil {
		close(ch)
	}
}

// ---------- Settings, Cache, Updates, Lifecycle ----------

type SettingsPatch struct {
	AutoMount      *bool   `json:"autoMount"`
	AutoStart      *bool   `json:"autoStart"`
	UploadMode     *string `json:"uploadMode"`
	CacheSizeGB    *int    `json:"cacheSizeGB"`
	CacheDir       *string `json:"cacheDir"`
	PreviewCacheMB *int    `json:"previewCacheMB"`
	ThumbsEnabled   *bool   `json:"thumbsEnabled"`
	TelegramFolder  *bool   `json:"telegramFolder"`
	ArchiveChannels *bool   `json:"archiveChannels"`
	Language        *string `json:"language"`
	UpdateRepo     *string `json:"updateRepo"`
}

func (e *Engine) UpdateSettings(p SettingsPatch) (remountNeeded bool, err error) {
	e.mu.Lock()
	if p.AutoMount != nil {
		e.cfg.AutoMount = p.AutoMount
	}
	if p.AutoStart != nil && autostartSupported() {
		e.cfg.AutoStart = *p.AutoStart
		_ = setAutostart(*p.AutoStart)
	}
	if p.CacheSizeGB != nil {
		v := *p.CacheSizeGB
		if v < 1 {
			v = 1
		}
		if v > 500 {
			v = 500
		}
		e.cfg.CacheSizeGB = v
	}
	if p.UploadMode != nil {
		m := "direct"
		if *p.UploadMode == "cache" {
			m = "cache"
		}
		if e.cfg.UploadMode != m {
			e.cfg.UploadMode = m
			remountNeeded = true
		}
	}
	if p.CacheDir != nil {
		nd := strings.TrimSpace(*p.CacheDir)
		if info := e.mounter.Info(); info != nil && nd != "" {
			if runtime.GOOS == "windows" && strings.HasPrefix(strings.ToUpper(nd), info.Target+":") {
				e.mu.Unlock()
				return false, fmt.Errorf("cache folder cannot be inside the mounted drive")
			}
			if runtime.GOOS != "windows" && strings.HasPrefix(nd, info.Target) {
				e.mu.Unlock()
				return false, fmt.Errorf("cache folder cannot be inside the mounted drive")
			}
		}
		if nd != e.cfg.CacheDir {
			if nd != "" {
				if mkErr := os.MkdirAll(nd, 0o700); mkErr != nil {
					e.mu.Unlock()
					return false, mkErr
				}
			}
			e.cfg.CacheDir = nd
			eff := nd
			if eff == "" {
				eff = e.dataDir
			}
			e.mounter.SetCacheDir(filepath.Join(eff, "rclone-cache"))
			e.previews.Reconfigure(filepath.Join(eff, "previews"), int64(*e.cfg.PreviewCacheMB)*1024*1024)
			if e.cfg.UploadMode == "cache" {
				remountNeeded = true
			}
		}
	}
	if p.PreviewCacheMB != nil {
		mb := *p.PreviewCacheMB
		if mb < 0 {
			mb = 0
		}
		if mb > 100*1024 {
			mb = 100 * 1024
		}
		e.cfg.PreviewCacheMB = &mb
		eff := e.cfg.CacheDir
		if eff == "" {
			eff = e.dataDir
		}
		e.previews.Reconfigure(filepath.Join(eff, "previews"), int64(mb)*1024*1024)
	}
	if p.ThumbsEnabled != nil {
		e.cfg.ThumbnailsEnabled = p.ThumbsEnabled
		if !*p.ThumbsEnabled {
			e.thumbs.Stop()
		} else if info := e.mounter.Info(); info != nil && info.Mode == "rclone" {
			e.thumbs.Start()
		}
	}
	syncFolderNow := false
	if p.TelegramFolder != nil {
		e.cfg.TelegramFolder = p.TelegramFolder
		if *p.TelegramFolder {
			e.tgFolderReady = false
			syncFolderNow = true
		}
	}
	if p.ArchiveChannels != nil {
		e.cfg.ArchiveChannels = p.ArchiveChannels
		if *e.cfg.TelegramFolder {
			e.tgFolderReady = false
			syncFolderNow = true
		}
	}
	if p.Language != nil && (*p.Language == "ru" || *p.Language == "en") {
		e.cfg.Language = *p.Language
		e.cfg.LanguageSetting = *p.Language
	}
	if p.UpdateRepo != nil {
		e.cfg.UpdateRepo = strings.TrimSpace(*p.UpdateRepo)
	}
	e.saveConfigLocked()
	mounted := e.mounter.Info()
	apPrefs := appearance.Preferences{
		ThemeSetting:    e.cfg.ThemeSetting,
		MaterialSetting: e.cfg.MaterialSetting,
		LanguageSetting: e.cfg.LanguageSetting,
	}
	e.mu.Unlock()

	if p.Language != nil && e.appearance != nil {
		e.appearance.SetPrefs(apPrefs)
	}

	if syncFolderNow {
		go e.syncTelegramFolder(context.Background())
	}
	if remountNeeded && mounted != nil {
		target := mounted.Target
		_ = e.Unmount()
		if err := e.Mount(target); err != nil {
			return true, err
		}
	}
	e.emit()
	return remountNeeded, nil
}

func (e *Engine) ClearPreviews() {
	e.previews.Clear()
	e.Log("Preview read cache cleared.")
	e.emit()
}

func (e *Engine) InstallWinFsp() error {
	e.Log("Installing WinFsp driver...")
	if err := mount.InstallWinFsp(e.winfspMSI); err != nil {
		e.Log("WinFsp install failed: " + err.Error())
		return err
	}
	e.Log("WinFsp installed successfully.")
	if info := e.mounter.Info(); info != nil && info.Mode != "rclone" {
		target := info.Target
		_ = e.Unmount()
		return e.Mount(target)
	}
	e.emit()
	return nil
}

func (e *Engine) OpenDrive() error {
	info := e.mounter.Info()
	if info == nil {
		return fmt.Errorf("drive is not mounted")
	}
	return mount.OpenInExplorer(info.Target)
}

func (e *Engine) OpenDataDir() error {
	return mount.OpenInExplorer(e.dataDir)
}

// Appearance returns the current resolved, CSS-safe appearance snapshot.
func (e *Engine) Appearance() appearance.Resolved {
	return e.appearance.Resolve()
}

// ListThemes returns built-in presets and validated local theme.toml folders.
func (e *Engine) ListThemes() []appearance.ThemeInfo {
	return e.appearance.ListThemes()
}

// SetOnAppearanceChange registers a callback fired when look.json or appearance prefs change.
func (e *Engine) SetOnAppearanceChange(fn func(appearance.Resolved)) {
	e.mu.Lock()
	e.onAppearCB = fn
	e.mu.Unlock()
}

// UpdateAppearance saves user theme/material/language overrides and applies them live.
func (e *Engine) UpdateAppearance(prefs appearance.Preferences) appearance.Resolved {
	e.mu.Lock()
	cur := e.appearance.Prefs()
	if prefs.ThemeSetting == "" {
		prefs.ThemeSetting = cur.ThemeSetting
	}
	if prefs.MaterialSetting == "" {
		prefs.MaterialSetting = cur.MaterialSetting
	}
	if prefs.LanguageSetting == "" {
		prefs.LanguageSetting = cur.LanguageSetting
	}
	prefs.ThemeSetting = appearance.NormalizeThemeSetting(prefs.ThemeSetting)
	prefs.MaterialSetting = appearance.NormalizeMaterialSetting(prefs.MaterialSetting)
	prefs.LanguageSetting = appearance.NormalizeLanguageSetting(prefs.LanguageSetting)
	e.cfg.ThemeSetting = prefs.ThemeSetting
	e.cfg.MaterialSetting = prefs.MaterialSetting
	e.cfg.LanguageSetting = prefs.LanguageSetting
	if prefs.LanguageSetting == "en" || prefs.LanguageSetting == "ru" {
		e.cfg.Language = prefs.LanguageSetting
	}
	e.saveConfigLocked()
	e.mu.Unlock()
	return e.appearance.SetPrefs(prefs)
}

// OpenThemesDir ensures <dataDir>/themes exists and opens it in the system file manager.
func (e *Engine) OpenThemesDir() error {
	dir := e.appearance.ThemesDir()
	if dir == "" {
		return fmt.Errorf("themes directory unavailable")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return mount.OpenInExplorer(dir)
}

func (e *Engine) CheckUpdate(force bool) (updater.ReleaseInfo, error) {
	if e.addonMode {
		return updater.ReleaseInfo{Available: false, Current: AppVersion}, nil
	}
	e.mu.Lock()
	repo := e.cfg.UpdateRepo
	checkedAt := e.cfg.UpdateCheckedAt
	ignored := e.cfg.UpdateIgnored
	if force {
		ignored = ""
	}
	e.mu.Unlock()
	if repo == "" {
		return updater.ReleaseInfo{Available: false, Current: AppVersion}, nil
	}
	if force || updater.NeedsCheck(checkedAt, time.Now()) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		tag, url, err := updater.FetchLatest(ctx, repo)
		cancel()
		e.mu.Lock()
		e.cfg.UpdateCheckedAt = time.Now().UnixMilli()
		if err == nil {
			e.cfg.UpdateTag = tag
			e.cfg.UpdateURL = url
		}
		e.saveConfigLocked()
		e.mu.Unlock()
		if err != nil && force {
			return updater.ReleaseInfo{Available: false, Current: AppVersion}, err
		}
	}
	e.mu.Lock()
	res := updater.Evaluate(AppVersion, e.cfg.UpdateRepo, e.cfg.UpdateTag, e.cfg.UpdateURL, ignored)
	e.mu.Unlock()
	e.emit()
	return res, nil
}

func (e *Engine) IgnoreUpdate(version string) error {
	if _, ok := updater.ParseVersion(version); !ok {
		return fmt.Errorf("invalid version")
	}
	e.mu.Lock()
	e.cfg.UpdateIgnored = version
	e.saveConfigLocked()
	e.mu.Unlock()
	e.emit()
	return nil
}

func (e *Engine) UpdateURL() (string, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cfg.UpdateRepo == "" || e.cfg.UpdateURL == "" {
		return "", false
	}
	if !updater.AllowedReleaseURL(e.cfg.UpdateRepo, e.cfg.UpdateURL) {
		return "", false
	}
	return e.cfg.UpdateURL, true
}

func (e *Engine) Logout() error {
	e.Shutdown()
	e.mu.Lock()
	c := e.tg
	e.mu.Unlock()
	if c != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		_ = c.Connect(ctx)
		_ = c.Logout(ctx)
		cancel()
		c.Disconnect()
	}
	e.mu.Lock()
	e.cfg.Session = ""
	e.cfg.Channel = nil
	e.cfg.LastBackupMsgID = 0
	e.cfg.MasterKey = nil
	e.cfg.EncryptUploads = false
	e.cfg.ClearUnreadable("sessionEnc")
	e.cfg.ClearUnreadable("masterKeyEnc")
	e.saveConfigLocked()
	e.tg = nil
	e.user = nil
	e.indexLocked = false
	e.pendingVault = nil
	e.status = "disconnected"
	e.mu.Unlock()
	_ = os.Remove(filepath.Join(e.dataDir, "index.json"))
	_ = os.Remove(e.baseIndexPath())
	e.index.Reset()
	e.emit()
	return nil
}

// Shutdown cleanly stops timers, thumbnails, mount, index backups, WebDAV, and Telegram client.
func (e *Engine) Shutdown() {
	e.mu.Lock()
	e.shuttingDown = true
	e.mu.Unlock()
	if e.appearance != nil {
		e.appearance.Stop()
	}
	e.stopTimers()
	e.thumbs.Stop()
	e.CancelQR()
	e.StopReconnect()
	_ = e.mounter.Unmount()
	if e.index.Rev() > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = e.BackupNow(ctx)
		cancel()
	}
	_ = e.index.SaveNow()
	e.mu.Lock()
	srv := e.webdav
	e.webdav = nil
	c := e.tg
	if e.status == "mounted" {
		e.status = "connected"
	}
	e.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
	if c != nil {
		c.Disconnect()
	}
}

func normalizePhone(p string) string {
	s := strings.TrimSpace(p)
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if strings.HasPrefix(s, "00") && len(d) > 2 {
		d = d[2:]
	}
	if len(d) < 8 {
		return ""
	}
	return "+" + d
}

func contains(list []string, item string) bool {
	for _, s := range list {
		if s == item {
			return true
		}
	}
	return false
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
