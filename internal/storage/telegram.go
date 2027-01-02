package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"cloudvault/internal/cache"
	"cloudvault/internal/config"
	"cloudvault/internal/crypto"
	"cloudvault/internal/index"
)

const (
	ChannelTitle     = "CloudVault Drive"
	ChannelMark      = "#cloudvault-v1"
	FolderMark       = "#cloudvault-folder"
	IndexFileName    = "cloudvault-index.bin"
	readChunkSize       = 1024 * 1024      // 1 MiB (max aligned UploadGetFile limit)
	readParallel        = 4
	upPartSize          = 512 * 1024       // 512 KiB (max Telegram upload part)
	upBigThreshold      = 10 * 1024 * 1024 // > 10 MiB uses SaveBigFilePart
	upParallel          = 6
	maxFileDCEntries    = 4096
	getFileReqTimeout   = 18 * time.Second
	maxFGFloodWait      = 5 * time.Second
	maxTotalFGFloodWait = 15 * time.Second
	maxConcurrentGF     = 6
	maxPrefetchWorkers  = 1
)

var (
	prefetchFileRe = regexp.MustCompile(`(?i)\.(jpe?g|png|gif|webp|bmp|heic|tiff?|mp4|mkv|mov|avi|wmv|webm|m4v|3gp|mp3|m4a|flac|wav|ogg|opus|pdf|docx?|xlsx?|pptx?|exe|dll|epub|psd|zip|apk)$`)
	prefetchTailRe = regexp.MustCompile(`(?i)\.(mp4|mov|m4v|3gp|mkv|webm|avi|pdf|docx|xlsx|pptx|epub|zip|apk)$`)
	mimeExtMap     = map[string]string{
		"video/mp4": ".mp4", "video/quicktime": ".mov", "video/x-matroska": ".mkv", "video/webm": ".webm",
		"audio/mpeg": ".mp3", "audio/ogg": ".ogg", "audio/mp4": ".m4a", "audio/x-flac": ".flac", "audio/flac": ".flac",
		"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp",
		"application/pdf": ".pdf", "application/zip": ".zip", "application/vnd.android.package-archive": ".apk",
	}
)

// memSessionStorage persists gotd/td session bytes in memory and exposes them as base64.
type memSessionStorage struct {
	mu   sync.Mutex
	data []byte
}

func newMemSession(b64 string) *memSessionStorage {
	var raw []byte
	if b64 != "" {
		if d, err := base64.StdEncoding.DecodeString(b64); err == nil {
			raw = d
		}
	}
	return &memSessionStorage{data: raw}
}

func (m *memSessionStorage) LoadSession(_ context.Context) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.data) == 0 {
		return nil, session.ErrNotFound
	}
	cp := make([]byte, len(m.data))
	copy(cp, m.data)
	return cp, nil
}

func (m *memSessionStorage) StoreSession(_ context.Context, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(data))
	copy(cp, data)
	m.data = cp
	return nil
}

func (m *memSessionStorage) String() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.data) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(m.data)
}

type cachedMsg struct {
	msg *tg.Message
	at  time.Time
}

type prefetchTask struct {
	part   index.PartRef
	offset int64
	key    string
}

type dcFlight struct {
	done chan struct{}
	inv  tg.Invoker
	err  error
}

type chunkFlight struct {
	done chan struct{}
	data []byte
	err  error
}

// TelegramClient implements storage.Backend using gotd/td MTProto.
type TelegramClient struct {
	apiID    int
	apiHash  string
	sess     *memSessionStorage
	disp     tg.UpdateDispatcher
	client   *telegram.Client
	previews *cache.PreviewCache
	logFn    func(string)

	runCtx    context.Context
	cancelRun context.CancelFunc
	runDone   chan struct{}
	fgActive  atomic.Int64

	mu         sync.Mutex
	ready      bool
	mainPeer   *tg.InputPeerChannel
	mainChanID int64
	msgCache   map[string]cachedMsg
	peRegions  map[string]map[int64]struct{}
	masterKey  []byte
	phoneLogin *phoneState

	// DC invokers cached lazily for cross-DC media downloads (single-flight per dcID).
	dcMu       sync.Mutex
	dcClients  map[int]tg.Invoker
	dcInflight map[int]*dcFlight
	dcCreateFn func(ctx context.Context, dcID int) (tg.Invoker, error)
	fileDCs    map[string]int

	// Per-(previewKey, offset) single-flight shared by live reads and Prefetch.
	chunkMu       sync.Mutex
	chunkInflight map[string]*chunkFlight
	chunkFetchFn  func(ctx context.Context, part index.PartRef, offset int64, isPrefetch bool) ([]byte, error)
	getFileSem    chan struct{}

	// Optional hook invoked when Prefetch observes a smaller confirmed JPEG EOF.
	onPhotoSizeReconcile func(part index.PartRef, newSize int64)

	// Dialog list cache + single-flight guard to avoid Telegram FLOOD_WAIT bursts.
	dialogsMu       sync.Mutex
	dialogsCache    *dialogBundle
	dialogsAt       time.Time
	dialogsInflight chan struct{}

	prefMu      sync.Mutex
	prefQueue   []prefetchTask
	prefSeen    map[string]struct{}
	prefWorkers int
}

type phoneState struct {
	phone string
	hash  string
}

// NewTelegramClient prepares a gotd/td MTProto client without blocking on connect.
func NewTelegramClient(apiID int, apiHash, sessionB64 string, previews *cache.PreviewCache, logFn func(string)) *TelegramClient {
	if logFn == nil {
		logFn = func(string) {}
	}
	disp := tg.NewUpdateDispatcher()
	sess := newMemSession(sessionB64)
	client := telegram.NewClient(apiID, apiHash, telegram.Options{
		SessionStorage: sess,
		UpdateHandler:  disp,
		DC:             2,
		Device: telegram.DeviceConfig{
			DeviceModel:   "CloudVault Drive",
			SystemVersion: "Desktop",
			AppVersion:    "1.0.0",
			LangCode:      "en",
			SystemLangCode: "en",
		},
	})
	return &TelegramClient{
		apiID:         apiID,
		apiHash:       apiHash,
		sess:          sess,
		disp:          disp,
		client:        client,
		previews:      previews,
		logFn:         logFn,
		msgCache:      map[string]cachedMsg{},
		peRegions:     map[string]map[int64]struct{}{},
		dcClients:     map[int]tg.Invoker{},
		dcInflight:    map[int]*dcFlight{},
		fileDCs:       map[string]int{},
		chunkInflight: map[string]*chunkFlight{},
		getFileSem:    make(chan struct{}, maxConcurrentGF),
		prefSeen:      map[string]struct{}{},
	}
}

// SetOnPhotoSizeReconcile registers a callback fired when background Prefetch confirms
// a smaller real JPEG EOF size so PROPFIND matches before a client opens the file.
func (t *TelegramClient) SetOnPhotoSizeReconcile(fn func(part index.PartRef, newSize int64)) {
	t.mu.Lock()
	t.onPhotoSizeReconcile = fn
	t.mu.Unlock()
}

// Connect starts the gotd/td connection loop in the background and blocks until connected or err.
func (t *TelegramClient) Connect(ctx context.Context) error {
	t.mu.Lock()
	if t.ready {
		t.mu.Unlock()
		return nil
	}
	t.mu.Unlock()

	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	readyCh := make(chan error, 1)

	t.mu.Lock()
	t.runCtx = runCtx
	t.cancelRun = cancel
	t.runDone = done
	t.mu.Unlock()

	go func() {
		defer close(done)
		err := t.client.Run(runCtx, func(inner context.Context) error {
			t.mu.Lock()
			t.ready = true
			t.mu.Unlock()
			select {
			case readyCh <- nil:
			default:
			}
			<-inner.Done()
			t.mu.Lock()
			t.ready = false
			t.mu.Unlock()
			return nil
		})
		if err != nil && !errors.Is(err, context.Canceled) {
			select {
			case readyCh <- err:
			default:
			}
		}
	}()

	select {
	case err := <-readyCh:
		return err
	case <-ctx.Done():
		cancel()
		return ctx.Err()
	}
}

// Disconnect stops the MTProto connection loop cleanly.
func (t *TelegramClient) Disconnect() {
	t.mu.Lock()
	cancel := t.cancelRun
	done := t.runDone
	t.runCtx = nil
	t.cancelRun = nil
	t.runDone = nil
	t.ready = false
	t.mu.Unlock()
	t.dcMu.Lock()
	t.dcClients = map[int]tg.Invoker{}
	t.dcMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
}

// SessionString returns the current serialized session encoded as base64.
func (t *TelegramClient) SessionString() string {
	return t.sess.String()
}

// SetMasterKey sets or clears the unlocked AEAD master key.
func (t *TelegramClient) SetMasterKey(key []byte) {
	t.mu.Lock()
	if len(key) == 32 {
		cp := make([]byte, 32)
		copy(cp, key)
		t.masterKey = cp
	} else {
		t.masterKey = nil
	}
	t.mu.Unlock()
}

// ValidateAPIKey verifies api_id/api_hash against Telegram using auth.exportLoginToken.
// FormatError turns raw MTProto / timeout errors into concise user-friendly messages.
func FormatError(err error) error {
	if err == nil {
		return nil
	}
	if d, ok := tgerr.AsFloodWait(err); ok {
		return fmt.Errorf("Telegram rate limit (FLOOD_WAIT): wait %s and try again", d.Round(time.Second))
	}
	msg := err.Error()
	if strings.Contains(msg, "API_ID") {
		return fmt.Errorf("Telegram rejected this app key (API_ID_INVALID)")
	}
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "context deadline exceeded") {
		return fmt.Errorf("could not reach Telegram servers — check internet, VPN, or firewall")
	}
	return err
}

func validateAPIKeyOnDC(ctx context.Context, apiID int, apiHash string, dc int, timeout time.Duration) error {
	c := telegram.NewClient(apiID, apiHash, telegram.Options{
		SessionStorage: newMemSession(""),
		DC:             dc,
		Device: telegram.DeviceConfig{
			DeviceModel: "CloudVault Drive", SystemVersion: "Desktop", AppVersion: "1.0.0", LangCode: "en",
		},
	})
	vctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return c.Run(vctx, func(inner context.Context) error {
		_, err := c.API().AuthExportLoginToken(inner, &tg.AuthExportLoginTokenRequest{
			APIID:   apiID,
			APIHash: apiHash,
		})
		return err
	})
}

func ValidateAPIKey(ctx context.Context, apiID int, apiHash string) error {
	apiHash = strings.ToLower(strings.TrimSpace(apiHash))
	if apiID <= 0 {
		return fmt.Errorf("api_id must be a positive integer")
	}
	if len(apiHash) != 32 {
		return fmt.Errorf("api_hash must be 32 hexadecimal characters")
	}
	for _, r := range apiHash {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return fmt.Errorf("api_hash must be 32 hexadecimal characters")
		}
	}
	var lastErr error
	for _, dc := range []int{2, 4, 1, 5} {
		if ctx.Err() != nil {
			return FormatError(ctx.Err())
		}
		err := validateAPIKeyOnDC(ctx, apiID, apiHash, dc, 7*time.Second)
		if err == nil {
			return nil
		}
		lastErr = err
		if strings.Contains(err.Error(), "API_ID") {
			return FormatError(err)
		}
		if _, ok := tgerr.AsFloodWait(err); ok {
			return FormatError(err)
		}
	}
	return FormatError(lastErr)
}

// CheckSession checks whether the current MTProto session is still authorized.
// Returns (false, nil) only when Telegram explicitly revoked/invalidated the session.
func (t *TelegramClient) CheckSession(ctx context.Context) (bool, error) {
	_, err := t.client.API().UpdatesGetState(ctx)
	if err == nil {
		return true, nil
	}
	msg := err.Error()
	for _, tok := range []string{
		"AUTH_KEY_UNREGISTERED", "AUTH_KEY_INVALID", "SESSION_REVOKED",
		"SESSION_EXPIRED", "USER_DEACTIVATED", "AUTH_KEY_DUPLICATED",
	} {
		if strings.Contains(msg, tok) {
			return false, nil
		}
	}
	return false, err
}

// Me returns the signed-in Telegram account profile.
func (t *TelegramClient) Me(ctx context.Context) (*UserInfo, error) {
	u, err := t.client.Self(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	return &UserInfo{
		ID:       strconv.FormatInt(u.ID, 10),
		Name:     name,
		Username: u.Username,
		Phone:    u.Phone,
	}, nil
}

// QRLogin drives Telegram's native QR login flow. Returns (needPassword, error).
func (t *TelegramClient) QRLogin(ctx context.Context, onQR func(url string, expiresMs int64)) (bool, error) {
	loggedIn := qrlogin.OnLoginToken(t.disp)
	_, err := t.client.QR().Auth(ctx, loggedIn, func(_ context.Context, tok qrlogin.Token) error {
		onQR(tok.URL(), tok.Expires().UnixMilli())
		return nil
	})
	if err == nil {
		return false, nil
	}
	if errors.Is(err, auth.ErrPasswordAuthNeeded) || strings.Contains(err.Error(), "SESSION_PASSWORD_NEEDED") {
		return true, nil
	}
	return false, err
}

// SendCode sends a login code to phone.
func (t *TelegramClient) SendCode(ctx context.Context, phone string) (viaApp bool, err error) {
	res, err := t.client.API().AuthSendCode(ctx, &tg.AuthSendCodeRequest{
		PhoneNumber: phone,
		APIID:       t.apiID,
		APIHash:     t.apiHash,
		Settings:    tg.CodeSettings{},
	})
	if err != nil {
		return false, err
	}
	sc, ok := res.(*tg.AuthSentCode)
	if !ok {
		return false, fmt.Errorf("unexpected auth.sendCode response: %T", res)
	}
	t.mu.Lock()
	t.phoneLogin = &phoneState{phone: phone, hash: sc.PhoneCodeHash}
	t.mu.Unlock()
	_, isApp := sc.Type.(*tg.AuthSentCodeTypeApp)
	return isApp, nil
}

// SignIn submits the SMS/in-app verification code.
func (t *TelegramClient) SignIn(ctx context.Context, code string) (needPassword bool, err error) {
	t.mu.Lock()
	pl := t.phoneLogin
	t.mu.Unlock()
	if pl == nil {
		return false, fmt.Errorf("request a verification code first")
	}
	res, err := t.client.API().AuthSignIn(ctx, &tg.AuthSignInRequest{
		PhoneNumber:   pl.phone,
		PhoneCodeHash: pl.hash,
		PhoneCode:     strings.TrimSpace(code),
	})
	if err != nil {
		if strings.Contains(err.Error(), "SESSION_PASSWORD_NEEDED") {
			return true, nil
		}
		return false, err
	}
	if _, needSignUp := res.(*tg.AuthAuthorizationSignUpRequired); needSignUp {
		return false, fmt.Errorf("no Telegram account exists for this phone number")
	}
	return false, nil
}

// CheckPassword completes 2FA SRP verification.
func (t *TelegramClient) CheckPassword(ctx context.Context, password string) error {
	_, err := t.client.Auth().Password(ctx, password)
	return err
}

// Logout signs out from Telegram.
func (t *TelegramClient) Logout(ctx context.Context) error {
	_, err := t.client.API().AuthLogOut(ctx)
	return err
}

// EnsureChannel finds the existing #cloudvault-v1 storage channel or creates a new private broadcast channel.
func (t *TelegramClient) EnsureChannel(ctx context.Context, saved *config.ChatRef) (*config.ChatRef, bool, error) {
	if saved != nil && saved.ID != "" && saved.Hash != "" {
		id, err1 := strconv.ParseInt(saved.ID, 10, 64)
		hash, err2 := strconv.ParseInt(saved.Hash, 10, 64)
		if err1 == nil && err2 == nil {
			res, err := t.client.API().ChannelsGetChannels(ctx, []tg.InputChannelClass{
				&tg.InputChannel{ChannelID: id, AccessHash: hash},
			})
			if err == nil && res != nil {
				for _, ch := range res.GetChats() {
					if c, ok := ch.(*tg.Channel); ok && !c.Left {
						t.mu.Lock()
						t.mainPeer = &tg.InputPeerChannel{ChannelID: c.ID, AccessHash: c.AccessHash}
						t.mainChanID = c.ID
						t.mu.Unlock()
						return &config.ChatRef{Type: "channel", ID: saved.ID, Hash: saved.Hash, Title: c.Title}, false, nil
					}
				}
			}
			t.logFn("Saved storage channel unreachable; searching account dialogs...")
		}
	}

	// Scan dialogs for an existing marked channel created by this app.
	if dialogs, err := t.fetchDialogs(ctx); err == nil {
		for _, ch := range dialogs.channels {
			if !ch.Creator || ch.Left {
				continue
			}
			full, ferr := t.client.API().ChannelsGetFullChannel(ctx, &tg.InputChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash})
			if ferr != nil || full == nil {
				continue
			}
			if fc, ok := full.FullChat.(*tg.ChannelFull); ok && strings.Contains(fc.About, ChannelMark) {
				t.mu.Lock()
				t.mainPeer = &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
				t.mainChanID = ch.ID
				t.mu.Unlock()
				return &config.ChatRef{
					Type:  "channel",
					ID:    strconv.FormatInt(ch.ID, 10),
					Hash:  strconv.FormatInt(ch.AccessHash, 10),
					Title: ch.Title,
				}, false, nil
			}
		}
	}

	// Create a brand new private broadcast storage channel.
	upd, err := t.client.API().ChannelsCreateChannel(ctx, &tg.ChannelsCreateChannelRequest{
		Broadcast: true,
		Title:     ChannelTitle,
		About:     "CloudVault Drive storage. Do not delete messages here. " + ChannelMark,
	})
	if err != nil {
		return nil, false, err
	}
	ch, err := extractChannelFromUpdates(upd)
	if err != nil {
		return nil, false, err
	}
	t.mu.Lock()
	t.mainPeer = &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
	t.mainChanID = ch.ID
	t.mu.Unlock()
	return &config.ChatRef{
		Type:  "channel",
		ID:    strconv.FormatInt(ch.ID, 10),
		Hash:  strconv.FormatInt(ch.AccessHash, 10),
		Title: ch.Title,
	}, true, nil
}

// ---------- Streaming Upload (512 KiB parallel parts, optional chunked AEAD) ----------

type streamingUpload struct {
	t          *TelegramClient
	req        UploadRequest
	fileID     int64
	enc        *crypto.PartEncryptor
	knownSize  bool
	isBig      bool
	bigSet     bool
	totalParts int

	mu       sync.Mutex
	buf      []byte
	partIdx  int
	received int64
	sent     int64
	firstErr error
	ctx      context.Context
	cancel   context.CancelFunc
	sem      chan struct{}
	wg       sync.WaitGroup
}

func (t *TelegramClient) NewUpload(req UploadRequest) UploadStream {
	var idBuf [8]byte
	_, _ = rand.Read(idBuf[:])
	fileID := int64(binary.LittleEndian.Uint64(idBuf[:]) & 0x7FFFFFFFFFFFFFFF)
	if fileID == 0 {
		fileID = 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	u := &streamingUpload{
		t:         t,
		req:       req,
		fileID:    fileID,
		ctx:       ctx,
		cancel:    cancel,
		sem:       make(chan struct{}, upParallel),
		knownSize: req.TotalSize >= 0,
	}
	if len(req.MasterKey) == 32 {
		if enc, err := crypto.NewPartEncryptor(req.MasterKey); err == nil {
			u.enc = enc
		} else {
			u.firstErr = err
		}
	}
	if u.knownSize {
		wireSize := req.TotalSize
		if u.enc != nil {
			wireSize = crypto.CipherSizeFor(req.TotalSize)
		}
		u.isBig = wireSize > upBigThreshold
		u.bigSet = true
		u.totalParts = int((wireSize + upPartSize - 1) / upPartSize)
		if u.totalParts < 1 {
			u.totalParts = 1
		}
	}
	return u
}

func (u *streamingUpload) Write(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	u.mu.Lock()
	if u.firstErr != nil {
		err := u.firstErr
		u.mu.Unlock()
		return err
	}
	u.received += int64(len(p))
	enc := u.enc
	u.mu.Unlock()

	if enc != nil {
		frames, err := enc.Write(p)
		if err != nil {
			u.setErr(err)
			return err
		}
		for _, f := range frames {
			if err := u.appendWire(f); err != nil {
				return err
			}
		}
		return nil
	}
	return u.appendWire(p)
}

func (u *streamingUpload) appendWire(b []byte) error {
	u.mu.Lock()
	u.buf = append(u.buf, b...)
	if !u.bigSet && len(u.buf) > upBigThreshold {
		u.isBig = true
		u.bigSet = true
	}
	u.mu.Unlock()
	return u.flush(false)
}

func (u *streamingUpload) flush(final bool) error {
	for {
		if u.ctx.Err() != nil {
			return u.ctx.Err()
		}
		u.mu.Lock()
		if u.firstErr != nil {
			err := u.firstErr
			u.mu.Unlock()
			return err
		}
		ready := false
		if u.bigSet && len(u.buf) > 0 {
			if u.knownSize {
				ready = len(u.buf) >= upPartSize || final
			} else {
				ready = len(u.buf) > upPartSize
			}
		}
		if !ready {
			u.mu.Unlock()
			return nil
		}
		take := upPartSize
		if len(u.buf) < take {
			take = len(u.buf)
		}
		chunk := make([]byte, take)
		copy(chunk, u.buf[:take])
		u.buf = append([]byte(nil), u.buf[take:]...)
		idx := u.partIdx
		u.partIdx++
		isBig := u.isBig
		total := u.totalParts
		u.mu.Unlock()

		u.dispatchPart(idx, total, isBig, chunk)
	}
}

func (u *streamingUpload) dispatchPart(idx, total int, isBig bool, bytesData []byte) {
	u.wg.Add(1)
	select {
	case u.sem <- struct{}{}:
	case <-u.ctx.Done():
		u.wg.Done()
		u.setErr(u.ctx.Err())
		return
	}
	go func() {
		defer u.wg.Done()
		defer func() { <-u.sem }()
		for attempt := 0; ; attempt++ {
			if u.ctx.Err() != nil {
				u.setErr(u.ctx.Err())
				return
			}
			var err error
			if isBig {
				_, err = u.t.client.API().UploadSaveBigFilePart(u.ctx, &tg.UploadSaveBigFilePartRequest{
					FileID:         u.fileID,
					FilePart:       idx,
					FileTotalParts: total,
					Bytes:          bytesData,
				})
			} else {
				_, err = u.t.client.API().UploadSaveFilePart(u.ctx, &tg.UploadSaveFilePartRequest{
					FileID:   u.fileID,
					FilePart: idx,
					Bytes:    bytesData,
				})
			}
			if err == nil {
				u.mu.Lock()
				u.sent += int64(len(bytesData))
				sent := u.sent
				u.mu.Unlock()
				if u.req.OnProgress != nil {
					u.req.OnProgress(sent)
				}
				return
			}
			if d, ok := tgerr.AsFloodWait(err); ok {
				if d > 60*time.Second {
					d = 60 * time.Second
				}
				select {
				case <-time.After(d):
					continue
				case <-u.ctx.Done():
					return
				}
			}
			if attempt < 8 {
				select {
				case <-time.After(time.Duration(attempt+1) * time.Second):
					continue
				case <-u.ctx.Done():
					return
				}
			}
			u.setErr(err)
			return
		}
	}()
}

func (u *streamingUpload) setErr(err error) {
	u.mu.Lock()
	if u.firstErr == nil && err != nil {
		u.firstErr = err
	}
	u.mu.Unlock()
}

func (u *streamingUpload) Commit(ctx context.Context, caption string) (UploadResult, error) {
	var partCrypto *crypto.PartCrypto
	if u.enc != nil {
		lastFrame, meta, err := u.enc.Close()
		if err != nil {
			return UploadResult{}, err
		}
		partCrypto = meta
		if len(lastFrame) > 0 {
			if err := u.appendWire(lastFrame); err != nil {
				return UploadResult{}, err
			}
		}
	}
	u.mu.Lock()
	if !u.bigSet {
		u.isBig = false
		u.bigSet = true
	}
	u.mu.Unlock()

	if err := u.flush(true); err != nil {
		return UploadResult{}, err
	}
	u.wg.Wait()

	// For unknown totalSize, upload the final buffered chunk now that totalParts is known.
	u.mu.Lock()
	rem := u.buf
	u.buf = nil
	isBig := u.isBig
	idx := u.partIdx
	err := u.firstErr
	received := u.received
	u.mu.Unlock()
	if err != nil {
		return UploadResult{}, err
	}
	if !u.knownSize && len(rem) > 0 {
		total := idx + 1
		u.mu.Lock()
		u.partIdx++
		u.mu.Unlock()
		u.dispatchPart(idx, total, isBig, rem)
		u.wg.Wait()
		u.mu.Lock()
		err = u.firstErr
		u.mu.Unlock()
		if err != nil {
			return UploadResult{}, err
		}
	}
	if u.knownSize && received != u.req.TotalSize {
		return UploadResult{}, fmt.Errorf("incomplete upload (%d of %d bytes)", received, u.req.TotalSize)
	}
	if received == 0 {
		return UploadResult{}, fmt.Errorf("cannot upload empty file to Telegram")
	}

	u.mu.Lock()
	parts := u.partIdx
	u.mu.Unlock()
	if parts < 1 {
		parts = 1
	}

	var inputFile tg.InputFileClass
	if isBig {
		inputFile = &tg.InputFileBig{ID: u.fileID, Parts: parts, Name: u.req.Name}
	} else {
		inputFile = &tg.InputFile{ID: u.fileID, Parts: parts, Name: u.req.Name}
	}

	peer, err := u.t.peerFor(u.req.Ref)
	if err != nil {
		return UploadResult{}, err
	}
	if len([]rune(caption)) > 1000 {
		caption = string([]rune(caption)[:1000])
	}
	var rndBuf [8]byte
	_, _ = rand.Read(rndBuf[:])
	rndID := int64(binary.LittleEndian.Uint64(rndBuf[:]))

	upd, err := u.t.client.API().MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
		Peer:     peer,
		RandomID: rndID,
		Message:  caption,
		Media: &tg.InputMediaUploadedDocument{
			File:      inputFile,
			MimeType:  "application/octet-stream",
			ForceFile: true,
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: u.req.Name},
			},
		},
	})
	if err != nil {
		return UploadResult{}, err
	}
	msgID, msgObj := extractSentMessage(upd)
	if msgID == 0 {
		return UploadResult{}, fmt.Errorf("Telegram did not return uploaded message ID")
	}
	if msgObj != nil {
		tKey := refCacheKey(u.req.Ref, msgID)
		u.t.mu.Lock()
		u.t.msgCache[tKey] = cachedMsg{msg: msgObj, at: time.Now()}
		u.t.mu.Unlock()
	}
	return UploadResult{MsgID: msgID, PlainSize: received, Crypto: partCrypto}, nil
}

func (u *streamingUpload) Cancel() {
	u.cancel()
}

// ---------- Reading (HTTP Range + chunked AEAD authentication + preview cache) ----------

func (t *TelegramClient) ReadRange(ctx context.Context, part index.PartRef, start, end int64, fn func(chunk []byte) error) error {
	if end < start {
		return nil
	}
	t.fgActive.Add(1)
	defer t.fgActive.Add(-1)
	if part.Crypto == nil {
		return t.readRawRange(ctx, part, start, end, fn)
	}
	t.mu.Lock()
	mk := t.masterKey
	t.mu.Unlock()
	if len(mk) != 32 {
		return crypto.ErrVaultLocked
	}
	salt, err := crypto.DecodePartSalt(part.Crypto)
	if err != nil {
		return err
	}
	aead, err := crypto.DerivePartAEAD(mk, salt)
	if err != nil {
		return err
	}
	encStart, encEnd, firstChunk, lastChunk, err := crypto.EncryptedRangeFor(part.Crypto, start, end)
	if err != nil {
		return err
	}
	numChunks := crypto.NumChunksFor(part.Crypto.PlainSize)
	curChunk := firstChunk
	var frameBuf []byte
	emitChunk := func() error {
		expectedPlain := crypto.PlainChunkSize
		if curChunk == numChunks-1 {
			rem := part.Crypto.PlainSize - int64(curChunk)*crypto.PlainChunkSize
			if rem < expectedPlain {
				expectedPlain = rem
			}
		}
		frameLen := int(expectedPlain + crypto.TagSize)
		if len(frameBuf) < frameLen {
			return nil
		}
		frame := frameBuf[:frameLen]
		plain, derr := crypto.DecryptChunk(aead, salt, curChunk, curChunk == numChunks-1, frame)
		if derr != nil {
			return derr
		}
		frameBuf = frameBuf[frameLen:]
		chunkPlainStart := int64(curChunk) * crypto.PlainChunkSize
		s := start - chunkPlainStart
		if s < 0 {
			s = 0
		}
		e := end - chunkPlainStart + 1
		if e > int64(len(plain)) {
			e = int64(len(plain))
		}
		curChunk++
		if s < e {
			return fn(plain[s:e])
		}
		return nil
	}
	err = t.readRawRange(ctx, part, encStart, encEnd, func(raw []byte) error {
		frameBuf = append(frameBuf, raw...)
		for curChunk <= lastChunk {
			before := curChunk
			if cerr := emitChunk(); cerr != nil {
				return cerr
			}
			if curChunk == before {
				break
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if curChunk <= lastChunk {
		return crypto.ErrAuthFailed
	}
	return nil
}

func (t *TelegramClient) readRawRange(ctx context.Context, part index.PartRef, start, end int64, fn func(chunk []byte) error) error {
	return readRawRangeWith(ctx, part, start, end, t.fetchCachedChunk, fn)
}

func readRawRangeWith(
	ctx context.Context,
	part index.PartRef,
	start, end int64,
	fetchFn func(ctx context.Context, part index.PartRef, offset int64) ([]byte, error),
	fn func(chunk []byte) error,
) error {
	if end < start {
		return nil
	}
	first := (start / readChunkSize) * readChunkSize
	var offsets []int64
	for o := first; o <= end; o += readChunkSize {
		offsets = append(offsets, o)
	}
	type chunkRes struct {
		data []byte
		err  error
	}
	expected := end - start + 1
	var written int64
	prevChunkFull := false
	// Ramp from 1 to readParallel after the first chunk so Explorer icon bursts stay snappy.
	i := 0
	for i < len(offsets) {
		batchSize := 1
		if i > 0 {
			batchSize = readParallel
		}
		if i+batchSize > len(offsets) {
			batchSize = len(offsets) - i
		}
		batch := offsets[i : i+batchSize]
		results := make([]chunkRes, len(batch))
		var wg sync.WaitGroup
		for bi, off := range batch {
			wg.Add(1)
			go func(idx int, offset int64) {
				defer wg.Done()
				b, err := fetchFn(ctx, part, offset)
				results[idx] = chunkRes{data: b, err: err}
			}(bi, off)
		}
		wg.Wait()
		for bi, r := range results {
			if r.err != nil {
				return r.err
			}
			o := batch[bi]
			s := start - o
			if s < 0 {
				s = 0
			}
			e := end - o + 1
			if e > int64(len(r.data)) {
				e = int64(len(r.data))
			}
			if s < e {
				if err := fn(r.data[s:e]); err != nil {
					return err
				}
				written += e - s
			}
			if int64(len(r.data)) < readChunkSize {
				if written < expected {
					var confirmed int64
					if len(r.data) > 0 {
						confirmed = o + int64(len(r.data))
					} else if o > 0 && prevChunkFull {
						confirmed = o
					}
					return &ShortReadError{
						Offset:        o + int64(len(r.data)),
						ConfirmedSize: confirmed,
						Expected:      expected,
						Got:           written,
						PartSize:      part.Size,
						Thumb:         part.Thumb,
						EOF:           true,
					}
				}
				return nil
			}
			prevChunkFull = true
		}
		i += batchSize
	}
	if written < expected {
		return &ShortReadError{
			Offset:   end + 1,
			Expected: expected,
			Got:      written,
			PartSize: part.Size,
			Thumb:    part.Thumb,
		}
	}
	return nil
}

func (t *TelegramClient) previewKey(part index.PartRef) string {
	k := refCacheKey(part.Chat, part.MsgID)
	if part.Thumb != "" {
		k += ":" + part.Thumb
	}
	return k
}

func (t *TelegramClient) isCacheable(part index.PartRef, offset int64) bool {
	if t.previews == nil || !t.previews.Enabled() {
		return false
	}
	if offset == 0 {
		return true
	}
	wireSize := part.Size
	if part.Crypto != nil {
		wireSize = crypto.CipherSizeFor(part.Crypto.PlainSize)
	}
	if wireSize > 0 && offset == ((wireSize-1)/readChunkSize)*readChunkSize {
		return true
	}
	t.mu.Lock()
	offs := t.peRegions[t.previewKey(part)]
	_, ok := offs[offset]
	t.mu.Unlock()
	return ok
}

func (t *TelegramClient) notePERegion(part index.PartRef, plain0 []byte) []int64 {
	reg := ParsePEResourceRegion(plain0)
	if reg == nil {
		return nil
	}
	var offs []int64
	start := (reg.Offset / readChunkSize) * readChunkSize
	for o := start; o < reg.Offset+reg.Size && len(offs) < 6; o += readChunkSize {
		if o > 0 && (part.Size <= 0 || o < part.Size) {
			offs = append(offs, o)
		}
	}
	if len(offs) > 0 {
		pk := t.previewKey(part)
		t.mu.Lock()
		set := map[int64]struct{}{}
		for _, o := range offs {
			set[o] = struct{}{}
		}
		t.peRegions[pk] = set
		t.mu.Unlock()
	}
	return offs
}

const minAlignedChunk int64 = 4096

// alignedChunkLimit computes the largest valid Telegram upload.getFile limit
// (power-of-two multiple of 4 KiB dividing offset and <= remaining).
func alignedChunkLimit(offset, remaining int64) int {
	if offset < 0 || offset%minAlignedChunk != 0 || remaining <= 0 {
		return 0
	}
	limit := int64(readChunkSize)
	for limit >= minAlignedChunk {
		if limit <= remaining && offset%limit == 0 {
			return int(limit)
		}
		limit /= 2
	}
	// If remaining < 4096 at the very tail of the file, request 4096 (Telegram returns the short tail).
	if offset%minAlignedChunk == 0 {
		return int(minAlignedChunk)
	}
	return 0
}

func partWireSize(part index.PartRef) int64 {
	if part.Crypto != nil {
		return crypto.CipherSizeFor(part.Crypto.PlainSize)
	}
	return part.Size
}

func isCompleteChunk(offset int64, gotLen int, wireSize int64) bool {
	if gotLen >= readChunkSize {
		return true
	}
	if wireSize > 0 && offset+int64(gotLen) >= wireSize {
		return true
	}
	return false
}

func isCompleteJPEG(b []byte) bool {
	return len(b) >= 4 && b[0] == 0xFF && b[1] == 0xD8 && b[len(b)-2] == 0xFF && b[len(b)-1] == 0xD9
}

func isConfirmedShortJPEG(part index.PartRef, offset int64, data []byte, wireSize int64) bool {
	return offset == 0 &&
		part.Crypto == nil &&
		part.Thumb != "" &&
		int64(len(data)) > 0 &&
		int64(len(data)) < readChunkSize &&
		(wireSize <= 0 || int64(len(data)) < wireSize) &&
		isCompleteJPEG(data)
}

func floodWaitAction(d, totalWait time.Duration, _ bool) bool {
	if d > maxFGFloodWait {
		return false
	}
	if totalWait+d > maxTotalFGFloodWait {
		return false
	}
	return true
}

func (t *TelegramClient) fetchCachedChunk(ctx context.Context, part index.PartRef, offset int64) ([]byte, error) {
	return t.fetchCachedChunkMode(ctx, part, offset, false)
}

func (t *TelegramClient) fetchCachedChunkMode(ctx context.Context, part index.PartRef, offset int64, isPrefetch bool) ([]byte, error) {
	pk := t.previewKey(part)
	wireSize := partWireSize(part)
	flightKey := fmt.Sprintf("%s@%d", pk, offset)
	retried := false

	for {
		if t.previews != nil && t.previews.Enabled() {
			if cached := t.previews.Get(pk, offset); len(cached) > 0 && (isCompleteChunk(offset, len(cached), wireSize) || isConfirmedShortJPEG(part, offset, cached, wireSize)) {
				if offset == 0 && part.Crypto == nil {
					t.notePERegion(part, cached)
				}
				return cached, nil
			}
		}

		t.chunkMu.Lock()
		if fl, ok := t.chunkInflight[flightKey]; ok {
			t.chunkMu.Unlock()
			select {
			case <-fl.done:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			if fl.err != nil && errors.Is(fl.err, context.Canceled) && ctx.Err() == nil && !retried {
				retried = true
				continue
			}
			return fl.data, fl.err
		}
		fl := &chunkFlight{done: make(chan struct{})}
		if t.chunkInflight == nil {
			t.chunkInflight = map[string]*chunkFlight{}
		}
		t.chunkInflight[flightKey] = fl
		fetchFn := t.chunkFetchFn
		t.chunkMu.Unlock()

		var data []byte
		var err error
		func() {
			defer func() {
				fl.data = data
				fl.err = err
				t.chunkMu.Lock()
				delete(t.chunkInflight, flightKey)
				close(fl.done)
				t.chunkMu.Unlock()
			}()
			if fetchFn != nil {
				data, err = fetchFn(ctx, part, offset, isPrefetch)
			} else {
				data, err = t.getChunkMode(ctx, part, offset, isPrefetch)
			}
			if err != nil {
				return
			}
			if offset == 0 && part.Crypto == nil && t.previews != nil {
				t.notePERegion(part, data)
			}
			shortJPEG := isConfirmedShortJPEG(part, offset, data, wireSize)
			if t.isCacheable(part, offset) && (isCompleteChunk(offset, len(data), wireSize) || shortJPEG) {
				if shortJPEG {
					t.previews.Put(pk, offset, data)
				} else {
					go t.previews.Put(pk, offset, data)
				}
			}
		}()
		return data, err
	}
}

func (t *TelegramClient) acquireGetFile(ctx context.Context) error {
	if t.getFileSem == nil {
		return nil
	}
	select {
	case t.getFileSem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t *TelegramClient) releaseGetFile() {
	if t.getFileSem == nil {
		return
	}
	<-t.getFileSem
}

func (t *TelegramClient) evictDCInvoker(dcID int, bad tg.Invoker) {
	if dcID <= 0 || bad == nil {
		return
	}
	t.dcMu.Lock()
	if cur, ok := t.dcClients[dcID]; ok && cur == bad {
		delete(t.dcClients, dcID)
	}
	t.dcMu.Unlock()
}

func (t *TelegramClient) getChunk(ctx context.Context, part index.PartRef, offset int64) ([]byte, error) {
	return t.getChunkMode(ctx, part, offset, false)
}

func (t *TelegramClient) getChunkMode(ctx context.Context, part index.PartRef, offset int64, isPrefetch bool) ([]byte, error) {
	pk := t.previewKey(part)
	wireSize := partWireSize(part)
	refresh := false
	t.dcMu.Lock()
	dcID := t.fileDCs[pk]
	t.dcMu.Unlock()

	const maxAttempts = 3
	const maxRefreshes = 2
	const maxMigrates = 2
	var refreshes, migrates int
	var totalFloodWait time.Duration
	var buf []byte
	var lastErr error

	for attempt := 0; attempt < maxAttempts; {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		curOff := offset + int64(len(buf))
		rem := int64(readChunkSize - len(buf))
		if rem <= 0 {
			return buf, nil
		}
		limit := alignedChunkLimit(curOff, rem)
		if limit == 0 {
			return buf, nil
		}
		msgCtx, msgCancel := context.WithTimeout(ctx, getFileReqTimeout)
		msg, err := t.fetchMessage(msgCtx, part, refresh)
		msgCancel()
		if err != nil {
			return nil, err
		}
		refresh = false
		_, loc, err := mediaLocation(msg, part.Thumb)
		if err != nil {
			return nil, err
		}
		rawClient := t.client.API()
		var usedDCInv tg.Invoker
		if dcID > 0 {
			dcInv, derr := t.dcInvoker(ctx, dcID)
			if derr != nil {
				lastErr = derr
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				attempt++
				if attempt < maxAttempts {
					select {
					case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
						continue
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				return nil, derr
			}
			usedDCInv = dcInv
			rawClient = tg.NewClient(dcInv)
		}
		if err := t.acquireGetFile(ctx); err != nil {
			return nil, err
		}
		reqCtx, reqCancel := context.WithTimeout(ctx, getFileReqTimeout)
		res, err := rawClient.UploadGetFile(reqCtx, &tg.UploadGetFileRequest{
			Location: loc,
			Offset:   curOff,
			Limit:    limit,
		})
		reqCancel()
		t.releaseGetFile()
		if err == nil {
			f, ok := res.(*tg.UploadFile)
			if !ok {
				return nil, fmt.Errorf("unexpected upload.getFile response: %T", res)
			}
			if len(f.Bytes) == 0 {
				return buf, nil
			}
			buf = append(buf, f.Bytes...)
			if isCompleteChunk(offset, len(buf), wireSize) || len(f.Bytes)%int(minAlignedChunk) != 0 {
				return buf, nil
			}
			// Telegram returned a short aligned block mid-file; continue fetching the rest of this 1 MiB chunk.
			attempt = 0
			continue
		}
		lastErr = err
		if errors.Is(err, ErrNotFound) {
			return nil, err
		}
		em := err.Error()
		if strings.Contains(em, "FILE_REFERENCE") && refreshes < maxRefreshes {
			refreshes++
			refresh = true
			continue
		}
		if mig, ok := tgerr.AsType(err, "FILE_MIGRATE"); ok && migrates < maxMigrates {
			migrates++
			dcID = mig.Argument
			t.dcMu.Lock()
			if len(t.fileDCs) >= maxFileDCEntries {
				t.fileDCs = make(map[string]int, 64)
			}
			t.fileDCs[pk] = dcID
			t.dcMu.Unlock()
			continue
		}
		if d, ok := tgerr.AsFloodWait(err); ok {
			if !floodWaitAction(d, totalFloodWait, isPrefetch) {
				t.logFn(fmt.Sprintf("Fail-fast on FLOOD_WAIT %s (waited=%s, prefetch=%v, msg=%d, offset=%d)", d.Round(time.Second), totalFloodWait.Round(time.Second), isPrefetch, part.MsgID, offset))
				return nil, FormatError(err)
			}
			select {
			case <-time.After(d):
				totalFloodWait += d
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		var rpcErr *tgerr.Error
		if usedDCInv != nil && !errors.As(err, &rpcErr) && ctx.Err() == nil {
			t.logFn(fmt.Sprintf("DC %d transport error (evicting cached invoker): %v", dcID, err))
			t.evictDCInvoker(dcID, usedDCInv)
		}
		attempt++
		if attempt < maxAttempts {
			select {
			case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return nil, err
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("failed to download chunk at offset %d", offset)
}

func (t *TelegramClient) dcInvoker(ctx context.Context, dcID int) (tg.Invoker, error) {
	t.dcMu.Lock()
	if inv, ok := t.dcClients[dcID]; ok && inv != nil {
		t.dcMu.Unlock()
		return inv, nil
	}
	fl := t.dcInflight[dcID]
	if fl == nil {
		fl = &dcFlight{done: make(chan struct{})}
		if t.dcInflight == nil {
			t.dcInflight = map[int]*dcFlight{}
		}
		t.dcInflight[dcID] = fl
		createFn := t.dcCreateFn
		t.dcMu.Unlock()

		t.mu.Lock()
		baseCtx := t.runCtx
		t.mu.Unlock()
		if baseCtx == nil {
			baseCtx = context.Background()
		}
		go func() {
			dcCtx, cancel := context.WithTimeout(baseCtx, 20*time.Second)
			defer cancel()
			var inv tg.Invoker
			var err error
			defer func() {
				fl.inv = inv
				fl.err = err
				t.dcMu.Lock()
				if err == nil && inv != nil {
					if t.dcClients == nil {
						t.dcClients = map[int]tg.Invoker{}
					}
					t.dcClients[dcID] = inv
				} else {
					delete(t.dcClients, dcID)
				}
				delete(t.dcInflight, dcID)
				close(fl.done)
				t.dcMu.Unlock()
			}()
			if createFn != nil {
				inv, err = createFn(dcCtx, dcID)
			} else {
				inv, err = t.client.DC(dcCtx, dcID, 2)
			}
			if err == nil && inv == nil {
				err = fmt.Errorf("DC %d returned nil invoker", dcID)
			}
			if err != nil {
				t.logFn(fmt.Sprintf("DC %d connect failed: %v", dcID, err))
			}
		}()
	} else {
		t.dcMu.Unlock()
	}

	select {
	case <-fl.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if fl.err != nil {
		return nil, fl.err
	}
	if fl.inv == nil {
		return nil, fmt.Errorf("DC %d connect failed", dcID)
	}
	return fl.inv, nil
}

func (t *TelegramClient) fetchMessage(ctx context.Context, part index.PartRef, fresh bool) (*tg.Message, error) {
	ck := refCacheKey(part.Chat, part.MsgID)
	if !fresh {
		t.mu.Lock()
		c, ok := t.msgCache[ck]
		t.mu.Unlock()
		if ok && time.Since(c.at) < 30*time.Minute {
			return c.msg, nil
		}
	}
	msgs, err := t.getMessagesByIDs(ctx, part.Chat, []int{part.MsgID})
	if err != nil {
		return nil, err
	}
	if len(msgs) == 0 || msgs[0] == nil || msgs[0].Media == nil {
		return nil, ErrNotFound
	}
	t.mu.Lock()
	t.msgCache[ck] = cachedMsg{msg: msgs[0], at: time.Now()}
	t.mu.Unlock()
	return msgs[0], nil
}

func (t *TelegramClient) getMessagesByIDs(ctx context.Context, ref *config.ChatRef, ids []int) ([]*tg.Message, error) {
	inputIDs := make([]tg.InputMessageClass, len(ids))
	for i, id := range ids {
		inputIDs[i] = &tg.InputMessageID{ID: id}
	}
	var res tg.MessagesMessagesClass
	var err error
	if ref == nil || ref.Type == "channel" {
		var ch *tg.InputChannel
		if ref == nil {
			t.mu.Lock()
			mp := t.mainPeer
			t.mu.Unlock()
			if mp == nil {
				return nil, fmt.Errorf("main channel not initialized")
			}
			ch = &tg.InputChannel{ChannelID: mp.ChannelID, AccessHash: mp.AccessHash}
		} else {
			ch, err = parseInputChannel(ref)
			if err != nil {
				return nil, err
			}
		}
		res, err = t.client.API().ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
			Channel: ch,
			ID:      inputIDs,
		})
	} else {
		res, err = t.client.API().MessagesGetMessages(ctx, inputIDs)
	}
	if err != nil {
		return nil, err
	}
	byID := map[int]*tg.Message{}
	for _, mc := range extractMessages(res) {
		if m, ok := mc.(*tg.Message); ok {
			byID[m.ID] = m
		}
	}
	out := make([]*tg.Message, len(ids))
	for i, id := range ids {
		out[i] = byID[id]
	}
	return out, nil
}

// ---------- Prefetcher ----------

func (t *TelegramClient) Prefetch(files []index.Node) {
	if t.previews == nil || !t.previews.Enabled() {
		return
	}
	var fresh []prefetchTask
	t.prefMu.Lock()
	for i, f := range files {
		if i >= 250 {
			break
		}
		if len(f.Parts) == 0 || !prefetchFileRe.MatchString(f.Path) {
			continue
		}
		// Skip encrypted files for plaintext tail/PE offset heuristic (first encrypted chunk is still cached).
		p0 := f.Parts[0]
		pts := []prefetchTask{{part: p0, offset: 0, key: t.previewKey(p0) + "@0"}}
		last := f.Parts[len(f.Parts)-1]
		if p0.Crypto == nil && prefetchTailRe.MatchString(f.Path) && last.Size > readChunkSize {
			tailOff := ((last.Size - 1) / readChunkSize) * readChunkSize
			pts = append(pts, prefetchTask{part: last, offset: tailOff, key: fmt.Sprintf("%s@%d", t.previewKey(last), tailOff)})
		}
		for _, tk := range pts {
			if _, seen := t.prefSeen[tk.key]; seen {
				continue
			}
			t.prefSeen[tk.key] = struct{}{}
			fresh = append(fresh, tk)
		}
	}
	if len(fresh) == 0 {
		t.prefMu.Unlock()
		return
	}
	t.prefQueue = append(fresh, t.prefQueue...)
	if len(t.prefQueue) > 500 {
		t.prefQueue = t.prefQueue[:500]
	}
	t.prefMu.Unlock()
	t.startPrefetchWorkers()
}

func (t *TelegramClient) handlePrefetchResult(tk prefetchTask, data []byte) {
	if tk.offset != 0 || tk.part.Crypto != nil || len(data) == 0 {
		return
	}
	if isConfirmedShortJPEG(tk.part, tk.offset, data, partWireSize(tk.part)) {
		t.mu.Lock()
		fn := t.onPhotoSizeReconcile
		t.mu.Unlock()
		if fn != nil {
			fn(tk.part, int64(len(data)))
		}
		if t.previews != nil && t.previews.Enabled() {
			t.previews.Put(t.previewKey(tk.part), 0, data)
		}
	}
	extra := t.notePERegion(tk.part, data)
	if len(extra) > 0 {
		t.prefMu.Lock()
		for _, eo := range extra {
			ek := fmt.Sprintf("%s@%d", t.previewKey(tk.part), eo)
			if _, seen := t.prefSeen[ek]; !seen {
				t.prefSeen[ek] = struct{}{}
				t.prefQueue = append([]prefetchTask{{part: tk.part, offset: eo, key: ek}}, t.prefQueue...)
			}
		}
		t.prefMu.Unlock()
	}
}

func (t *TelegramClient) startPrefetchWorkers() {
	t.prefMu.Lock()
	defer t.prefMu.Unlock()
	for t.prefWorkers < maxPrefetchWorkers && len(t.prefQueue) > 0 {
		t.prefWorkers++
		go func() {
			for {
				for waited := 0; t.fgActive.Load() > 0 && waited < 34; waited++ {
					time.Sleep(150 * time.Millisecond)
				}
				if t.fgActive.Load() > 0 {
					continue
				}
				t.prefMu.Lock()
				if len(t.prefQueue) == 0 {
					t.prefWorkers--
					t.prefMu.Unlock()
					return
				}
				tk := t.prefQueue[0]
				t.prefQueue = t.prefQueue[1:]
				t.prefMu.Unlock()

				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				data, err := t.fetchCachedChunkMode(ctx, tk.part, tk.offset, true)
				cancel()
				if err == nil {
					t.handlePrefetchResult(tk, data)
				}
				t.prefMu.Lock()
				delete(t.prefSeen, tk.key)
				t.prefMu.Unlock()
			}
		}()
	}
}

// ---------- Delete, Channels, Forward, Sync ----------

func (t *TelegramClient) DeleteMessages(ctx context.Context, ids []int, ref *config.ChatRef) error {
	if len(ids) == 0 {
		return nil
	}
	if ref != nil && ref.Type != "channel" {
		return nil // never delete from user chats
	}
	var ch *tg.InputChannel
	var err error
	if ref == nil {
		t.mu.Lock()
		mp := t.mainPeer
		t.mu.Unlock()
		if mp == nil {
			return nil
		}
		ch = &tg.InputChannel{ChannelID: mp.ChannelID, AccessHash: mp.AccessHash}
	} else {
		ch, err = parseInputChannel(ref)
		if err != nil {
			return err
		}
	}
	for i := 0; i < len(ids); i += 100 {
		end := i + 100
		if end > len(ids) {
			end = len(ids)
		}
		slice := ids[i:end]
		_, err = t.client.API().ChannelsDeleteMessages(ctx, &tg.ChannelsDeleteMessagesRequest{
			Channel: ch,
			ID:      slice,
		})
		if err != nil {
			return err
		}
		t.mu.Lock()
		for _, id := range slice {
			delete(t.msgCache, refCacheKey(ref, id))
		}
		t.mu.Unlock()
	}
	return nil
}

func (t *TelegramClient) CreateChannel(ctx context.Context, title string) (*config.ChatRef, error) {
	if len([]rune(title)) > 128 {
		title = string([]rune(title)[:128])
	}
	upd, err := t.client.API().ChannelsCreateChannel(ctx, &tg.ChannelsCreateChannelRequest{
		Broadcast: true,
		Title:     title,
		About:     "CloudVault Drive folder. Files sent here appear inside your mounted drive. " + FolderMark,
	})
	if err != nil {
		return nil, err
	}
	ch, err := extractChannelFromUpdates(upd)
	if err != nil {
		return nil, err
	}
	t.InvalidateDialogsCache()
	return &config.ChatRef{
		Type: "channel",
		ID:   strconv.FormatInt(ch.ID, 10),
		Hash: strconv.FormatInt(ch.AccessHash, 10),
	}, nil
}

func (t *TelegramClient) RenameChannel(ctx context.Context, ref *config.ChatRef, title string) error {
	ch, err := parseInputChannel(ref)
	if err != nil {
		return err
	}
	if len([]rune(title)) > 128 {
		title = string([]rune(title)[:128])
	}
	_, err = t.client.API().ChannelsEditTitle(ctx, &tg.ChannelsEditTitleRequest{
		Channel: ch,
		Title:   title,
	})
	return err
}

func (t *TelegramClient) ForwardMessages(ctx context.Context, from *config.ChatRef, ids []int, to *config.ChatRef) ([]int, error) {
	fromPeer, err := t.peerFor(from)
	if err != nil {
		return nil, err
	}
	toPeer, err := t.peerFor(to)
	if err != nil {
		return nil, err
	}
	rnd := make([]int64, len(ids))
	for i := range ids {
		var b [8]byte
		_, _ = rand.Read(b[:])
		rnd[i] = int64(binary.LittleEndian.Uint64(b[:]))
	}
	upd, err := t.client.API().MessagesForwardMessages(ctx, &tg.MessagesForwardMessagesRequest{
		FromPeer:   fromPeer,
		ToPeer:     toPeer,
		ID:         ids,
		RandomID:   rnd,
		DropAuthor: true,
		Silent:     true,
	})
	if err != nil {
		return nil, err
	}
	return extractForwardedIDs(upd, rnd), nil
}

func (t *TelegramClient) MessagesExist(ctx context.Context, ref *config.ChatRef, ids []int) ([]bool, error) {
	msgs, err := t.getMessagesByIDs(ctx, ref, ids)
	if err != nil {
		return nil, err
	}
	out := make([]bool, len(ids))
	for i, m := range msgs {
		out[i] = m != nil && m.Media != nil
	}
	return out, nil
}

func (t *TelegramClient) ChannelExists(ctx context.Context, ref *config.ChatRef) bool {
	ch, err := parseInputChannel(ref)
	if err != nil {
		return false
	}
	res, err := t.client.API().ChannelsGetChannels(ctx, []tg.InputChannelClass{ch})
	if err != nil {
		em := err.Error()
		if strings.Contains(em, "CHANNEL_INVALID") || strings.Contains(em, "CHANNEL_PRIVATE") || strings.Contains(em, "CHANNEL_PUBLIC_GROUP_NA") {
			return false
		}
		return true
	}
	for _, c := range res.GetChats() {
		if chObj, ok := c.(*tg.Channel); ok && !chObj.Left {
			return true
		}
	}
	return false
}

func (t *TelegramClient) MyPrivateChannels(ctx context.Context) ([]DialogInfo, error) {
	t.mu.Lock()
	mainID := t.mainChanID
	t.mu.Unlock()
	d, err := t.fetchDialogs(ctx)
	if err != nil {
		return nil, FormatError(err)
	}
	var out []DialogInfo
	for _, ch := range d.channels {
		if !ch.Broadcast || !ch.Creator || ch.Username != "" || ch.Left || ch.ID == mainID {
			continue
		}
		idStr := strconv.FormatInt(ch.ID, 10)
		hashStr := strconv.FormatInt(ch.AccessHash, 10)
		out = append(out, DialogInfo{
			Key:     "c" + idStr,
			Title:   ch.Title,
			Kind:    "channel",
			Ref:     &config.ChatRef{Type: "channel", ID: idStr, Hash: hashStr},
			Creator: true,
			Private: true,
		})
	}
	return out, nil
}

func (t *TelegramClient) ListDialogs(ctx context.Context) ([]DialogInfo, error) {
	t.mu.Lock()
	mainID := t.mainChanID
	t.mu.Unlock()
	d, err := t.fetchDialogs(ctx)
	if err != nil {
		return nil, FormatError(err)
	}
	out := []DialogInfo{
		{Key: "self", Title: "Saved Messages", Kind: "saved", Ref: &config.ChatRef{Type: "self"}, Creator: true},
	}
	for _, ch := range d.channels {
		if ch.Left || ch.ID == mainID {
			continue
		}
		kind := "channel"
		if ch.Megagroup {
			kind = "group"
		}
		idStr := strconv.FormatInt(ch.ID, 10)
		hashStr := strconv.FormatInt(ch.AccessHash, 10)
		out = append(out, DialogInfo{
			Key:     "c" + idStr,
			Title:   ch.Title,
			Kind:    kind,
			Ref:     &config.ChatRef{Type: "channel", ID: idStr, Hash: hashStr},
			Creator: ch.Creator,
			Admin:   ch.AdminRights.Flags != 0,
			Private: ch.Username == "",
		})
	}
	for _, g := range d.chats {
		if g.Deactivated || g.Left {
			continue
		}
		idStr := strconv.FormatInt(g.ID, 10)
		out = append(out, DialogInfo{
			Key:     "g" + idStr,
			Title:   g.Title,
			Kind:    "group",
			Ref:     &config.ChatRef{Type: "chat", ID: idStr},
			Creator: g.Creator,
			Admin:   g.AdminRights.Flags != 0,
			Private: true,
		})
	}
	return out, nil
}

func (t *TelegramClient) ScanChannel(ctx context.Context, ref *config.ChatRef, minID int, fn func(ScannedMessage) error) error {
	return t.scanPeer(ctx, ref, minID, nil, true, fn)
}

func (t *TelegramClient) ScanMedia(ctx context.Context, ref *config.ChatRef, minID int, fn func(ScannedMessage) error) error {
	seen := map[int]struct{}{}
	filters := []tg.MessagesFilterClass{
		&tg.InputMessagesFilterPhotoVideo{},
		&tg.InputMessagesFilterDocument{},
		&tg.InputMessagesFilterMusic{},
	}
	for _, f := range filters {
		err := t.scanPeer(ctx, ref, minID, f, false, func(sm ScannedMessage) error {
			if _, dup := seen[sm.MsgID]; dup {
				return nil
			}
			seen[sm.MsgID] = struct{}{}
			return fn(sm)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (t *TelegramClient) scanPeer(ctx context.Context, ref *config.ChatRef, minID int, filter tg.MessagesFilterClass, includeShort bool, fn func(ScannedMessage) error) error {
	peer, err := t.peerFor(ref)
	if err != nil {
		return err
	}
	offsetID := 0
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var res tg.MessagesMessagesClass
		if filter != nil {
			res, err = t.client.API().MessagesSearch(ctx, &tg.MessagesSearchRequest{
				Peer:     peer,
				Filter:   filter,
				MinID:    minID,
				OffsetID: offsetID,
				Limit:    100,
			})
		} else {
			res, err = t.client.API().MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
				Peer:     peer,
				MinID:    minID,
				OffsetID: offsetID,
				Limit:    100,
			})
		}
		if err != nil {
			if d, ok := tgerr.AsFloodWait(err); ok {
				select {
				case <-time.After(d):
					continue
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return err
		}
		msgs := extractMessages(res)
		if len(msgs) == 0 {
			return nil
		}
		lowestID := offsetID
		for _, mc := range msgs {
			m, ok := mc.(*tg.Message)
			if !ok {
				continue
			}
			if lowestID == 0 || m.ID < lowestID {
				lowestID = m.ID
			}
			if m.Media == nil || m.ID <= minID {
				continue
			}
			info := extractMediaInfo(m, includeShort)
			if err := fn(ScannedMessage{MsgID: m.ID, Date: int64(m.Date), Caption: m.Message, Info: info}); err != nil {
				return err
			}
		}
		if len(msgs) < 100 || lowestID == 0 || lowestID == offsetID || lowestID <= minID {
			return nil
		}
		offsetID = lowestID
	}
}

// ---------- Index Backup & Restore ----------

func (t *TelegramClient) BackupIndex(ctx context.Context, payload []byte, rev int64) (int, error) {
	u := t.NewUpload(UploadRequest{Name: IndexFileName, TotalSize: int64(len(payload))})
	if err := u.Write(payload); err != nil {
		u.Cancel()
		return 0, err
	}
	res, err := u.Commit(ctx, fmt.Sprintf("%s index rev %d", ChannelMark, rev))
	if err != nil {
		return 0, err
	}
	peer, err := t.peerFor(nil)
	if err == nil {
		_, _ = t.client.API().MessagesUpdatePinnedMessage(ctx, &tg.MessagesUpdatePinnedMessageRequest{
			Peer:   peer,
			ID:     res.MsgID,
			Silent: true,
		})
	}
	return res.MsgID, nil
}

func (t *TelegramClient) FindLatestIndex(ctx context.Context, knownMsgID int) (*RemoteIndex, error) {
	peer, err := t.peerFor(nil)
	if err != nil {
		return nil, err
	}
	findBest := func(res tg.MessagesMessagesClass) *tg.Message {
		var best *tg.Message
		for _, mc := range extractMessages(res) {
			m, ok := mc.(*tg.Message)
			if !ok || m.Media == nil {
				continue
			}
			md, ok := m.Media.(*tg.MessageMediaDocument)
			if !ok {
				continue
			}
			doc, ok := md.Document.(*tg.Document)
			if !ok {
				continue
			}
			if docFileName(doc) != IndexFileName {
				continue
			}
			if best == nil || m.ID > best.ID {
				best = m
			}
		}
		return best
	}

	hist, err := t.client.API().MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: peer, Limit: 30})
	if err != nil {
		return nil, err
	}
	best := findBest(hist)
	if best == nil {
		if srch, serr := t.client.API().MessagesSearch(ctx, &tg.MessagesSearchRequest{
			Peer:   peer,
			Q:      IndexFileName,
			Filter: &tg.InputMessagesFilterDocument{},
			Limit:  30,
		}); serr == nil {
			best = findBest(srch)
		}
	}
	if best == nil {
		return nil, nil
	}
	if knownMsgID > 0 && best.ID <= knownMsgID {
		return &RemoteIndex{MsgID: best.ID, Unchanged: true}, nil
	}
	// Download index bytes using ReadRange.
	doc := best.Media.(*tg.MessageMediaDocument).Document.(*tg.Document)
	ck := refCacheKey(nil, best.ID)
	t.mu.Lock()
	t.msgCache[ck] = cachedMsg{msg: best, at: time.Now()}
	t.mu.Unlock()
	var buf bytes.Buffer
	err = t.readRawRange(ctx, index.PartRef{MsgID: best.ID, Size: doc.Size}, 0, doc.Size-1, func(chunk []byte) error {
		buf.Write(chunk)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &RemoteIndex{MsgID: best.ID, Raw: buf.Bytes()}, nil
}

// ---------- Helpers ----------

type dialogBundle struct {
	channels []*tg.Channel
	chats    []*tg.Chat
}

const dialogsCacheTTL = 60 * time.Second

// InvalidateDialogsCache forces the next fetchDialogs call to query Telegram.
func (t *TelegramClient) InvalidateDialogsCache() {
	t.dialogsMu.Lock()
	t.dialogsCache = nil
	t.dialogsAt = time.Time{}
	t.dialogsMu.Unlock()
}

func (t *TelegramClient) fetchDialogs(ctx context.Context) (*dialogBundle, error) {
	for {
		t.dialogsMu.Lock()
		if t.dialogsCache != nil && time.Since(t.dialogsAt) < dialogsCacheTTL {
			cached := t.dialogsCache
			t.dialogsMu.Unlock()
			return cached, nil
		}
		if wait := t.dialogsInflight; wait != nil {
			t.dialogsMu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, FormatError(ctx.Err())
			}
		}
		wait := make(chan struct{})
		t.dialogsInflight = wait
		t.dialogsMu.Unlock()

		bundle, err := t.fetchDialogsUncached(ctx)
		t.dialogsMu.Lock()
		if err == nil && bundle != nil {
			t.dialogsCache = bundle
			t.dialogsAt = time.Now()
		}
		t.dialogsInflight = nil
		close(wait)
		t.dialogsMu.Unlock()
		if err != nil {
			return nil, FormatError(err)
		}
		return bundle, nil
	}
}

func nextDialogOffset(dialogs []tg.DialogClass, users []tg.UserClass, chats []tg.ChatClass, msgs []tg.MessageClass) (offsetDate, offsetID int, offsetPeer tg.InputPeerClass, ok bool) {
	if len(dialogs) == 0 {
		return 0, 0, nil, false
	}
	last, isDlg := dialogs[len(dialogs)-1].(*tg.Dialog)
	if !isDlg || last.TopMessage <= 0 || last.Peer == nil {
		return 0, 0, nil, false
	}
	for _, mc := range msgs {
		switch m := mc.(type) {
		case *tg.Message:
			if m.ID == last.TopMessage {
				offsetDate = m.Date
			}
		case *tg.MessageService:
			if m.ID == last.TopMessage {
				offsetDate = m.Date
			}
		}
		if offsetDate > 0 {
			break
		}
	}
	if offsetDate <= 0 {
		return 0, 0, nil, false
	}
	switch p := last.Peer.(type) {
	case *tg.PeerUser:
		for _, uc := range users {
			if u, okU := uc.(*tg.User); okU && u.ID == p.UserID {
				offsetPeer = &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash}
				break
			}
		}
	case *tg.PeerChat:
		for _, cc := range chats {
			if g, okG := cc.(*tg.Chat); okG && g.ID == p.ChatID {
				offsetPeer = &tg.InputPeerChat{ChatID: g.ID}
				break
			}
		}
	case *tg.PeerChannel:
		for _, cc := range chats {
			if ch, okC := cc.(*tg.Channel); okC && ch.ID == p.ChannelID {
				offsetPeer = &tg.InputPeerChannel{ChannelID: ch.ID, AccessHash: ch.AccessHash}
				break
			}
		}
	}
	if offsetPeer == nil {
		return 0, 0, nil, false
	}
	return offsetDate, last.TopMessage, offsetPeer, true
}

func (t *TelegramClient) fetchDialogsUncached(ctx context.Context) (*dialogBundle, error) {
	bundle := &dialogBundle{}
	seenCh := map[int64]struct{}{}
	seenG := map[int64]struct{}{}
	// Query both main list (0) and archive (1) so archived CloudVault folder-channels stay tracked.
	for _, folderID := range []int{0, 1} {
		var offsetDate, offsetID int
		var offsetPeer tg.InputPeerClass = &tg.InputPeerEmpty{}
		for page := 0; page < 10; page++ {
			if page > 0 {
				select {
				case <-time.After(150 * time.Millisecond):
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			req := &tg.MessagesGetDialogsRequest{
				OffsetDate: offsetDate,
				OffsetID:   offsetID,
				OffsetPeer: offsetPeer,
				Limit:      100,
			}
			req.SetFolderID(folderID)
			res, err := t.client.API().MessagesGetDialogs(ctx, req)
			if err != nil {
				if folderID == 1 {
					break // non-fatal if archive fetch fails
				}
				return nil, err
			}
			var chats []tg.ChatClass
			var users []tg.UserClass
			var msgs []tg.MessageClass
			var dialogs []tg.DialogClass
			switch r := res.(type) {
			case *tg.MessagesDialogs:
				chats, users, msgs, dialogs = r.Chats, r.Users, r.Messages, r.Dialogs
			case *tg.MessagesDialogsSlice:
				chats, users, msgs, dialogs = r.Chats, r.Users, r.Messages, r.Dialogs
			}
			for _, c := range chats {
				switch obj := c.(type) {
				case *tg.Channel:
					if _, ok := seenCh[obj.ID]; !ok {
						seenCh[obj.ID] = struct{}{}
						bundle.channels = append(bundle.channels, obj)
					}
				case *tg.Chat:
					if _, ok := seenG[obj.ID]; !ok {
						seenG[obj.ID] = struct{}{}
						bundle.chats = append(bundle.chats, obj)
					}
				}
			}
			if len(dialogs) < 100 {
				break
			}
			nextDate, nextID, nextPeer, ok := nextDialogOffset(dialogs, users, chats, msgs)
			if !ok || (nextDate == offsetDate && nextID == offsetID) {
				break
			}
			if page == 9 {
				t.logFn(fmt.Sprintf("Dialog list hit 1000-dialog cap in folder %d — older chats may not appear.", folderID))
			}
			offsetDate, offsetID, offsetPeer = nextDate, nextID, nextPeer
		}
	}
	return bundle, nil
}

// EnsureChatFolder creates or updates a dedicated Telegram chat folder tab (dialog filter)
// containing the main storage channel and all linked folder channels.
// When archive is true, those app channels are also moved into Telegram's Archive (FolderID=1)
// so they don't clutter "All Chats" while remaining neatly grouped inside the dedicated tab.
func (t *TelegramClient) EnsureChatFolder(ctx context.Context, title string, extra []*config.ChatRef, archive bool) error {
	if runes := []rune(strings.TrimSpace(title)); len(runes) == 0 {
		title = "CloudVault"
	} else if len(runes) > 12 {
		title = string(runes[:12])
	}

	t.mu.Lock()
	mainPeer := t.mainPeer
	t.mu.Unlock()
	if mainPeer == nil {
		return nil
	}

	seen := map[int64]struct{}{}
	include := make([]tg.InputPeerClass, 0, 1+len(extra))
	addPeer := func(p *tg.InputPeerChannel) {
		if p == nil {
			return
		}
		if _, dup := seen[p.ChannelID]; dup {
			return
		}
		seen[p.ChannelID] = struct{}{}
		include = append(include, p)
	}
	addPeer(mainPeer)
	for _, ref := range extra {
		if ref == nil || ref.Type != "channel" {
			continue
		}
		if p, err := t.peerFor(ref); err == nil {
			if ch, ok := p.(*tg.InputPeerChannel); ok {
				addPeer(ch)
			}
		}
	}

	// Inspect existing Telegram chat folders to reuse or allocate a free ID (2..255).
	existingResp, err := t.client.API().MessagesGetDialogFilters(ctx)
	if err != nil {
		return err
	}
	usedIDs := map[int]struct{}{}
	var matched *tg.DialogFilter
	for _, fc := range existingResp.GetFilters() {
		f, ok := fc.(*tg.DialogFilter)
		if !ok {
			continue
		}
		usedIDs[f.ID] = struct{}{}
		if strings.EqualFold(f.Title.Text, title) {
			cp := *f
			matched = &cp
		}
	}

	var filterID int
	var pinned []tg.InputPeerClass
	if matched != nil {
		filterID = matched.ID
		pinned = matched.PinnedPeers
	} else {
		for cand := 2; cand <= 255; cand++ {
			if _, used := usedIDs[cand]; !used {
				filterID = cand
				break
			}
		}
		if filterID == 0 {
			return fmt.Errorf("no free Telegram chat folder IDs available")
		}
	}
	if pinned == nil {
		pinned = []tg.InputPeerClass{}
	}

	filter := &tg.DialogFilter{
		ID:              filterID,
		Title:           tg.TextWithEntities{Text: title},
		ExcludeArchived: false, // crucial so archived drive channels stay inside this tab
		PinnedPeers:     pinned,
		IncludePeers:    include,
		ExcludePeers:    []tg.InputPeerClass{},
	}
	filter.SetEmoticon("📁")

	req := &tg.MessagesUpdateDialogFilterRequest{ID: filterID}
	req.SetFilter(filter)
	if _, err := t.client.API().MessagesUpdateDialogFilter(ctx, req); err != nil {
		if strings.Contains(err.Error(), "DIALOG_FILTERS_TOO_MUCH") {
			return fmt.Errorf("Telegram chat folder limit reached (free tier allows 10 folders); delete an unused folder in Telegram to create %q", title)
		}
		return err
	}

	if archive && len(include) > 0 {
		folderPeers := make([]tg.InputFolderPeer, 0, len(include))
		for _, p := range include {
			folderPeers = append(folderPeers, tg.InputFolderPeer{Peer: p, FolderID: 1})
		}
		if _, err := t.client.API().FoldersEditPeerFolders(ctx, folderPeers); err != nil {
			t.logFn("Could not archive CloudVault channels: " + err.Error())
		}
	}
	return nil
}

func (t *TelegramClient) peerFor(ref *config.ChatRef) (tg.InputPeerClass, error) {
	if ref == nil {
		t.mu.Lock()
		mp := t.mainPeer
		t.mu.Unlock()
		if mp == nil {
			return nil, fmt.Errorf("main storage channel is not ready")
		}
		return mp, nil
	}
	switch ref.Type {
	case "self":
		return &tg.InputPeerSelf{}, nil
	case "channel":
		id, err1 := strconv.ParseInt(ref.ID, 10, 64)
		hash, err2 := strconv.ParseInt(ref.Hash, 10, 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("invalid channel reference")
		}
		return &tg.InputPeerChannel{ChannelID: id, AccessHash: hash}, nil
	case "chat":
		id, err := strconv.ParseInt(ref.ID, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid chat reference")
		}
		return &tg.InputPeerChat{ChatID: id}, nil
	case "user":
		id, err1 := strconv.ParseInt(ref.ID, 10, 64)
		hash, err2 := strconv.ParseInt(ref.Hash, 10, 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("invalid user reference")
		}
		return &tg.InputPeerUser{UserID: id, AccessHash: hash}, nil
	default:
		return nil, fmt.Errorf("unknown peer type: %s", ref.Type)
	}
}

func parseInputChannel(ref *config.ChatRef) (*tg.InputChannel, error) {
	id, err1 := strconv.ParseInt(ref.ID, 10, 64)
	hash, err2 := strconv.ParseInt(ref.Hash, 10, 64)
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("invalid channel reference")
	}
	return &tg.InputChannel{ChannelID: id, AccessHash: hash}, nil
}

func refCacheKey(ref *config.ChatRef, msgID int) string {
	if ref == nil {
		return fmt.Sprintf("main:%d", msgID)
	}
	return fmt.Sprintf("%s%s:%d", ref.Type, ref.ID, msgID)
}

func mediaLocation(msg *tg.Message, thumb string) (int, tg.InputFileLocationClass, error) {
	switch m := msg.Media.(type) {
	case *tg.MessageMediaDocument:
		doc, ok := m.Document.(*tg.Document)
		if !ok {
			return 0, nil, ErrNotFound
		}
		return doc.DCID, &tg.InputDocumentFileLocation{
			ID:            doc.ID,
			AccessHash:    doc.AccessHash,
			FileReference: doc.FileReference,
		}, nil
	case *tg.MessageMediaPhoto:
		ph, ok := m.Photo.(*tg.Photo)
		if !ok {
			return 0, nil, ErrNotFound
		}
		if thumb == "" {
			thumb, _ = largestPhotoSize(ph)
		}
		return ph.DCID, &tg.InputPhotoFileLocation{
			ID:            ph.ID,
			AccessHash:    ph.AccessHash,
			FileReference: ph.FileReference,
			ThumbSize:     thumb,
		}, nil
	default:
		return 0, nil, ErrNotFound
	}
}

// largestPhotoSize selects the highest-resolution Telegram photo size code.
// Note: PhotoSizeProgressive.Sizes holds Telegram's scan-size estimate and can occasionally
// exceed the exact byte length returned by upload.getFile; readRawRangeWith surfaces a
// ShortReadError with ConfirmedSize so WebDAV reconciles the index entry in place.
func largestPhotoSize(ph *tg.Photo) (string, int64) {
	bestType := "x"
	var bestSize int64
	for _, s := range ph.Sizes {
		switch sz := s.(type) {
		case *tg.PhotoSize:
			if int64(sz.Size) >= bestSize {
				bestSize = int64(sz.Size)
				bestType = sz.Type
			}
		case *tg.PhotoSizeProgressive:
			var maxS int64
			for _, v := range sz.Sizes {
				if int64(v) > maxS {
					maxS = int64(v)
				}
			}
			if maxS >= bestSize {
				bestSize = maxS
				bestType = sz.Type
			}
		}
	}
	return bestType, bestSize
}

func docFileName(doc *tg.Document) string {
	for _, a := range doc.Attributes {
		if fn, ok := a.(*tg.DocumentAttributeFilename); ok {
			return fn.FileName
		}
	}
	return ""
}

func extractMediaInfo(msg *tg.Message, includeShort bool) *MediaInfo {
	if msg.Media == nil {
		return nil
	}
	ts := time.Unix(int64(msg.Date), 0).Format("2006-01-02_150405")
	switch m := msg.Media.(type) {
	case *tg.MessageMediaPhoto:
		ph, ok := m.Photo.(*tg.Photo)
		if !ok {
			return nil
		}
		tType, sz := largestPhotoSize(ph)
		if sz == 0 {
			return nil
		}
		return &MediaInfo{
			Name:  fmt.Sprintf("photo_%s_%d.jpg", ts, msg.ID),
			Size:  sz,
			Mime:  "image/jpeg",
			Thumb: tType,
		}
	case *tg.MessageMediaDocument:
		doc, ok := m.Document.(*tg.Document)
		if !ok {
			return nil
		}
		var fileName string
		var isSticker, isAnim, isVoice, isRound, isVideo bool
		var performer, title string
		for _, a := range doc.Attributes {
			switch attr := a.(type) {
			case *tg.DocumentAttributeSticker:
				isSticker = true
			case *tg.DocumentAttributeAnimated:
				isAnim = true
			case *tg.DocumentAttributeAudio:
				if attr.Voice {
					isVoice = true
				}
				performer, title = attr.Performer, attr.Title
			case *tg.DocumentAttributeVideo:
				isVideo = true
				if attr.RoundMessage {
					isRound = true
				}
			case *tg.DocumentAttributeFilename:
				fileName = attr.FileName
			}
		}
		if isSticker || (!includeShort && (isAnim || isVoice || isRound)) {
			return nil
		}
		mime := strings.ToLower(strings.TrimSpace(strings.Split(doc.MimeType, ";")[0]))
		ext := mimeExtMap[mime]
		if fileName == "" && (performer != "" || title != "") {
			parts := []string{}
			if performer != "" {
				parts = append(parts, performer)
			}
			if title != "" {
				parts = append(parts, title)
			}
			if ext == "" {
				ext = ".mp3"
			}
			fileName = strings.Join(parts, " - ") + ext
		}
		if fileName == "" {
			kind := "file"
			switch {
			case isVideo:
				kind = "video"
			case isAnim:
				kind = "gif"
			case performer != "" || title != "" || strings.HasPrefix(mime, "audio/"):
				kind = "audio"
			}
			fileName = fmt.Sprintf("%s_%s_%d%s", kind, ts, msg.ID, ext)
		}
		return &MediaInfo{Name: fileName, Size: doc.Size, Mime: mime}
	default:
		return nil
	}
}

func extractMessages(res tg.MessagesMessagesClass) []tg.MessageClass {
	switch r := res.(type) {
	case *tg.MessagesMessages:
		return r.Messages
	case *tg.MessagesMessagesSlice:
		return r.Messages
	case *tg.MessagesChannelMessages:
		return r.Messages
	default:
		return nil
	}
}

func extractChannelFromUpdates(upd tg.UpdatesClass) (*tg.Channel, error) {
	var chats []tg.ChatClass
	switch u := upd.(type) {
	case *tg.Updates:
		chats = u.Chats
	case *tg.UpdatesCombined:
		chats = u.Chats
	}
	for _, c := range chats {
		if ch, ok := c.(*tg.Channel); ok {
			return ch, nil
		}
	}
	return nil, fmt.Errorf("channel not found in Telegram response")
}

func extractSentMessage(upd tg.UpdatesClass) (int, *tg.Message) {
	switch u := upd.(type) {
	case *tg.UpdateShortSentMessage:
		return u.ID, nil
	case *tg.Updates:
		for _, item := range u.Updates {
			if m, ok := item.(*tg.UpdateNewChannelMessage); ok {
				if msg, ok := m.Message.(*tg.Message); ok {
					return msg.ID, msg
				}
			}
			if m, ok := item.(*tg.UpdateNewMessage); ok {
				if msg, ok := m.Message.(*tg.Message); ok {
					return msg.ID, msg
				}
			}
		}
	case *tg.UpdatesCombined:
		for _, item := range u.Updates {
			if m, ok := item.(*tg.UpdateNewChannelMessage); ok {
				if msg, ok := m.Message.(*tg.Message); ok {
					return msg.ID, msg
				}
			}
			if m, ok := item.(*tg.UpdateNewMessage); ok {
				if msg, ok := m.Message.(*tg.Message); ok {
					return msg.ID, msg
				}
			}
		}
	}
	return 0, nil
}

func extractForwardedIDs(upd tg.UpdatesClass, rnd []int64) []int {
	var list []tg.UpdateClass
	switch u := upd.(type) {
	case *tg.Updates:
		list = u.Updates
	case *tg.UpdatesCombined:
		list = u.Updates
	}
	byRandom := make(map[int64]int, len(rnd))
	var seq []int
	for _, item := range list {
		switch u := item.(type) {
		case *tg.UpdateMessageID:
			if u.ID > 0 {
				byRandom[u.RandomID] = u.ID
			}
		case *tg.UpdateNewChannelMessage:
			if msg, ok := u.Message.(*tg.Message); ok && msg.ID > 0 {
				seq = append(seq, msg.ID)
			}
		case *tg.UpdateNewMessage:
			if msg, ok := u.Message.(*tg.Message); ok && msg.ID > 0 {
				seq = append(seq, msg.ID)
			}
		}
	}
	out := make([]int, len(rnd))
	if len(byRandom) > 0 {
		for i, r := range rnd {
			out[i] = byRandom[r]
		}
		return out
	}
	if len(rnd) == 1 && len(seq) == 1 {
		out[0] = seq[0]
	}
	return out
}

// Keep unused imports guard clean if needed.
var (
	_ = io.EOF
	_ = path.Ext
)
