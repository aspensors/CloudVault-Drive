package mount

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"cloudvault/internal/config"
	"cloudvault/internal/crypto"
	"cloudvault/internal/index"
	"cloudvault/internal/storage"
	"cloudvault/internal/webdav"
)

type ramStorage struct {
	mu     sync.Mutex
	nextID int
	blobs  map[int][]byte
	mk     []byte
}

type ramStream struct {
	s         *ramStorage
	enc       *crypto.PartEncryptor
	buf       bytes.Buffer
	cancelled bool
}

func (u *ramStream) Write(p []byte) error {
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

func (u *ramStream) Commit(_ context.Context, _ string) (storage.UploadResult, error) {
	if u.cancelled {
		return storage.UploadResult{}, context.Canceled
	}
	var pm *crypto.PartCrypto
	plainSize := int64(u.buf.Len())
	if u.enc != nil {
		last, meta, err := u.enc.Close()
		if err != nil {
			return storage.UploadResult{}, err
		}
		if last != nil {
			u.buf.Write(last)
		}
		pm = meta
		plainSize = meta.PlainSize
	}
	u.s.mu.Lock()
	id := u.s.nextID
	u.s.nextID++
	u.s.blobs[id] = append([]byte(nil), u.buf.Bytes()...)
	u.s.mu.Unlock()
	return storage.UploadResult{MsgID: id, PlainSize: plainSize, Crypto: pm}, nil
}

func (u *ramStream) Cancel() { u.cancelled = true }

func (r *ramStorage) NewUpload(req storage.UploadRequest) storage.UploadStream {
	u := &ramStream{s: r}
	if len(req.MasterKey) == 32 {
		u.enc, _ = crypto.NewPartEncryptor(req.MasterKey)
	}
	return u
}

func (r *ramStorage) ReadRange(_ context.Context, part index.PartRef, start, end int64, fn func([]byte) error) error {
	r.mu.Lock()
	raw, ok := r.blobs[part.MsgID]
	r.mu.Unlock()
	if !ok {
		return storage.ErrNotFound
	}
	if part.Crypto == nil {
		return fn(raw[start : end+1])
	}
	salt, _ := crypto.DecodePartSalt(part.Crypto)
	aead, _ := crypto.DerivePartAEAD(r.mk, salt)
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
		s := start - cs
		if s < 0 {
			s = 0
		}
		e := end - cs + 1
		if e > int64(len(pt)) {
			e = int64(len(pt))
		}
		if s < e {
			if err := fn(pt[s:e]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *ramStorage) DeleteMessages(_ context.Context, ids []int, _ *config.ChatRef) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		delete(r.blobs, id)
	}
	return nil
}
func (r *ramStorage) CreateChannel(context.Context, string) (*config.ChatRef, error) { return nil, nil }
func (r *ramStorage) RenameChannel(context.Context, *config.ChatRef, string) error   { return nil }
func (r *ramStorage) ForwardMessages(context.Context, *config.ChatRef, []int, *config.ChatRef) ([]int, error) {
	return nil, nil
}
func (r *ramStorage) MessagesExist(context.Context, *config.ChatRef, []int) ([]bool, error) {
	return nil, nil
}
func (r *ramStorage) ChannelExists(context.Context, *config.ChatRef) bool { return true }
func (r *ramStorage) MyPrivateChannels(context.Context) ([]storage.DialogInfo, error) {
	return nil, nil
}
func (r *ramStorage) ScanChannel(context.Context, *config.ChatRef, int, func(storage.ScannedMessage) error) error {
	return nil
}
func (r *ramStorage) ListDialogs(context.Context) ([]storage.DialogInfo, error) { return nil, nil }
func (r *ramStorage) ScanMedia(context.Context, *config.ChatRef, int, func(storage.ScannedMessage) error) error {
	return nil
}
func (r *ramStorage) BackupIndex(context.Context, []byte, int64) (int, error) { return 0, nil }
func (r *ramStorage) FindLatestIndex(context.Context, int) (*storage.RemoteIndex, error) {
	return nil, nil
}
func (r *ramStorage) Prefetch([]index.Node) {}

func TestCleanOldCacheSkipsDirty(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "vfs", "old-clean"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "vfs", "old-clean", "f.bin"), []byte("12345"), 0o600)
	_ = os.MkdirAll(filepath.Join(dir, "vfsMeta", "old-clean"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "vfsMeta", "old-clean", "f.bin"), []byte(`{"Dirty":false}`), 0o600)

	_ = os.MkdirAll(filepath.Join(dir, "vfs", "old-dirty"), 0o700)
	_ = os.MkdirAll(filepath.Join(dir, "vfsMeta", "old-dirty"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "vfsMeta", "old-dirty", "f.bin"), []byte(`{"Dirty": true}`), 0o600)

	del, freed, kept := CleanOldCache(dir, "")
	if del != 1 || freed != 5 || kept != 1 {
		t.Fatalf("unexpected cache GC result: del=%d freed=%d kept=%d", del, freed, kept)
	}
}

func TestHasDirtyMetaVariants(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    bool
	}{
		{"spaced-true", `{"Dirty": true}`, true},
		{"compact-true", `{"Dirty":true}`, true},
		{"false", `{"Dirty": false}`, false},
		{"empty", `{}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			if err := os.WriteFile(filepath.Join(d, "item.meta"), []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := hasDirtyMeta(d); got != tc.want {
				t.Fatalf("hasDirtyMeta(%q) = %v, want %v", tc.content, got, tc.want)
			}
		})
	}
	if got := hasDirtyMeta(filepath.Join(t.TempDir(), "does-not-exist")); got {
		t.Fatalf("hasDirtyMeta(missing) = true, want false")
	}
}

func TestBuildRcloneArgsAndEnvHidesSecrets(t *testing.T) {
	token := "secret-bearer-token-value"
	rcUser := "secret-rc-user"
	rcPass := "secret-rc-password"

	args, env := buildRcloneArgsAndEnv("T:", "/cache", "/cache/tmp", "/cache/empty.conf", Options{
		Port:        12345,
		Token:       token,
		Label:       "CloudVault",
		UseCache:    true,
		CacheSizeGB: 5,
	}, 54321, rcUser, rcPass)

	for _, a := range args {
		if strings.Contains(a, token) || strings.Contains(a, rcPass) || strings.Contains(a, rcUser) {
			t.Fatalf("secret leaked into rclone CLI arg: %q", a)
		}
		if strings.HasPrefix(a, "--webdav-bearer-token") || strings.HasPrefix(a, "--rc-pass") || strings.HasPrefix(a, "--rc-user") {
			t.Fatalf("secret flag present in rclone CLI args: %q", a)
		}
	}

	envMap := make(map[string]string, len(env))
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	if envMap["RCLONE_WEBDAV_BEARER_TOKEN"] != token {
		t.Fatalf("missing or wrong RCLONE_WEBDAV_BEARER_TOKEN")
	}
	if envMap["RCLONE_RC_USER"] != rcUser {
		t.Fatalf("missing or wrong RCLONE_RC_USER")
	}
	if envMap["RCLONE_RC_PASS"] != rcPass {
		t.Fatalf("missing or wrong RCLONE_RC_PASS")
	}
}

func TestRealDriveMountRoundTrip(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows real WinFsp mount test")
	}
	if os.Getenv("CLOUDVAULT_TEST_MOUNT") != "1" {
		t.Skip("set CLOUDVAULT_TEST_MOUNT=1 to mount a live WinFsp drive")
	}
	rclonePath := filepath.Join("..", "..", "deps", "rclone.exe")
	if _, err := os.Stat(rclonePath); err != nil {
		t.Skip("deps/rclone.exe missing")
	}
	if !NativeDriverInstalled() {
		t.Skip("WinFsp not installed")
	}
	free := FreeLetters("")
	if len(free) == 0 {
		t.Skip("no free drive letters")
	}
	letter := free[len(free)-1]

	mk, _, err := crypto.CreateVault("integration-pass-99")
	if err != nil {
		t.Fatal(err)
	}
	idx := index.NewStore("")
	back := &ramStorage{nextID: 1, blobs: map[int][]byte{}, mk: mk}
	tok := config.RandomHex(24)
	srv := webdav.NewServer(idx, back, tok, "cv", config.RandomHex(16), webdav.Hooks{
		MasterKey:    func() []byte { return mk },
		CanReadCrypt: func() bool { return true },
	}, nil, nil)
	port, err := srv.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	m := NewMounter(rclonePath, t.TempDir(), func(s string) { t.Log(s) })
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	info, err := m.Mount(ctx, Options{Letter: letter, Port: port, Token: tok, Label: "CloudVaultTest", UseCache: false})
	if err != nil {
		t.Fatalf("Mount failed: %v", err)
	}
	defer m.Unmount()

	if m.cmd != nil && m.cmd.Process != nil {
		psCmd := fmt.Sprintf("(Get-CimInstance Win32_Process -Filter 'ProcessId=%d').CommandLine", m.cmd.Process.Pid)
		out, perr := exec.Command("powershell", "-NoProfile", "-Command", psCmd).Output()
		if perr != nil {
			t.Fatalf("failed to inspect rclone CommandLine: %v", perr)
		}
		cmdLine := string(out)
		if strings.Contains(cmdLine, tok) || strings.Contains(cmdLine, "webdav-bearer-token") {
			t.Fatalf("bearer token leaked in live rclone CommandLine: %s", cmdLine)
		}
	}

	driveRoot := info.Target + `:\`
	testDir := filepath.Join(driveRoot, "Projects")
	if err := os.Mkdir(testDir, 0o755); err != nil {
		t.Fatalf("Mkdir on drive failed: %v", err)
	}
	// Write 1.4 MiB random payload (crosses 1 MiB AEAD chunk boundary!)
	orig := make([]byte, 1024*1024+400000)
	_, _ = rand.Read(orig)
	testFile := filepath.Join(testDir, "sample.bin")
	if err := os.WriteFile(testFile, orig, 0o644); err != nil {
		t.Fatalf("WriteFile on drive failed: %v", err)
	}
	// Verify encrypted bytes stored in backend are NOT plaintext
	back.mu.Lock()
	raw := back.blobs[1]
	back.mu.Unlock()
	if bytes.Equal(raw, orig) {
		t.Fatal("data was not encrypted!")
	}
	// Read back from mounted drive letter
	got, err := os.ReadFile(testFile)
	if err != nil {
		t.Fatalf("ReadFile on drive failed: %v", err)
	}
	if !bytes.Equal(got, orig) {
		t.Fatal("round-trip data mismatch across WinFsp + rclone + WebDAV + AEAD")
	}
	// Random-access seek across chunk boundary
	f, err := os.Open(testFile)
	if err != nil {
		t.Fatal(err)
	}
	seekOff := int64(1024*1024 - 100)
	if _, err := f.Seek(seekOff, io.SeekStart); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	part := make([]byte, 512)
	if _, err := io.ReadFull(f, part); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()
	if !bytes.Equal(part, orig[seekOff:seekOff+512]) {
		t.Fatal("seek read mismatch")
	}
	// Rename without re-uploading
	renamed := filepath.Join(testDir, "renamed.bin")
	if err := os.Rename(testFile, renamed); err != nil {
		t.Fatalf("Rename on drive failed: %v", err)
	}
	back.mu.Lock()
	nBlobs := len(back.blobs)
	back.mu.Unlock()
	if nBlobs != 1 {
		t.Fatalf("expected 1 blob after rename, got %d", nBlobs)
	}
	if err := os.Remove(renamed); err != nil {
		t.Fatalf("Remove on drive failed: %v", err)
	}
	t.Log(fmt.Sprintf("LIVE WinFsp + rclone + AEAD mount verified on %s:", info.Target))
}

func TestRealDriveCacheRCAuthFromEnv(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows real WinFsp mount test")
	}
	if os.Getenv("CLOUDVAULT_TEST_MOUNT") != "1" {
		t.Skip("set CLOUDVAULT_TEST_MOUNT=1 to mount a live WinFsp drive")
	}
	rclonePath := filepath.Join("..", "..", "deps", "rclone.exe")
	if _, err := os.Stat(rclonePath); err != nil {
		t.Skip("deps/rclone.exe missing")
	}
	if !NativeDriverInstalled() {
		t.Skip("WinFsp not installed")
	}
	free := FreeLetters("")
	if len(free) == 0 {
		t.Skip("no free drive letters")
	}
	letter := free[len(free)-1]

	idx := index.NewStore("")
	back := &ramStorage{nextID: 1, blobs: map[int][]byte{}}
	tok := config.RandomHex(24)
	srv := webdav.NewServer(idx, back, tok, "cv", config.RandomHex(16), webdav.Hooks{}, nil, nil)
	port, err := srv.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	m := NewMounter(rclonePath, t.TempDir(), func(s string) { t.Log(s) })
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	info, err := m.Mount(ctx, Options{Letter: letter, Port: port, Token: tok, Label: "CloudVaultRCTest", UseCache: true, CacheSizeGB: 1})
	if err != nil {
		t.Fatalf("Mount (cache mode) failed: %v", err)
	}
	defer m.Unmount()

	if m.rcURL == "" || m.rcAuth == "" {
		t.Fatal("expected RC URL and auth header in cache mode")
	}
	if m.cmd != nil && m.cmd.Process != nil {
		psCmd := fmt.Sprintf("(Get-CimInstance Win32_Process -Filter 'ProcessId=%d').CommandLine", m.cmd.Process.Pid)
		out, perr := exec.Command("powershell", "-NoProfile", "-Command", psCmd).Output()
		if perr != nil {
			t.Fatalf("failed to inspect rclone CommandLine: %v", perr)
		}
		cmdLine := string(out)
		if strings.Contains(cmdLine, tok) || strings.Contains(cmdLine, "rc-pass") || strings.Contains(cmdLine, "rc-user") || strings.Contains(cmdLine, "webdav-bearer-token") {
			t.Fatalf("secret leaked in live rclone CommandLine: %s", cmdLine)
		}
	}

	// Unauthenticated request must be rejected (proves RCLONE_RC_USER/PASS are enforced).
	unauthReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, m.rcURL+"/vfs/queue", bytes.NewReader([]byte("{}")))
	unauthReq.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 3 * time.Second}
	unauthResp, err := client.Do(unauthReq)
	if err != nil {
		t.Fatalf("unauth RC probe failed: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated RC request, got %d", unauthResp.StatusCode)
	}

	// Authenticated request must succeed.
	authReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, m.rcURL+"/vfs/queue", bytes.NewReader([]byte("{}")))
	authReq.Header.Set("Content-Type", "application/json")
	authReq.Header.Set("Authorization", m.rcAuth)
	authResp, err := client.Do(authReq)
	if err != nil {
		t.Fatalf("auth RC probe failed: %v", err)
	}
	_ = authResp.Body.Close()
	if authResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for authenticated RC request, got %d", authResp.StatusCode)
	}

	// Ensure drive itself works via RCLONE_WEBDAV_BEARER_TOKEN in cache mode too.
	if _, err := os.ReadDir(info.Target + `:\`); err != nil {
		t.Fatalf("ReadDir on cached drive failed: %v", err)
	}
	t.Logf("LIVE cache mode RC auth via env verified on %s:", info.Target)
}
