package crypto

import (
	"bytes"
	"crypto/rand"
	"errors"
	"testing"
)

func TestVaultWrapUnwrapAndPasswordChange(t *testing.T) {
	if _, _, err := CreateVault("short"); !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("expected ErrWeakPassword, got %v", err)
	}
	mk, meta, err := CreateVault("correct-horse-battery")
	if err != nil {
		t.Fatalf("CreateVault: %v", err)
	}
	if !FingerprintMatches(mk, meta.ID) {
		t.Fatal("fingerprint mismatch")
	}
	opened, err := OpenVault(meta, "correct-horse-battery")
	if err != nil {
		t.Fatalf("OpenVault: %v", err)
	}
	if !bytes.Equal(mk, opened) {
		t.Fatal("unwrapped key differs")
	}
	if _, err := OpenVault(meta, "wrong-password-123"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("expected ErrWrongPassword, got %v", err)
	}
	meta2, err := WrapKey(mk, "new-strong-password!")
	if err != nil {
		t.Fatalf("WrapKey: %v", err)
	}
	opened2, err := OpenVault(meta2, "new-strong-password!")
	if err != nil || !bytes.Equal(mk, opened2) {
		t.Fatalf("re-wrapped key failed: %v", err)
	}
}

func TestChunkedAEADSeekAndTamper(t *testing.T) {
	mk, _, err := CreateVault("super-secret-pass")
	if err != nil {
		t.Fatal(err)
	}
	// 2.3 MiB spans 3 chunks (2 full 1 MiB + 1 partial 0.3 MiB)
	plain := make([]byte, int(2*PlainChunkSize)+314159)
	if _, err := rand.Read(plain); err != nil {
		t.Fatal(err)
	}
	ct, partMeta, err := EncryptAll(mk, plain)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(ct)) != CipherSizeFor(int64(len(plain))) {
		t.Fatalf("cipher size mismatch: got %d want %d", len(ct), CipherSizeFor(int64(len(plain))))
	}

	salt, _ := DecodePartSalt(partMeta)
	aead, err := DerivePartAEAD(mk, salt)
	if err != nil {
		t.Fatal(err)
	}
	numChunks := NumChunksFor(partMeta.PlainSize)

	// Random-access read spanning chunk 0 -> chunk 2
	start := PlainChunkSize - 500
	end := 2*PlainChunkSize + 100
	encStart, encEnd, first, last, err := EncryptedRangeFor(partMeta, start, end)
	if err != nil {
		t.Fatal(err)
	}
	slice := ct[encStart : encEnd+1]
	var recovered []byte
	for idx := first; idx <= last; idx++ {
		rel := int64(idx-first) * EncChunkSize
		frameEnd := rel + EncChunkSize
		if frameEnd > int64(len(slice)) {
			frameEnd = int64(len(slice))
		}
		ptChunk, err := DecryptChunk(aead, salt, idx, idx == numChunks-1, slice[rel:frameEnd])
		if err != nil {
			t.Fatalf("DecryptChunk %d failed: %v", idx, err)
		}
		recovered = append(recovered, ptChunk...)
	}
	baseOffset := int64(first) * PlainChunkSize
	got := recovered[start-baseOffset : end-baseOffset+1]
	if !bytes.Equal(got, plain[start:end+1]) {
		t.Fatal("range decryption mismatch")
	}

	// Single-bit flip must fail authentication
	tampered := append([]byte(nil), ct...)
	tampered[123] ^= 0x01
	if _, err := DecryptChunk(aead, salt, 0, false, tampered[:EncChunkSize]); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("expected ErrAuthFailed on tamper, got %v", err)
	}

	// Swapping isFinal flag must fail authentication
	if _, err := DecryptChunk(aead, salt, 0, true, ct[:EncChunkSize]); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("expected ErrAuthFailed on wrong isFinal, got %v", err)
	}

	// Wrong chunk index must fail authentication
	if _, err := DecryptChunk(aead, salt, 1, false, ct[:EncChunkSize]); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("expected ErrAuthFailed on wrong chunkIdx, got %v", err)
	}
}

func TestIndexEnvelopeEncryption(t *testing.T) {
	mk, vault, err := CreateVault("index-pass-9876")
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"nodes":[{"path":"/secret-tax-2026.pdf","type":"file"}]}`)
	envBytes, err := EncryptIndexEnvelope(mk, vault, raw)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(envBytes, []byte("secret-tax-2026.pdf")) {
		t.Fatal("filename leaked in encrypted index envelope!")
	}
	if _, gotVault, err := ParseIndexEnvelope(envBytes, nil); !errors.Is(err, ErrVaultLocked) || gotVault == nil {
		t.Fatalf("expected ErrVaultLocked with vault meta, got err=%v vault=%v", err, gotVault)
	}
	plain, _, err := ParseIndexEnvelope(envBytes, mk)
	if err != nil {
		t.Fatalf("ParseIndexEnvelope failed: %v", err)
	}
	if !bytes.Equal(plain, raw) {
		t.Fatalf("decrypted index mismatch: %s", plain)
	}
}
