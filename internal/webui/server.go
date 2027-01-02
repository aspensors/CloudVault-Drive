package webui

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"cloudvault/internal/appearance"
	"cloudvault/internal/config"
	"cloudvault/internal/crypto"
	"cloudvault/internal/engine"
)

//go:embed static/*
var staticFS embed.FS

const cookieName = "cv_session"

// Server serves the embedded local Web UI and JSON/SSE API over 127.0.0.1 only.
type Server struct {
	engine   *engine.Engine
	token    string
	port     int
	httpSrv  *http.Server
	quitCh   chan struct{}
	quitOnce sync.Once
}

var (
	openLogMu sync.RWMutex
	openLogFn func(string)
)

// SetOpenLogFunc sets an optional logger for OpenAppWindow / OpenExternalURL errors.
func SetOpenLogFunc(fn func(string)) {
	openLogMu.Lock()
	openLogFn = fn
	openLogMu.Unlock()
}

func logOpenMsg(msg string) {
	openLogMu.RLock()
	fn := openLogFn
	openLogMu.RUnlock()
	if fn != nil {
		fn(msg)
	}
	fmt.Fprintln(os.Stderr, msg)
}

// New constructs a loopback Web UI server protected by a fresh random session token.
func New(eng *engine.Engine) *Server {
	if eng != nil {
		SetOpenLogFunc(eng.Log)
	}
	return &Server{
		engine: eng,
		token:  config.RandomHex(24),
		quitCh: make(chan struct{}),
	}
}

// QuitCh is closed once when the UI requests a clean shutdown via POST /api/quit.
func (s *Server) QuitCh() <-chan struct{} {
	return s.quitCh
}

func (s *Server) requestQuit() {
	s.quitOnce.Do(func() {
		close(s.quitCh)
	})
}

// Start binds to 127.0.0.1:0 and begins serving requests.
func (s *Server) Start() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	s.port = ln.Addr().(*net.TCPAddr).Port
	mux := http.NewServeMux()
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		_ = ln.Close()
		return "", err
	}
	fileSrv := http.FileServer(http.FS(sub))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.securityHeaders(w)
		if r.URL.Path == "/" {
			if tok := r.URL.Query().Get("token"); tok != "" {
				if subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) == 1 {
					http.SetCookie(w, &http.Cookie{
						Name:     cookieName,
						Value:    s.token,
						Path:     "/",
						HttpOnly: true,
						SameSite: http.SameSiteStrictMode,
					})
					http.Redirect(w, r, "/", http.StatusSeeOther)
					return
				}
				http.Error(w, "invalid token", http.StatusForbidden)
				return
			}
			if !s.authorized(r) {
				http.Error(w, "unauthorized — open CloudVault Drive from the system tray icon", http.StatusForbidden)
				return
			}
		}
		fileSrv.ServeHTTP(w, r)
	})

	// SSE stream for live state updates
	mux.HandleFunc("/api/events", s.requireAPI(s.handleEvents))

	// State & read endpoints
	mux.HandleFunc("/api/state", s.requireAPI(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.engine.State())
	}))
	mux.HandleFunc("/api/dialogs", s.requireAPI(func(w http.ResponseWriter, r *http.Request) {
		list, err := s.engine.ListDialogs(r.Context())
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, list)
	}))
	mux.HandleFunc("/api/letters", s.requireAPI(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.engine.RefreshLetters())
	}))
	mux.HandleFunc("/api/appearance", s.requireAPI(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, s.engine.Appearance())
		case http.MethodPost:
			if !s.checkOrigin(r) {
				http.Error(w, "unauthorized", http.StatusForbidden)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			var prefs appearance.Preferences
			if err := json.NewDecoder(r.Body).Decode(&prefs); err != nil {
				writeErr(w, err)
				return
			}
			res := s.engine.UpdateAppearance(prefs)
			writeOK(w, res)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	mux.HandleFunc("/api/themes", s.requireAPI(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, s.engine.ListThemes())
	}))
	mux.HandleFunc("/api/themes/open", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		if err := s.engine.OpenThemesDir(); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/quit", s.requirePOST(func(w http.ResponseWriter, _ *http.Request) {
		writeOK(w, true)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		time.AfterFunc(80*time.Millisecond, s.requestQuit)
	}))

	// Action POST endpoints
	mux.HandleFunc("/api/key/save", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			APIID   int    `json:"apiId"`
			APIHash string `json:"apiHash"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		if err := s.engine.SetAPIKey(r.Context(), body.APIID, body.APIHash); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/key/clear", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		if err := s.engine.ClearAPIKey(); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/auth/qr/start", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		if err := s.engine.StartQR(); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/auth/qr/cancel", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		s.engine.CancelQR()
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/auth/reconnect/stop", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		s.engine.StopReconnect()
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/auth/phone/send", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Phone string `json:"phone"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		viaApp, err := s.engine.SendCode(r.Context(), body.Phone)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, map[string]bool{"viaApp": viaApp})
	}))
	mux.HandleFunc("/api/auth/phone/verify", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Code string `json:"code"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		needPW, err := s.engine.SignIn(r.Context(), body.Code)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, map[string]bool{"needPassword": needPW})
	}))
	mux.HandleFunc("/api/auth/password", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		if err := s.engine.CheckPassword(r.Context(), body.Password); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/auth/logout", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		if err := s.engine.Logout(); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/mount", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Target string `json:"target"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if err := s.engine.Mount(body.Target); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, s.engine.State())
	}))
	mux.HandleFunc("/api/unmount", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		if err := s.engine.Unmount(); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/open-drive", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		if err := s.engine.OpenDrive(); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/open-data", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		if err := s.engine.OpenDataDir(); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/install-winfsp", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		if err := s.engine.InstallWinFsp(); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/transfer/cancel", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		if err := s.engine.CancelTransfer(body.ID); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/backup", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		if err := s.engine.BackupNow(r.Context()); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/backup/export", s.requireAPI(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name, data, encrypted, err := s.engine.ExportMetadata()
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"ok":            false,
				"error":         err.Error(),
				"needsPassword": errors.Is(err, crypto.ErrVaultLocked),
			})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-CloudVault-Encrypted", fmt.Sprintf("%t", encrypted))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("/api/backup/import", s.requireAPI(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
		var body struct {
			Envelope string `json:"envelope"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		if strings.TrimSpace(body.Envelope) == "" {
			writeErr(w, fmt.Errorf("empty backup file"))
			return
		}
		files, dirs, encrypted, err := s.engine.ImportMetadata([]byte(body.Envelope), body.Password)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"ok":            false,
				"error":         err.Error(),
				"needsPassword": errors.Is(err, crypto.ErrVaultLocked),
			})
			return
		}
		writeOK(w, map[string]any{"files": files, "dirs": dirs, "encrypted": encrypted})
	}))
	mux.HandleFunc("/api/preflight/refresh", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		s.engine.RefreshPreflight()
		writeOK(w, s.engine.State().Preflight)
	}))
	mux.HandleFunc("/api/preflight/open", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Target string `json:"target"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		u, ok := preflightURL(body.Target)
		if !ok {
			writeErr(w, fmt.Errorf("unknown dependency target"))
			return
		}
		openBrowserURL(u)
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/sync/save", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body engine.SyncUpdate
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		s.engine.SaveSyncSettings(body)
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/sync/now", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		if err := s.engine.SyncNow(); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/sync/check-remote", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		changed, err := s.engine.CheckRemoteChanges(r.Context())
		if err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, map[string]bool{"changed": changed})
	}))
	mux.HandleFunc("/api/folder/reactivate", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Key string `json:"key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		if err := s.engine.ReactivateFolder(body.Key); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/folder/forget", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Key string `json:"key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		if err := s.engine.ForgetFolder(body.Key); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/settings", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var patch engine.SettingsPatch
		if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
			writeErr(w, err)
			return
		}
		remounted, err := s.engine.UpdateSettings(patch)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, map[string]bool{"remounted": remounted})
	}))
	mux.HandleFunc("/api/previews/clear", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		s.engine.ClearPreviews()
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/vault/enable", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		if err := s.engine.EnableEncryption(r.Context(), body.Password); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/vault/disable", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		s.engine.DisableEncryption()
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/vault/unlock", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		if err := s.engine.UnlockEncryption(body.Password); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/vault/change-password", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Current string `json:"current"`
			Next    string `json:"next"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		if err := s.engine.ChangeEncryptionPassword(body.Current, body.Next); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/update/check", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		info, err := s.engine.CheckUpdate(true)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, info)
	}))
	mux.HandleFunc("/api/update/ignore", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Version string `json:"version"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, err)
			return
		}
		if err := s.engine.IgnoreUpdate(body.Version); err != nil {
			writeErr(w, err)
			return
		}
		writeOK(w, true)
	}))
	mux.HandleFunc("/api/update/open", s.requirePOST(func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.engine.UpdateURL()
		if !ok {
			writeErr(w, fmt.Errorf("no valid release URL available"))
			return
		}
		openBrowserURL(u)
		writeOK(w, true)
	}))

	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	return fmt.Sprintf("http://127.0.0.1:%d/?token=%s", s.port, s.token), nil
}

// LaunchURL returns the tokenized URL for opening the dashboard.
func (s *Server) LaunchURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/?token=%s", s.port, s.token)
}

// Close shuts down the HTTP UI server.
func (s *Server) Close() {
	if s.httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.httpSrv.Shutdown(ctx)
	}
}

func (s *Server) securityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'")
}

func (s *Server) authorized(r *http.Request) bool {
	if tok := r.Header.Get("X-CloudVault-Token"); tok != "" {
		return subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) == 1
	}
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.token)) == 1
}

func (s *Server) checkOrigin(r *http.Request) bool {
	orig := r.Header.Get("Origin")
	if orig == "" {
		return true
	}
	allowed := fmt.Sprintf("http://127.0.0.1:%d", s.port)
	return strings.EqualFold(orig, allowed)
}

func (s *Server) requireAPI(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.securityHeaders(w)
		if !s.authorized(r) || !s.checkOrigin(r) {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		fn(w, r)
	}
}

func (s *Server) requirePOST(fn http.HandlerFunc) http.HandlerFunc {
	return s.requireAPI(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		fn(w, r)
	})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := s.engine.Subscribe()
	defer unsub()

	lastAppear := ""
	sendState := func() bool {
		st := s.engine.State()
		b, err := json.Marshal(st)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return false
		}
		if ab, aerr := json.Marshal(st.Appearance); aerr == nil {
			as := string(ab)
			if as != lastAppear {
				lastAppear = as
				if _, err := fmt.Fprintf(w, "event: appearance\ndata: %s\n\n", ab); err != nil {
					return false
				}
			}
		}
		flusher.Flush()
		return true
	}

	if !sendState() {
		return
	}
	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			if !sendState() {
				return
			}
		case <-keepAlive.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeOK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": data})
}

func writeErr(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
}

// OpenAppWindow tries to open the UI in a clean standalone app window (Edge/Chrome --app),
// falling back to the OS default browser.
func OpenAppWindow(targetURL string) {
	if runtime.GOOS == "windows" {
		for _, bin := range []string{"msedge", "chrome"} {
			if p, err := exec.LookPath(bin); err == nil {
				if err := exec.Command(p, "--app="+targetURL).Start(); err == nil {
					return
				}
			}
		}
		for _, full := range []string{
			`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		} {
			if err := exec.Command(full, "--app="+targetURL).Start(); err == nil {
				return
			}
		}
	}
	openBrowserURL(targetURL)
}

func preflightURL(target string) (string, bool) {
	switch target {
	case "rclone":
		return "https://rclone.org/downloads/", true
	case "winfsp":
		return "https://github.com/winfsp/winfsp/releases", true
	case "webview2":
		return "https://developer.microsoft.com/en-us/microsoft-edge/webview2/", true
	case "fuse":
		if runtime.GOOS == "darwin" {
			return "https://osxfuse.github.io/", true
		}
		return "https://github.com/libfuse/libfuse", true
	case "telegram":
		return "https://my.telegram.org", true
	default:
		return "", false
	}
}

func openBrowserURL(targetURL string) {
	openBrowserURLWith(runtime.GOOS, exec.LookPath, func(bin string, args ...string) error {
		return exec.Command(bin, args...).Start()
	}, targetURL)
}

func openBrowserURLWith(goos string, lookPath func(string) (string, error), startFn func(string, ...string) error, targetURL string) {
	switch goos {
	case "windows":
		if err := startFn("rundll32", "url.dll,FileProtocolHandler", targetURL); err != nil {
			logOpenMsg(fmt.Sprintf("Could not open browser window: %v — open manually: %s", err, targetURL))
		}
	case "darwin":
		if err := startFn("open", targetURL); err != nil {
			logOpenMsg(fmt.Sprintf("Could not open browser window via 'open': %v — open manually: %s", err, targetURL))
		}
	default:
		p, err := lookPath("xdg-open")
		if err != nil {
			logOpenMsg(fmt.Sprintf("xdg-open not found — open CloudVault Drive manually at: %s", targetURL))
			return
		}
		if err := startFn(p, targetURL); err != nil {
			logOpenMsg(fmt.Sprintf("Failed to launch xdg-open (%v) — open CloudVault Drive manually at: %s", err, targetURL))
		}
	}
}

// OpenExternalURL validates that targetURL is http/https and opens it in the OS default browser.
func OpenExternalURL(targetURL string) {
	u, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		logOpenMsg(fmt.Sprintf("Refused to open non-HTTP(S) external URL: %q", targetURL))
		return
	}
	openBrowserURL(u.String())
}
