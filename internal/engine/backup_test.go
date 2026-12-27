package engine

import (
	"errors"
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
