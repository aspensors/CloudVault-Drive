package webdav

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"cloudvault/internal/config"
	"cloudvault/internal/crypto"
	"cloudvault/internal/index"
	"cloudvault/internal/storage"
)

type memBackend struct {
	mu             sync.Mutex
	nextID         int
	blobs          map[int][]byte
	deleted        []int
	existsOverride func(ids []int) ([]bool, error)
	readOverride   func(part index.PartRef, start, end int64, fn func([]byte) error) error
}

func newMemBackend() *memBackend {
	return &memBackend{nextID: 1, blobs: map[int][]byte{}}
}

type memUpload struct {
	b         *memBackend
	masterKey []byte
	enc       *crypto.PartEncryptor
	buf       bytes.Buffer
	cancelled bool
}

func (u *memUpload) Write(p []byte) error {
	if u.cancelled {
		return context.Canceled
	}
	if u.enc != nil {
		frames, err := u.enc.Write(p)
		if err != nil {
			return err
		}
		for _, f := range frames {
			u.buf.Write(f)
		}
		return nil
	}
	u.buf.Write(p)
	return nil
}

func (u *memUpload) Commit(_ context.Context, _ string) (storage.UploadResult, error) {
	if u.cancelled {
		return storage.UploadResult{}, context.Canceled
	}
	var meta *crypto.PartCrypto
	plainSize := int64(u.buf.Len())
	if u.enc != nil {
		last, pm, err := u.enc.Close()
		if err != nil {
			return storage.UploadResult{}, err
		}
		if last != nil {
			u.buf.Write(last)
		}
		meta = pm
		plainSize = pm.PlainSize
	}
	u.b.mu.Lock()
	id := u.b.nextID
	u.b.nextID++
	u.b.blobs[id] = append([]byte(nil), u.buf.Bytes()...)
	u.b.mu.Unlock()
	return storage.UploadResult{MsgID: id, PlainSize: plainSize, Crypto: meta}, nil
}

func (u *memUpload) Cancel() { u.cancelled = true }

func (m *memBackend) NewUpload(req storage.UploadRequest) storage.UploadStream {
	u := &memUpload{b: m, masterKey: req.MasterKey}
	if len(req.MasterKey) == 32 {
		u.enc, _ = crypto.NewPartEncryptor(req.MasterKey)
	}
	return u
}

func (m *memBackend) ReadRange(_ context.Context, part index.PartRef, start, end int64, fn func([]byte) error) error {
	if m.readOverride != nil {
		return m.readOverride(part, start, end, fn)
	}
	m.mu.Lock()
	raw, ok := m.blobs[part.MsgID]
	m.mu.Unlock()
	if !ok {
		return storage.ErrNotFound
	}
	if part.Crypto == nil {
		return fn(raw[start : end+1])
	}
	salt, _ := crypto.DecodePartSalt(part.Crypto)
	aead, _ := crypto.DerivePartAEAD(m.masterKeyForTest(), salt)
	encStart, encEnd, first, last, err := crypto.EncryptedRangeFor(part.Crypto, start, end)
	if err != nil {
		return err
	}
	slice := raw[encStart : encEnd+1]
	numChunks := crypto.NumChunksFor(part.Crypto.PlainSize)
	for i := first; i <= last; i++ {
		rel := int64(i-first) * crypto.EncChunkSize
		fe := rel + crypto.EncChunkSize
		if fe > int64(len(slice)) {
			fe = int64(len(slice))
		}
		pt, err := crypto.DecryptChunk(aead, salt, i, i == numChunks-1, slice[rel:fe])
		if err != nil {
			return err
		}
		cs := int64(i) * crypto.PlainChunkSize
		s := max64(0, start-cs)
		e := min64(int64(len(pt)), end-cs+1)
		if s < e {
			if err := fn(pt[s:e]); err != nil {
				return err
			}
		}
	}
	return nil
}

var testMK []byte

func (m *memBackend) masterKeyForTest() []byte { return testMK }

func (m *memBackend) DeleteMessages(_ context.Context, ids []int, _ *config.ChatRef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range ids {
		delete(m.blobs, id)
		m.deleted = append(m.deleted, id)
	}
	return nil
}
func (m *memBackend) CreateChannel(context.Context, string) (*config.ChatRef, error) {
	return &config.ChatRef{Type: "channel", ID: "1", Hash: "2"}, nil
}
func (m *memBackend) RenameChannel(context.Context, *config.ChatRef, string) error { return nil }
func (m *memBackend) ForwardMessages(context.Context, *config.ChatRef, []int, *config.ChatRef) ([]int, error) {
	return nil, nil
}
func (m *memBackend) MessagesExist(_ context.Context, _ *config.ChatRef, ids []int) ([]bool, error) {
	if m.existsOverride != nil {
		return m.existsOverride(ids)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]bool, len(ids))
	for i, id := range ids {
		_, ok := m.blobs[id]
		out[i] = ok
	}
	return out, nil
}
func (m *memBackend) ChannelExists(context.Context, *config.ChatRef) bool { return true }
func (m *memBackend) MyPrivateChannels(context.Context) ([]storage.DialogInfo, error) {
	return nil, nil
}
func (m *memBackend) ScanChannel(context.Context, *config.ChatRef, int, func(storage.ScannedMessage) error) error {
	return nil
}
func (m *memBackend) ListDialogs(context.Context) ([]storage.DialogInfo, error) { return nil, nil }
func (m *memBackend) ScanMedia(context.Context, *config.ChatRef, int, func(storage.ScannedMessage) error) error {
	return nil
}
func (m *memBackend) BackupIndex(context.Context, []byte, int64) (int, error) { return 1, nil }
func (m *memBackend) FindLatestIndex(context.Context, int) (*storage.RemoteIndex, error) {
	return nil, nil
}
func (m *memBackend) Prefetch([]index.Node) {}

func TestWebDAVAuthEncryptRangeAndZeroReupload(t *testing.T) {
	mk, _, err := crypto.CreateVault("strong-pass-2026")
	if err != nil {
		t.Fatal(err)
	}
	testMK = mk
	idx := index.NewStore("")
	back := newMemBackend()
	srv := NewServer(idx, back, "secret-bearer", "cv", "secret-basic", Hooks{
		MasterKey:    func() []byte { return mk },
		CanReadCrypt: func() bool { return true },
	}, nil, nil)
	srv.orphanGrace = 50 * time.Millisecond
	port, err := srv.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	// 1. Unauthenticated must get 401.
	resp, err := http.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}

	// 2. Basic auth must work too (fixes Tele2Drive net use 401 incompatibility!).
	req, _ := http.NewRequest("PROPFIND", base+"/", nil)
	req.SetBasicAuth("cv", "secret-basic")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusMultiStatus {
		t.Fatalf("Basic PROPFIND failed: status=%d err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	// 3. Bearer auth MKCOL + PUT encrypted payload > 1 MiB.
	payload := bytes.Repeat([]byte("CloudVaultAEAD-"), 90000) // ~1.35 MB
	req, _ = http.NewRequest("PUT", base+"/docs/secret.txt", bytes.NewReader(payload))
	req.Header.Set("Authorization", "Bearer secret-bearer")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("PUT failed: status=%d err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	// Ensure stored Telegram bytes are encrypted (do not contain plaintext marker).
	back.mu.Lock()
	rawStored := back.blobs[1]
	back.mu.Unlock()
	if bytes.Contains(rawStored, []byte("CloudVaultAEAD-")) {
		t.Fatal("plaintext leaked into backend storage!")
	}

	// 4. Range GET spanning chunk boundary decrypts accurately.
	start, end := 1024*1024-50, 1024*1024+120
	req, _ = http.NewRequest("GET", base+"/docs/secret.txt", nil)
	req.Header.Set("Authorization", "Bearer secret-bearer")
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("Range GET failed: status=%d err=%v", resp.StatusCode, err)
	}
	got, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.Equal(got, payload[start:end+1]) {
		t.Fatal("decrypted Range GET mismatch")
	}

	// 5. COPY does NOT re-upload to Telegram.
	req, _ = http.NewRequest("COPY", base+"/docs/secret.txt", nil)
	req.Header.Set("Authorization", "Bearer secret-bearer")
	req.Header.Set("Destination", base+"/docs/secret-copy.txt")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("COPY failed: status=%d err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()
	back.mu.Lock()
	nBlobs := len(back.blobs)
	back.mu.Unlock()
	if nBlobs != 1 {
		t.Fatalf("COPY should not re-upload; got %d blobs", nBlobs)
	}

	// 6. DELETE original keeps shared blob alive; DELETE copy deletes orphan.
	req, _ = http.NewRequest("DELETE", base+"/docs/secret.txt", nil)
	req.Header.Set("Authorization", "Bearer secret-bearer")
	resp, _ = http.DefaultClient.Do(req)
	_ = resp.Body.Close()
	back.mu.Lock()
	nBlobs = len(back.blobs)
	back.mu.Unlock()
	if nBlobs != 1 {
		t.Fatalf("deleting original broke copy; got %d blobs", nBlobs)
	}
	req, _ = http.NewRequest("DELETE", base+"/docs/secret-copy.txt", nil)
	req.Header.Set("Authorization", "Bearer secret-bearer")
	resp, _ = http.DefaultClient.Do(req)
	_ = resp.Body.Close()
	back.mu.Lock()
	nBlobs = len(back.blobs)
	back.mu.Unlock()
	if nBlobs != 0 {
		t.Fatalf("expected orphan blob deleted; got %d blobs", nBlobs)
	}
}

func TestWebDAVPercentNamesRangeErrorsAndMTime(t *testing.T) {
	idx := index.NewStore("")
	back := newMemBackend()
	srv := NewServer(idx, back, "tok", "cv", "pass", Hooks{}, nil, nil)
	port, err := srv.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	// 1. Literal percent sequence in filename must not be double-unescaped.
	literalPath := "/docs/100%25 done%20report.txt"
	rawEscaped := "/docs/100%2525%20done%2520report.txt"
	body := []byte("0123456789abcdef")
	mtimeSec := int64(1700000123)

	req, _ := http.NewRequest("PUT", base+rawEscaped, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("X-OC-Mtime", fmt.Sprintf("%d", mtimeSec))
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("PUT percent file failed: status=%d err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	node := idx.Get(literalPath)
	if node == nil {
		t.Fatalf("expected node stored at literal path %q", literalPath)
	}
	if node.MTime != mtimeSec*1000 {
		t.Fatalf("expected X-OC-Mtime preserved (%d), got %d", mtimeSec*1000, node.MTime)
	}

	// COPY Destination with literal %25 must not be double-unescaped either.
	destLiteral := "/docs/copy 50%25.txt"
	destEscaped := base + "/docs/copy%2050%2525.txt"
	req, _ = http.NewRequest("COPY", base+rawEscaped, nil)
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Destination", destEscaped)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("COPY percent file failed: status=%d err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()
	if idx.Get(destLiteral) == nil {
		t.Fatalf("expected copied node at literal path %q", destLiteral)
	}

	// 2. Last-Modified on PUT and PROPPATCH getlastmodified update MTime.
	lm := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	req, _ = http.NewRequest("PUT", base+"/docs/lm.txt", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Last-Modified", lm.Format(http.TimeFormat))
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("PUT Last-Modified failed: status=%d err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()
	if got := idx.Get("/docs/lm.txt").MTime; got != lm.UnixMilli() {
		t.Fatalf("expected Last-Modified %d, got %d", lm.UnixMilli(), got)
	}

	patched := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	xmlBody := fmt.Sprintf(`<D:propertyupdate xmlns:D="DAV:"><D:set><D:prop><D:getlastmodified>%s</D:getlastmodified></D:prop></D:set></D:propertyupdate>`, patched.Format(http.TimeFormat))
	req, _ = http.NewRequest("PROPPATCH", base+"/docs/lm.txt", bytes.NewBufferString(xmlBody))
	req.Header.Set("Authorization", "Bearer tok")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusMultiStatus {
		t.Fatalf("PROPPATCH failed: status=%d err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()
	if got := idx.Get("/docs/lm.txt").MTime; got != patched.UnixMilli() {
		t.Fatalf("expected PROPPATCH mtime %d, got %d", patched.UnixMilli(), got)
	}

	// 3. Range overflow / invalid numbers must return 416 instead of silently succeeding.
	for _, bad := range []string{
		"bytes=99999999999999999999999999-",
		"bytes=-99999999999999999999999999",
		"bytes=0-99999999999999999999999999",
		"bytes=-0",
		"bytes=10-5",
	} {
		req, _ = http.NewRequest("GET", base+rawEscaped, nil)
		req.Header.Set("Authorization", "Bearer tok")
		req.Header.Set("Range", bad)
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
			t.Fatalf("Range %q: expected 416, got %d", bad, resp.StatusCode)
		}
	}

	// Suffix range bytes=-5 returns the last 5 bytes.
	req, _ = http.NewRequest("GET", base+rawEscaped, nil)
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Range", "bytes=-5")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("suffix Range failed: status=%d err=%v", resp.StatusCode, err)
	}
	got, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(got) != "bcdef" {
		t.Fatalf("expected suffix 'bcdef', got %q", string(got))
	}

	// Malformed empty range "bytes=-" is ignored and serves 200 OK full body.
	req, _ = http.NewRequest("GET", base+rawEscaped, nil)
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("Range", "bytes=-")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("empty Range failed: status=%d err=%v", resp.StatusCode, err)
	}
	got, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.Equal(got, body) {
		t.Fatalf("expected full body for bytes=-, got %q", string(got))
	}
}

func TestWebDAVGetErrNotFoundRechecksBeforeDelete(t *testing.T) {
	idx := index.NewStore("")
	back := newMemBackend()
	srv := NewServer(idx, back, "tok", "cv", "pass", Hooks{}, nil, nil)
	port, err := srv.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	_, _ = idx.Mkdir("/docs")
	_, _ = idx.PutFile("/docs/keep.txt", 10, []index.PartRef{
		{MsgID: 101, Size: 5, Owner: true},
		{MsgID: 102, Size: 5, Owner: true},
	}, 1000)

	// 1. Transient error during MessagesExist -> file must NOT be removed.
	back.existsOverride = func([]int) ([]bool, error) { return nil, fmt.Errorf("temporary MTProto timeout") }
	req, _ := http.NewRequest("GET", base+"/docs/keep.txt", nil)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if idx.Get("/docs/keep.txt") == nil {
		t.Fatal("transient MessagesExist error must not remove file from index")
	}

	// 2. Uncached check says message still exists -> file must NOT be removed.
	back.existsOverride = func([]int) ([]bool, error) { return []bool{true}, nil }
	req, _ = http.NewRequest("GET", base+"/docs/keep.txt", nil)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if idx.Get("/docs/keep.txt") == nil {
		t.Fatal("still-present message must not remove file from index")
	}

	// 3. Uncached check confirms message deleted -> file IS removed.
	back.existsOverride = func([]int) ([]bool, error) { return []bool{false}, nil }
	req, _ = http.NewRequest("GET", base+"/docs/keep.txt", nil)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if idx.Get("/docs/keep.txt") != nil {
		t.Fatal("confirmed-deleted message should remove file from index")
	}
}

func TestWebDAVShortReadDiagnosticsAndPhotoReconcile(t *testing.T) {
	idx := index.NewStore("")
	back := newMemBackend()
	var logsMu sync.Mutex
	var logs []string
	logFn := func(msg string) {
		logsMu.Lock()
		logs = append(logs, msg)
		logsMu.Unlock()
	}
	srv := NewServer(idx, back, "tok", "cv", "pass", Hooks{}, logFn, nil)
	port, err := srv.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	_, _ = idx.Mkdir("/Photos")
	realPhoto := bytes.Repeat([]byte{0xFF}, 100)
	back.blobs[201] = realPhoto
	_, _ = idx.PutFile("/Photos/p.jpg", 120, []index.PartRef{
		{MsgID: 201, Size: 120, Thumb: "y"},
	}, 1000)

	// 1. Confirmed ShortReadError from Telegram reconciles photo size without deleting file.
	back.readOverride = func(part index.PartRef, start, end int64, fn func([]byte) error) error {
		_ = fn(realPhoto)
		return &storage.ShortReadError{
			Offset:        100,
			ConfirmedSize: 100,
			Expected:      120,
			Got:           100,
			PartSize:      120,
			Thumb:         part.Thumb,
			EOF:           true,
		}
	}
	req, _ := http.NewRequest("GET", base+"/Photos/p.jpg", nil)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	node := idx.Get("/Photos/p.jpg")
	if node == nil || node.Size != 100 || node.Parts[0].Size != 100 {
		t.Fatalf("expected reconciled photo size=100 without deleting file, got %+v", node)
	}

	// 2. Subsequent GET serves exact Content-Length=100 and succeeds cleanly.
	back.readOverride = nil
	req, _ = http.NewRequest("GET", base+"/Photos/p.jpg", nil)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, rerr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if rerr != nil || resp.StatusCode != http.StatusOK || len(body) != 100 || resp.ContentLength != 100 {
		t.Fatalf("expected clean reconciled GET (100 bytes), got status=%d cl=%d len=%d err=%v", resp.StatusCode, resp.ContentLength, len(body), rerr)
	}

	// 3. Silent short read (nil error with written < contentLen) logs diagnostic.
	_, _ = idx.PutFile("/Photos/silent.jpg", 80, []index.PartRef{
		{MsgID: 202, Size: 80, Thumb: "x"},
	}, 1000)
	back.readOverride = func(part index.PartRef, start, end int64, fn func([]byte) error) error {
		return fn(bytes.Repeat([]byte{0xAA}, 50))
	}
	req, _ = http.NewRequest("GET", base+"/Photos/silent.jpg", nil)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err = http.DefaultClient.Do(req)
	if err == nil {
		_, _ = io.ReadAll(resp.Body)
		_ = resp.Body.Close()
	}

	logsMu.Lock()
	joined := strings.Join(logs, "\n")
	logsMu.Unlock()
	if !strings.Contains(joined, "Reconciled photo size for /Photos/p.jpg: 120 -> 100") {
		t.Fatalf("missing reconcile log, logs:\n%s", joined)
	}
	if !strings.Contains(joined, "Short read for /Photos/silent.jpg: written=50 expected=80") {
		t.Fatalf("missing silent short-read diagnostic log, logs:\n%s", joined)
	}
}
