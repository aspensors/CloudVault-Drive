package webdav

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"cloudvault/internal/config"
	"cloudvault/internal/crypto"
	"cloudvault/internal/index"
	"cloudvault/internal/storage"
)

const (
	// PartSize stays safely below Telegram's 2 GiB per-document limit.
	PartSize  int64 = 1900 * 1024 * 1024
	fakeTotal int64 = 1024 * 1024 * 1024 * 1024 * 1024 // 1 PiB virtual capacity
)

var (
	errCancelled    = errors.New("upload cancelled")
	rangeHeaderRe    = regexp.MustCompile(`^bytes=(\d*)-(\d*)$`)
	proppatchTagRe   = regexp.MustCompile(`<(?:[\w-]+:)?(Win32\w+|getlastmodified|[\w-]+)\s*(?:xmlns[^>]*)?>`)
	proppatchMTimeRe = regexp.MustCompile(`<(?:[\w-]+:)?(?:getlastmodified|Win32LastModifiedTime)(?:\s[^>]*)?>([^<]+)</`)
	fallbackMIMEMap = map[string]string{
		".txt": "text/plain", ".html": "text/html", ".json": "application/json",
		".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp",
		".mp4": "video/mp4", ".mkv": "video/x-matroska", ".mp3": "audio/mpeg", ".pdf": "application/pdf", ".zip": "application/zip",
	}
)

// Hooks integrates DriveServer with folder-channel binding, encryption, and preview prefetching.
type Hooks struct {
	MasterKey      func() []byte // non-nil when uploads should be encrypted
	CanReadCrypt   func() bool   // true when master key is unlocked
	ChannelFor     func(ctx context.Context, p string) (*config.ChatRef, error)
	OnCreateFolder func(p string)
	OnMove         func(from, to string, isCopy bool)
	BeforeDelete   func(p string) bool // true keeps Telegram messages intact
	OnList         func(files []index.Node)
}

// Transfer represents an active upload or download visible to the UI.
type Transfer struct {
	ID         string `json:"id"`
	Type       string `json:"type"` // "upload" | "download"
	Name       string `json:"name"`
	Path       string `json:"path,omitempty"`
	Done       int64  `json:"done"`
	Total      int64  `json:"total"`
	Started    int64  `json:"started"`
	Cancelable bool   `json:"cancelable"`

	cancelFn   func()
	lastNotify int64
}

// Server exposes IndexStore + storage.Backend over loopback WebDAV.
type Server struct {
	index      *index.Store
	storage    storage.Backend
	hooks      Hooks
	token      string
	basicUser  string
	basicPass  string
	logFn      func(string)
	onActivity func()

	mu          sync.Mutex
	httpSrv     *http.Server
	listener    net.Listener
	port        int
	active      map[string]*Transfer
	cancelled   map[string]int64 // path -> expiry ms
	cancelGrace time.Duration
	orphanGrace time.Duration
}

// NewServer creates a WebDAV server configured with random loopback credentials.
func NewServer(idx *index.Store, st storage.Backend, token, basicUser, basicPass string, hooks Hooks, logFn func(string), onActivity func()) *Server {
	if logFn == nil {
		logFn = func(string) {}
	}
	if onActivity == nil {
		onActivity = func() {}
	}
	return &Server{
		index:       idx,
		storage:     st,
		hooks:       hooks,
		token:       token,
		basicUser:   basicUser,
		basicPass:   basicPass,
		logFn:       logFn,
		onActivity:  onActivity,
		active:      map[string]*Transfer{},
		cancelled:   map[string]int64{},
		cancelGrace: 20 * time.Second,
		orphanGrace: 2 * time.Minute,
	}
}

// Listen binds strictly to 127.0.0.1 and starts serving WebDAV requests.
func (s *Server) Listen(port int) (int, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return 0, err
	}
	srv := &http.Server{
		Handler:           http.HandlerFunc(s.handle),
		ReadHeaderTimeout: 60 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	s.mu.Lock()
	s.listener = ln
	s.httpSrv = srv
	s.port = ln.Addr().(*net.TCPAddr).Port
	p := s.port
	s.mu.Unlock()
	go func() {
		_ = srv.Serve(ln)
	}()
	return p, nil
}

// Port returns the bound loopback TCP port.
func (s *Server) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

// Close gracefully stops the WebDAV server.
func (s *Server) Close() error {
	s.mu.Lock()
	srv := s.httpSrv
	s.httpSrv = nil
	s.mu.Unlock()
	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}

// Active returns snapshots of currently running transfers.
func (s *Server) Active() []Transfer {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Transfer, 0, len(s.active))
	for _, t := range s.active {
		cp := *t
		cp.cancelFn = nil
		out = append(out, cp)
	}
	return out
}

// Cancel aborts an active upload by transfer ID or path.
func (s *Server) Cancel(id string) (string, bool) {
	s.mu.Lock()
	t := s.active[id]
	if t == nil || t.cancelFn == nil {
		s.mu.Unlock()
		return "", false
	}
	fn := t.cancelFn
	p := t.Path
	s.mu.Unlock()
	fn()
	return p, true
}

// CancelByPath aborts any active upload targeting virtual path p.
func (s *Server) CancelByPath(p string) {
	norm := index.Norm(p)
	var fns []func()
	s.mu.Lock()
	for _, t := range s.active {
		if t.Type == "upload" && t.Path == norm && t.cancelFn != nil {
			fns = append(fns, t.cancelFn)
		}
	}
	s.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

func (s *Server) track(typ, name, fullPath string, total int64) *Transfer {
	idBuf := make([]byte, 4)
	_, _ = rand.Read(idBuf)
	t := &Transfer{
		ID:      hex.EncodeToString(idBuf),
		Type:    typ,
		Name:    name,
		Path:    fullPath,
		Total:   total,
		Started: time.Now().UnixMilli(),
	}
	s.mu.Lock()
	s.active[t.ID] = t
	s.mu.Unlock()
	s.onActivity()
	return t
}

func (s *Server) untrack(t *Transfer) {
	s.mu.Lock()
	delete(s.active, t.ID)
	s.mu.Unlock()
	s.onActivity()
}

func (s *Server) checkAuth(r *http.Request) bool {
	if s.token == "" && s.basicPass == "" {
		return true
	}
	auth := r.Header.Get("Authorization")
	if s.token != "" && strings.HasPrefix(auth, "Bearer ") {
		got := strings.TrimPrefix(auth, "Bearer ")
		return subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
	}
	if s.basicPass != "" {
		user, pass, ok := r.BasicAuth()
		if ok {
			uOK := subtle.ConstantTimeCompare([]byte(user), []byte(s.basicUser)) == 1
			pOK := subtle.ConstantTimeCompare([]byte(pass), []byte(s.basicPass)) == 1
			return uOK && pOK
		}
	}
	return false
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	if !s.checkAuth(r) {
		w.Header().Set("WWW-Authenticate", `Basic realm="CloudVault", Bearer`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	w.Header().Set("DAV", "1,2")
	w.Header().Set("MS-Author-Via", "DAV")
	p := index.Norm(r.URL.Path)

	var err error
	switch r.Method {
	case "OPTIONS":
		w.Header().Set("Allow", "OPTIONS, GET, HEAD, PUT, DELETE, PROPFIND, PROPPATCH, MKCOL, MOVE, COPY, LOCK, UNLOCK")
		w.WriteHeader(http.StatusOK)
	case "PROPFIND":
		err = s.propfind(w, r, p)
	case "PROPPATCH":
		err = s.proppatch(w, r, p)
	case "GET", "HEAD":
		err = s.get(w, r, p)
	case "PUT":
		err = s.put(w, r, p)
	case "DELETE":
		err = s.del(w, r, p)
	case "MKCOL":
		err = s.mkcol(w, r, p)
	case "MOVE", "COPY":
		err = s.moveCopy(w, r, p)
	case "LOCK":
		err = s.lock(w, r, p)
	case "UNLOCK":
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
	if err != nil {
		s.writeError(w, err)
	}
}

func (s *Server) writeError(w http.ResponseWriter, err error) {
	if errors.Is(err, errCancelled) {
		http.Error(w, "upload cancelled", 499)
		return
	}
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, index.ErrNotFound), errors.Is(err, storage.ErrNotFound):
		code = http.StatusNotFound
	case errors.Is(err, index.ErrExists):
		code = http.StatusPreconditionFailed
	case errors.Is(err, index.ErrIsDir):
		code = http.StatusMethodNotAllowed
	case errors.Is(err, index.ErrNotDir):
		code = http.StatusConflict
	case errors.Is(err, index.ErrDeleteRoot):
		code = http.StatusForbidden
	case errors.Is(err, index.ErrInvalidPath):
		code = http.StatusBadRequest
	case errors.Is(err, crypto.ErrVaultLocked):
		code = http.StatusForbidden
	}
	if code == http.StatusInternalServerError {
		s.logFn("WebDAV error: " + err.Error())
	}
	http.Error(w, err.Error(), code)
}

func parseByteRange(hdr string, size int64) (start, end int64, ok, unsatisfiable bool) {
	m := rangeHeaderRe.FindStringSubmatch(strings.TrimSpace(hdr))
	if m == nil || (m[1] == "" && m[2] == "") {
		return 0, size - 1, false, false
	}
	start, end = 0, size-1
	if m[1] == "" {
		n, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false, true
		}
		start = size - n
		if start < 0 {
			start = 0
		}
	} else {
		s, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || s < 0 {
			return 0, 0, false, true
		}
		start = s
		if m[2] != "" {
			e, err := strconv.ParseInt(m[2], 10, 64)
			if err != nil || e < 0 {
				return 0, 0, false, true
			}
			if e < size {
				end = e
			}
		}
	}
	if start >= size || start > end {
		return 0, 0, false, true
	}
	return start, end, true, false
}

func parseUploadMTime(h http.Header) int64 {
	if raw := strings.TrimSpace(h.Get("X-OC-Mtime")); raw != "" {
		if sec, err := strconv.ParseFloat(raw, 64); err == nil && sec > 0 && sec < 4102444800 {
			return int64(sec * 1000)
		}
	}
	if raw := strings.TrimSpace(h.Get("Last-Modified")); raw != "" {
		if t, err := http.ParseTime(raw); err == nil && t.UnixMilli() > 0 {
			return t.UnixMilli()
		}
	}
	return 0
}

func hrefOf(p string, isDir bool) string {
	segs := strings.Split(p, "/")
	for i, seg := range segs {
		segs[i] = url.PathEscape(seg)
	}
	enc := strings.Join(segs, "/")
	if isDir && !strings.HasSuffix(enc, "/") {
		enc += "/"
	}
	return enc
}

func xmlEsc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func mimeFor(p string) string {
	ext := strings.ToLower(path.Ext(p))
	if m, ok := fallbackMIMEMap[ext]; ok {
		return m
	}
	if m := mime.TypeByExtension(ext); m != "" {
		return m
	}
	return "application/octet-stream"
}

func etagFor(n *index.Node) string {
	var parts []string
	for _, pt := range n.Parts {
		parts = append(parts, pt.Tag())
	}
	return fmt.Sprintf(`"%s-%d"`, strings.Join(parts, "-"), n.Size)
}

func (s *Server) propXML(n *index.Node) string {
	isDir := n.Type == "dir"
	mtime := time.UnixMilli(n.MTime).UTC().Format(http.TimeFormat)
	ctime := time.UnixMilli(n.CTime).UTC().Format(time.RFC3339)
	name := index.BaseOf(n.Path)
	if n.Path == "/" {
		name = "CloudVault"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "<D:displayname>%s</D:displayname>", xmlEsc(name))
	fmt.Fprintf(&b, "<D:getlastmodified>%s</D:getlastmodified>", mtime)
	fmt.Fprintf(&b, "<D:creationdate>%s</D:creationdate>", ctime)
	if isDir {
		b.WriteString("<D:resourcetype><D:collection/></D:resourcetype>")
		if n.Path == "/" {
			used := s.index.Stats().Bytes
			fmt.Fprintf(&b, "<D:quota-used-bytes>%d</D:quota-used-bytes><D:quota-available-bytes>%d</D:quota-available-bytes>", used, fakeTotal-used)
		}
	} else {
		fmt.Fprintf(&b, "<D:resourcetype/><D:getcontentlength>%d</D:getcontentlength><D:getcontenttype>%s</D:getcontenttype><D:getetag>%s</D:getetag>",
			n.Size, xmlEsc(mimeFor(n.Path)), xmlEsc(etagFor(n)))
	}
	b.WriteString("<D:supportedlock><D:lockentry><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockentry></D:supportedlock>")
	return fmt.Sprintf("<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>",
		xmlEsc(hrefOf(n.Path, isDir)), b.String())
}

func (s *Server) propfind(w http.ResponseWriter, r *http.Request, p string) error {
	_, _ = io.Copy(io.Discard, r.Body)
	node := s.index.Get(p)
	if node == nil {
		return index.ErrNotFound
	}
	depth := 1
	if r.Header.Get("Depth") == "0" {
		depth = 0
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`)
	b.WriteString(s.propXML(node))
	if depth > 0 && node.Type == "dir" {
		children := s.index.List(p)
		var files []index.Node
		for i := range children {
			b.WriteString(s.propXML(&children[i]))
			if children[i].Type == "file" {
				files = append(files, children[i])
			}
		}
		if s.hooks.OnList != nil && len(files) > 0 {
			go s.hooks.OnList(files)
		}
	}
	b.WriteString("</D:multistatus>")
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = io.WriteString(w, b.String())
	return nil
}

func (s *Server) proppatch(w http.ResponseWriter, r *http.Request, p string) error {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	node := s.index.Get(p)
	if node == nil {
		return index.ErrNotFound
	}
	if m := proppatchMTimeRe.FindStringSubmatch(string(body)); m != nil {
		if t, err := http.ParseTime(strings.TrimSpace(m[1])); err == nil && t.UnixMilli() > 0 {
			s.index.SetMTime(p, t.UnixMilli())
		}
	}
	seen := map[string]struct{}{}
	var props strings.Builder
	for _, m := range proppatchTagRe.FindAllStringSubmatch(string(body), -1) {
		name := m[1]
		if name == "propertyupdate" || name == "set" || name == "prop" || name == "remove" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		fmt.Fprintf(&props, `<Z:%s xmlns:Z="urn:schemas-microsoft-com:"/>`, name)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
		xmlEsc(hrefOf(node.Path, node.Type == "dir")), props.String())
	return nil
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, p string) error {
	node := s.index.Get(p)
	if node == nil {
		return index.ErrNotFound
	}
	if node.Type == "dir" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method == "HEAD" {
			w.WriteHeader(http.StatusOK)
			return nil
		}
		var b strings.Builder
		fmt.Fprintf(&b, `<!doctype html><meta charset="utf-8"><h3>%s</h3><ul>`, xmlEsc(node.Path))
		for _, c := range s.index.List(p) {
			suffix := ""
			if c.Type == "dir" {
				suffix = "/"
			}
			fmt.Fprintf(&b, `<li><a href="%s">%s%s</a></li>`, xmlEsc(hrefOf(c.Path, c.Type == "dir")), xmlEsc(index.BaseOf(c.Path)), suffix)
		}
		b.WriteString("</ul>")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, b.String())
		return nil
	}

	// Refuse encrypted files early if the vault is locked.
	for _, pt := range node.Parts {
		if pt.Crypto != nil && s.hooks.CanReadCrypt != nil && !s.hooks.CanReadCrypt() {
			return crypto.ErrVaultLocked
		}
	}

	size := node.Size
	start, end := int64(0), size-1
	status := http.StatusOK
	if rng := r.Header.Get("Range"); rng != "" && size > 0 {
		rs, re, ok, unsat := parseByteRange(rng, size)
		if unsat {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return nil
		}
		if ok {
			start, end = rs, re
			status = http.StatusPartialContent
		}
	}

	contentLen := int64(0)
	if size > 0 {
		contentLen = end - start + 1
	}
	w.Header().Set("Content-Type", mimeFor(node.Path))
	w.Header().Set("Content-Length", strconv.FormatInt(contentLen, 10))
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Last-Modified", time.UnixMilli(node.MTime).UTC().Format(http.TimeFormat))
	w.Header().Set("ETag", etagFor(node))
	if status == http.StatusPartialContent {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	}
	w.WriteHeader(status)
	if r.Method == "HEAD" || size == 0 {
		return nil
	}

	tr := s.track("download", index.BaseOf(node.Path), node.Path, contentLen)
	defer s.untrack(tr)

	ctx := r.Context()
	rngHeader := r.Header.Get("Range")
	var written int64
	var lastPart index.PartRef
	var partStart int64
	for _, part := range node.Parts {
		if ctx.Err() != nil {
			return nil
		}
		partEnd := partStart + part.Size - 1
		if partEnd >= start && partStart <= end {
			lastPart = part
			ps := max64(start, partStart) - partStart
			pe := min64(end, partEnd) - partStart
			err := s.storage.ReadRange(ctx, part, ps, pe, func(chunk []byte) error {
				n, werr := w.Write(chunk)
				written += int64(n)
				if werr != nil {
					return werr
				}
				s.mu.Lock()
				tr.Done += int64(n)
				now := time.Now().UnixMilli()
				notify := now-tr.lastNotify > 800
				if notify {
					tr.lastNotify = now
				}
				s.mu.Unlock()
				if notify {
					s.onActivity()
				}
				return nil
			})
			if err != nil {
				var sre *storage.ShortReadError
				if errors.As(err, &sre) && sre.EOF && part.Thumb != "" && part.Crypto == nil && len(node.Parts) == 1 && sre.ConfirmedSize > 0 && sre.ConfirmedSize < part.Size {
					if s.index.UpdateSinglePartSize(node.Path, part, sre.ConfirmedSize) {
						s.logFn(fmt.Sprintf("Reconciled photo size for %s: %d -> %d bytes (confirmed Telegram EOF, thumb=%q)", node.Path, part.Size, sre.ConfirmedSize, part.Thumb))
					}
				}
				if errors.Is(err, storage.ErrNotFound) && ctx.Err() == nil {
					// Re-check directly against Telegram (uncached) so a transient MTProto error never wipes a file.
					exists, cerr := s.storage.MessagesExist(ctx, part.Chat, []int{part.MsgID})
					if cerr != nil || len(exists) != 1 || exists[0] {
						s.logFn(fmt.Sprintf("Skipping auto-remove for %s (message check inconclusive or still present: err=%v, exists=%v)", node.Path, cerr, exists))
						return nil
					}
					keep := false
					if s.hooks.BeforeDelete != nil {
						keep = s.hooks.BeforeDelete(node.Path)
					}
					if removed, remErr := s.index.Remove(node.Path); remErr == nil && !keep && len(removed) > 1 {
						go s.DeleteOrphans(removed, 0)
					}
					s.logFn("Removed missing file from index (confirmed deleted on Telegram): " + node.Path)
				} else if ctx.Err() == nil {
					s.logFn(fmt.Sprintf("Read failed for %s: %v (written=%d expected=%d status=%d range=%q partSize=%d thumb=%q)",
						node.Path, err, written, contentLen, status, rngHeader, part.Size, part.Thumb))
				}
				return nil // headers already sent
			}
		}
		partStart += part.Size
	}
	if written != contentLen && ctx.Err() == nil {
		s.logFn(fmt.Sprintf("Short read for %s: written=%d expected=%d status=%d range=%q partSize=%d thumb=%q",
			node.Path, written, contentLen, status, rngHeader, lastPart.Size, lastPart.Thumb))
	}
	return nil
}

func (s *Server) put(w http.ResponseWriter, r *http.Request, p string) error {
	if p == "/" {
		return index.ErrIsDir
	}
	// One-shot refusal for rclone retry right after user cancelled an upload.
	s.mu.Lock()
	exp, wasCancelled := s.cancelled[p]
	if wasCancelled {
		delete(s.cancelled, p)
	}
	s.mu.Unlock()
	if wasCancelled && exp > time.Now().UnixMilli() {
		_, _ = io.Copy(io.Discard, r.Body)
		s.logFn("Upload cancelled (retry refused): " + p)
		w.Header().Set("Connection", "close")
		http.Error(w, "upload cancelled", http.StatusForbidden)
		return nil
	}

	parent := s.index.Get(index.ParentOf(p))
	if parent == nil || parent.Type != "dir" {
		if _, err := s.index.MkdirAll(index.ParentOf(p)); err == nil {
			parent = s.index.Get(index.ParentOf(p))
			s.logFn("Created missing folder for upload: " + index.ParentOf(p))
		}
	}
	if parent == nil || parent.Type != "dir" {
		return index.ErrNotDir
	}
	existing := s.index.Get(p)
	if existing != nil && existing.Type == "dir" {
		return index.ErrIsDir
	}

	totalSize := int64(-1)
	if r.ContentLength >= 0 {
		totalSize = r.ContentLength
	}
	var totalParts int
	if totalSize >= 0 {
		totalParts = int((totalSize + PartSize - 1) / PartSize)
		if totalParts == 0 {
			totalParts = 1
		}
	}

	var masterKey []byte
	if s.hooks.MasterKey != nil {
		masterKey = s.hooks.MasterKey()
	}

	tr := s.track("upload", index.BaseOf(p), p, max64(totalSize, 0))
	tr.Cancelable = true

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	var (
		mu             sync.Mutex
		curStream      storage.UploadStream
		userCancelled  bool
		uploadedBefore int64
		inStream       int64
		parts          []index.PartRef
		channelRef     *config.ChatRef
	)
	tr.cancelFn = func() {
		mu.Lock()
		userCancelled = true
		st := curStream
		mu.Unlock()
		if st != nil {
			st.Cancel()
		}
		cancel()
	}

	cleanup := func(err error) error {
		mu.Lock()
		st := curStream
		uc := userCancelled
		mu.Unlock()
		if st != nil {
			st.Cancel()
		}
		if len(parts) > 0 {
			var ids []int
			for _, pt := range parts {
				ids = append(ids, pt.MsgID)
			}
			go func() { _ = s.storage.DeleteMessages(context.Background(), ids, channelRef) }()
		}
		s.untrack(tr)
		if uc {
			now := time.Now().UnixMilli()
			s.mu.Lock()
			for k, v := range s.cancelled {
				if v <= now {
					delete(s.cancelled, k)
				}
			}
			s.cancelled[p] = now + s.cancelGrace.Milliseconds()
			s.mu.Unlock()
			s.logFn("Upload cancelled: " + p)
			return errCancelled
		}
		return err
	}

	if s.hooks.ChannelFor != nil {
		ref, err := s.hooks.ChannelFor(ctx, p)
		if err != nil {
			return cleanup(err)
		}
		channelRef = ref
	}

	openPart := func() {
		i := len(parts)
		var partLen int64 = -1
		if totalSize >= 0 {
			rem := totalSize - int64(i)*PartSize
			partLen = min64(PartSize, max64(rem, 0))
		}
		tgName := index.BaseOf(p)
		if len(masterKey) > 0 {
			tgName = config.RandomHex(8) + ".cvb"
		} else if totalParts > 1 || (totalParts == 0 && i > 0) {
			tgName = fmt.Sprintf("%s.part%03d", index.BaseOf(p), i+1)
		}
		st := s.storage.NewUpload(storage.UploadRequest{
			Name:      tgName,
			TotalSize: partLen,
			Ref:       channelRef,
			MasterKey: masterKey,
			OnProgress: func(sent int64) {
				s.mu.Lock()
				tr.Done = uploadedBefore + sent
				now := time.Now().UnixMilli()
				notify := now-tr.lastNotify > 800
				if notify {
					tr.lastNotify = now
				}
				s.mu.Unlock()
				if notify {
					s.onActivity()
				}
			},
		})
		mu.Lock()
		curStream = st
		mu.Unlock()
		inStream = 0
	}

	closePart := func() error {
		i := len(parts)
		caption := fmt.Sprintf("📁 %s", p)
		if len(masterKey) > 0 {
			caption = "🔒 CloudVault (encrypted)"
		} else if totalParts > 1 || (totalParts == 0 && i > 0) {
			if totalParts > 0 {
				caption = fmt.Sprintf("📁 %s (part %d/%d)", p, i+1, totalParts)
			} else {
				caption = fmt.Sprintf("📁 %s (part %d)", p, i+1)
			}
		}
		mu.Lock()
		st := curStream
		mu.Unlock()
		res, err := st.Commit(ctx, caption)
		if err != nil {
			return err
		}
		uploadedBefore += res.PlainSize
		parts = append(parts, index.PartRef{
			MsgID:  res.MsgID,
			Size:   res.PlainSize,
			Chat:   channelRef,
			Owner:  true,
			Crypto: res.Crypto,
		})
		mu.Lock()
		curStream = nil
		mu.Unlock()
		return nil
	}

	buf := make([]byte, 256*1024)
	for {
		if ctx.Err() != nil {
			return cleanup(errCancelled)
		}
		n, rerr := r.Body.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			for len(chunk) > 0 {
				mu.Lock()
				hasStream := curStream != nil
				mu.Unlock()
				if !hasStream {
					openPart()
				}
				take := min64(int64(len(chunk)), PartSize-inStream)
				mu.Lock()
				st := curStream
				mu.Unlock()
				if err := st.Write(chunk[:take]); err != nil {
					return cleanup(err)
				}
				inStream += take
				chunk = chunk[take:]
				if inStream >= PartSize {
					if err := closePart(); err != nil {
						return cleanup(err)
					}
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return cleanup(rerr)
		}
	}
	if ctx.Err() != nil {
		return cleanup(errCancelled)
	}
	mu.Lock()
	hasStream := curStream != nil
	mu.Unlock()
	if hasStream && inStream > 0 {
		if err := closePart(); err != nil {
			return cleanup(err)
		}
	}
	var finalSize int64
	for _, pt := range parts {
		finalSize += pt.Size
	}
	if totalSize >= 0 && finalSize != totalSize {
		return cleanup(fmt.Errorf("incomplete upload (%d of %d bytes)", finalSize, totalSize))
	}
	s.untrack(tr)

	old, err := s.index.PutFile(p, finalSize, parts, parseUploadMTime(r.Header))
	if err != nil {
		return err
	}
	elapsed := max64((time.Now().UnixMilli()-tr.Started)/1000, 1)
	encTag := ""
	if len(masterKey) > 0 {
		encTag = ", encrypted"
	}
	s.logFn(fmt.Sprintf("Uploaded: %s (%.1f MiB in %ds%s)", p, float64(finalSize)/1048576.0, elapsed, encTag))
	s.DeleteOrphans(old, s.orphanGrace)

	if existing != nil {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	return nil
}

// DeleteOrphans removes Telegram messages in app-owned channels no longer referenced in the index.
func (s *Server) DeleteOrphans(parts []index.PartRef, grace time.Duration) {
	if len(parts) == 0 {
		return
	}
	if grace > 0 {
		cp := append([]index.PartRef(nil), parts...)
		time.AfterFunc(grace, func() { s.DeleteOrphans(cp, 0) })
		return
	}
	used := s.index.UsedTags()
	type groupKey struct {
		isMain bool
		chType string
		id     string
		hash   string
	}
	groups := map[groupKey][]int{}
	seen := map[string]struct{}{}
	for _, pt := range parts {
		if pt.Chat != nil && !pt.Owner {
			continue // never delete imported messages from user chats
		}
		tag := pt.Tag()
		if _, ok := used[tag]; ok {
			continue
		}
		if _, dup := seen[tag]; dup {
			continue
		}
		seen[tag] = struct{}{}
		gk := groupKey{isMain: true}
		if pt.Chat != nil {
			gk = groupKey{isMain: false, chType: pt.Chat.Type, id: pt.Chat.ID, hash: pt.Chat.Hash}
		}
		groups[gk] = append(groups[gk], pt.MsgID)
	}
	for gk, ids := range groups {
		var ref *config.ChatRef
		if !gk.isMain {
			ref = &config.ChatRef{Type: gk.chType, ID: gk.id, Hash: gk.hash}
		}
		if err := s.storage.DeleteMessages(context.Background(), ids, ref); err != nil {
			s.logFn("Could not delete orphan messages: " + err.Error())
		}
	}
}

func (s *Server) del(w http.ResponseWriter, r *http.Request, p string) error {
	keep := false
	if s.hooks.BeforeDelete != nil {
		keep = s.hooks.BeforeDelete(p)
	}
	removed, err := s.index.Remove(p)
	if err != nil {
		return err
	}
	if !keep {
		s.DeleteOrphans(removed, 0)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) mkcol(w http.ResponseWriter, r *http.Request, p string) error {
	_, _ = io.Copy(io.Discard, r.Body)
	if _, err := s.index.Mkdir(p); err != nil {
		return err
	}
	if s.hooks.OnCreateFolder != nil {
		s.hooks.OnCreateFolder(p)
	}
	w.WriteHeader(http.StatusCreated)
	return nil
}

func (s *Server) moveCopy(w http.ResponseWriter, r *http.Request, p string) error {
	destHdr := r.Header.Get("Destination")
	if destHdr == "" {
		return index.ErrInvalidPath
	}
	u, err := url.Parse(destHdr)
	if err != nil {
		return index.ErrInvalidPath
	}
	dest := index.Norm(u.Path)
	overwrite := !strings.EqualFold(r.Header.Get("Overwrite"), "F")
	existed := s.index.Get(dest) != nil

	var removed []index.PartRef
	if r.Method == "MOVE" {
		removed, err = s.index.Move(p, dest, overwrite)
	} else {
		removed, err = s.index.Copy(p, dest, overwrite)
	}
	if err != nil {
		return err
	}
	s.DeleteOrphans(removed, 0)
	if s.hooks.OnMove != nil {
		s.hooks.OnMove(p, dest, r.Method == "COPY")
	}
	if existed {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	return nil
}

func (s *Server) lock(w http.ResponseWriter, r *http.Request, p string) error {
	_, _ = io.Copy(io.Discard, r.Body)
	tok := "opaquelocktoken:" + config.RandomHex(16)
	if s.index.Get(p) == nil {
		if parent := s.index.Get(index.ParentOf(p)); parent != nil && parent.Type == "dir" {
			_, _ = s.index.PutFile(p, 0, nil, 0)
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Lock-Token", "<"+tok+">")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="utf-8"?><D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>0</D:depth><D:timeout>Second-3600</D:timeout><D:locktoken><D:href>%s</D:href></D:locktoken></D:activelock></D:lockdiscovery></D:prop>`, tok)
	return nil
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
