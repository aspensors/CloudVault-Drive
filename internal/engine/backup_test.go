package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"cloudvault/internal/config"
	"cloudvault/internal/crypto"
	"cloudvault/internal/index"
)

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	cfg := &config.Config{}
	cfg.Defaults()
	return New(Options{DataDir: t.TempDir(), Config: cfg})
}

func TestDefaultUpdateRepo(t *testing.T) {
	cfg := &config.Config{}
	cfg.Defaults()
	if cfg.UpdateRepo != "aspensors/CloudVault-Drive" {
		t.Fatalf("unexpected default UpdateRepo: %q", cfg.UpdateRepo)
	}
	custom := &config.Config{UpdateRepo: "example/custom"}
	custom.Defaults()
	if custom.UpdateRepo != "example/custom" {
		t.Fatalf("custom UpdateRepo overwritten: %q", custom.UpdateRepo)
	}
}

func TestBuildPreflight(t *testing.T) {
	win := buildPreflight("windows", false, false, false, false)
	if len(win) != 4 {
		t.Fatalf("expected 4 windows preflight items, got %d", len(win))
	}
	if win[1].Action != "install-winfsp" || !win[1].Required {
		t.Fatalf("unexpected windows driver item: %+v", win[1])
	}
	if win[2].ID != "webview2" || win[2].Required {
		t.Fatalf("expected optional webview2 item on windows, got %+v", win[2])
	}

	lin := buildPreflight("linux", true, false, true, true)
	if len(lin) != 3 {
		t.Fatalf("expected 3 linux preflight items, got %d", len(lin))
	}
	if lin[1].Action != "open-fuse" || !lin[1].Required {
		t.Fatalf("unexpected linux driver item: %+v", lin[1])
	}
}

func TestExportImportPlainMetadata(t *testing.T) {
	src := newTestEngine(t)
	if _, err := src.index.Mkdir("/Docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := src.index.PutFile("/Docs/readme.txt", 12, []index.PartRef{{MsgID: 1, Size: 12}}, 0); err != nil {
		t.Fatal(err)
	}

	name, raw, enc, err := src.ExportMetadata()
	if err != nil {
		t.Fatal(err)
	}
	if enc {
		t.Fatal("expected unencrypted export")
	}
	if !strings.HasSuffix(name, ".json") || !strings.Contains(string(raw), "cloudvault-index-v1") {
		t.Fatalf("unexpected export name/payload: %s", name)
	}

	dst := newTestEngine(t)
	files, dirs, impEnc, err := dst.ImportMetadata(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	if impEnc || files != 1 || dirs != 1 {
		t.Fatalf("unexpected import result: enc=%v files=%d dirs=%d", impEnc, files, dirs)
	}
}

func TestExportImportEncryptedMetadataSecurity(t *testing.T) {
	const pass = "correct-horse-battery-99"
	mk, vault, err := crypto.CreateVault(pass)
	if err != nil {
		t.Fatal(err)
	}

	src := newTestEngine(t)
	src.index.UpdateMeta(func(m *index.Meta) { m.Vault = vault })
	if _, err := src.index.Mkdir("/SecretFolder"); err != nil {
		t.Fatal(err)
	}
	if _, err := src.index.PutFile("/SecretFolder/top-secret-file.txt", 42, []index.PartRef{{MsgID: 7, Size: 42}}, 0); err != nil {
		t.Fatal(err)
	}

	// Refuse export when vault is locked (never leak plaintext names).
	if _, _, _, err := src.ExportMetadata(); !errors.Is(err, crypto.ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked when exporting locked vault, got %v", err)
	}

	// Unlock and export encrypted envelope.
	src.mu.Lock()
	src.cfg.MasterKey = mk
	src.mu.Unlock()

	name, raw, enc, err := src.ExportMetadata()
	if err != nil {
		t.Fatal(err)
	}
	if !enc || !strings.HasSuffix(name, ".vault.json") {
		t.Fatalf("expected encrypted .vault.json export, got enc=%v name=%s", enc, name)
	}
	if strings.Contains(string(raw), "top-secret-file.txt") || strings.Contains(string(raw), "SecretFolder") {
		t.Fatal("plaintext filename leaked into encrypted metadata export!")
	}

	// Fresh device import without password must return ErrVaultLocked.
	dst := newTestEngine(t)
	if _, _, _, err := dst.ImportMetadata(raw, ""); !errors.Is(err, crypto.ErrVaultLocked) {
		t.Fatalf("expected ErrVaultLocked without password, got %v", err)
	}
	// Wrong password must fail.
	if _, _, _, err := dst.ImportMetadata(raw, "wrong-password-123"); !errors.Is(err, crypto.ErrWrongPassword) {
		t.Fatalf("expected ErrWrongPassword, got %v", err)
	}
	// Invalid JSON / arbitrary file must fail.
	if _, _, _, err := dst.ImportMetadata([]byte(`{"hello":"world"}`), ""); err == nil {
		t.Fatal("expected error for invalid backup format")
	}

	// Correct password restores index and unlocks master key.
	files, dirs, impEnc, err := dst.ImportMetadata(raw, pass)
	if err != nil {
		t.Fatal(err)
	}
	if !impEnc || files != 1 || dirs != 1 {
		t.Fatalf("unexpected encrypted import result: enc=%v files=%d dirs=%d", impEnc, files, dirs)
	}
	if dst.index.Get("/SecretFolder/top-secret-file.txt") == nil {
		t.Fatal("restored encrypted file missing from destination index")
	}

	// Unencrypted backup must be rejected when vault is enabled.
	plainSrc := newTestEngine(t)
	_, plainRaw, _, _ := plainSrc.ExportMetadata()
	if _, _, _, err := dst.ImportMetadata(plainRaw, ""); err == nil {
		t.Fatal("expected rejection of unencrypted backup into encrypted vault")
	}

	// Backup from a different vault ID must be rejected.
	otherMK, otherVault, err := crypto.CreateVault("another-vault-pass-88")
	if err != nil {
		t.Fatal(err)
	}
	other := newTestEngine(t)
	other.index.UpdateMeta(func(m *index.Meta) { m.Vault = otherVault })
	other.mu.Lock()
	other.cfg.MasterKey = otherMK
	other.mu.Unlock()
	_, otherRaw, _, err := other.ExportMetadata()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := dst.ImportMetadata(otherRaw, "another-vault-pass-88"); err == nil {
		t.Fatal("expected rejection of backup from a different vault")
	}
}

func TestDisasterRecoveryEncryptedIndexAndFile(t *testing.T) {
	const pass = "dr-recovery-pass-2026"

	// 1. Source device creates vault, encrypts a >1 MiB file, and seals the remote index envelope.
	mk, vault, err := crypto.CreateVault(pass)
	if err != nil {
		t.Fatal(err)
	}
	plainFile := bytes.Repeat([]byte("DisasterRecoveryPayload-"), 60000) // ~1.44 MiB (crosses 1 MiB chunk boundary)
	pe, err := crypto.NewPartEncryptor(mk)
	if err != nil {
		t.Fatal(err)
	}
	var ciphertext bytes.Buffer
	frames, err := pe.Write(plainFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range frames {
		ciphertext.Write(f)
	}
	last, partCrypto, err := pe.Close()
	if err != nil {
		t.Fatal(err)
	}
	ciphertext.Write(last)
	if bytes.Contains(ciphertext.Bytes(), []byte("DisasterRecoveryPayload-")) {
		t.Fatal("plaintext leaked into encrypted file blob")
	}

	src := newTestEngine(t)
	src.index.UpdateMeta(func(m *index.Meta) { m.Vault = vault })
	_, _ = src.index.Mkdir("/Backups")
	_, _ = src.index.PutFile("/Backups/archive.bin", int64(len(plainFile)), []index.PartRef{
		{MsgID: 55, Size: int64(len(plainFile)), Owner: true, Crypto: partCrypto},
	}, 1700000000000)
	snapJSON, err := json.Marshal(src.index.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	remoteEnvelope, err := crypto.EncryptIndexEnvelope(mk, vault, snapJSON)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(remoteEnvelope, []byte("archive.bin")) || bytes.Contains(remoteEnvelope, []byte("Backups")) {
		t.Fatal("plaintext path leaked into encrypted remote index")
	}

	// 2. Clean destination device (empty DataDir, no local index, no MasterKey).
	cleanDir := t.TempDir()
	dstCfg := &config.Config{}
	dstCfg.Defaults()
	dst := New(Options{DataDir: cleanDir, Config: dstCfg})
	if dst.index.Load() {
		t.Fatal("expected clean destination index to be empty")
	}

	// 3. Parsing remote index without MasterKey locks engine & exposes pendingVault.
	if _, vm, perr := crypto.ParseIndexEnvelope(remoteEnvelope, nil); !errors.Is(perr, crypto.ErrVaultLocked) || vm == nil {
		t.Fatalf("expected ErrVaultLocked with VaultMeta, got vm=%v err=%v", vm, perr)
	} else {
		dst.mu.Lock()
		dst.indexLocked = true
		dst.pendingVault = vm
		dst.mu.Unlock()
	}

	// 4. Wrong password is rejected and keeps engine locked.
	if err := dst.UnlockEncryption("wrong-dr-password"); !errors.Is(err, crypto.ErrWrongPassword) {
		t.Fatalf("expected ErrWrongPassword, got %v", err)
	}
	if !dst.State().NeedsIndexUnlock {
		t.Fatal("engine should stay locked after wrong password")
	}

	// 5. Correct password unlocks MasterKey, decrypts remote index, persists to disk, and reads back cleanly.
	if err := dst.UnlockEncryption(pass); err != nil {
		t.Fatal(err)
	}
	dst.mu.Lock()
	recoveredMK := append([]byte(nil), dst.cfg.MasterKey...)
	dst.mu.Unlock()

	plainSnap, _, err := crypto.ParseIndexEnvelope(remoteEnvelope, recoveredMK)
	if err != nil {
		t.Fatal(err)
	}
	var recoveredSnap index.Snapshot
	if err := json.Unmarshal(plainSnap, &recoveredSnap); err != nil {
		t.Fatal(err)
	}
	dst.index.FromSnapshot(recoveredSnap)
	if err := dst.index.SaveNow(); err != nil {
		t.Fatal(err)
	}

	// Simulate app restart from disk on the recovered DataDir.
	reloaded := index.NewStore(filepath.Join(cleanDir, "index.json"))
	if !reloaded.Load() {
		t.Fatal("expected recovered index.json to reload cleanly")
	}
	node := reloaded.Get("/Backups/archive.bin")
	if node == nil || len(node.Parts) != 1 || node.Parts[0].Crypto == nil {
		t.Fatalf("recovered encrypted node missing or invalid: %+v", node)
	}

	// 6. Verify chunked AEAD decryption across the 1 MiB chunk boundary using recovered key + metadata.
	ptMeta := node.Parts[0].Crypto
	salt, err := crypto.DecodePartSalt(ptMeta)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := crypto.DerivePartAEAD(recoveredMK, salt)
	if err != nil {
		t.Fatal(err)
	}
	start, end := int64(crypto.PlainChunkSize-32), int64(crypto.PlainChunkSize+64)
	encStart, encEnd, first, lastIdx, err := crypto.EncryptedRangeFor(ptMeta, start, end)
	if err != nil {
		t.Fatal(err)
	}
	slice := ciphertext.Bytes()[encStart : encEnd+1]
	numChunks := crypto.NumChunksFor(ptMeta.PlainSize)
	var recovered bytes.Buffer
	for i := first; i <= lastIdx; i++ {
		rel := int64(i-first) * crypto.EncChunkSize
		fe := rel + crypto.EncChunkSize
		if fe > int64(len(slice)) {
			fe = int64(len(slice))
		}
		dec, err := crypto.DecryptChunk(aead, salt, i, i == numChunks-1, slice[rel:fe])
		if err != nil {
			t.Fatal(err)
		}
		cs := int64(i) * crypto.PlainChunkSize
		s := start - cs
		if s < 0 {
			s = 0
		}
		e := end - cs + 1
		if e > int64(len(dec)) {
			e = int64(len(dec))
		}
		if s < e {
			recovered.Write(dec[s:e])
		}
	}
	if !bytes.Equal(recovered.Bytes(), plainFile[start:end+1]) {
		t.Fatal("recovered decrypted bytes do not match original plaintext across chunk boundary")
	}
}
