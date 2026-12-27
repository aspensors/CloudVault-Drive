package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"golang.org/x/crypto/hkdf"
	"golang.org/x/crypto/scrypt"
	"golang.org/x/text/unicode/norm"
)

const (
	// PlainChunkSize is the plaintext block size encrypted into one AEAD frame.
	PlainChunkSize int64 = 1024 * 1024 // 1 MiB
	// TagSize is the AES-256-GCM authentication tag size.
	TagSize int64 = 16
	// EncChunkSize is the maximum encrypted block size (plaintext + tag).
	EncChunkSize int64 = PlainChunkSize + TagSize
	// SaltSize is the per-part random salt size (bytes).
	SaltSize = 16

	scryptN      = 1 << 15
	scryptR      = 8
	scryptP      = 1
	keyLen       = 32
	minPassChars = 8
	vaultAAD     = "cloudvault-vault-v1"
	indexAAD     = "cloudvault-index-v1"
	partHKDFInfo = "cloudvault-part-v1"
)

var (
	// ErrWrongPassword indicates a failed vault unlock (invalid password or corrupted vault).
	ErrWrongPassword = errors.New("wrong encryption password")
	// ErrWeakPassword indicates a password shorter than the minimum required length.
	ErrWeakPassword = fmt.Errorf("encryption password must be at least %d characters", minPassChars)
	// ErrAuthFailed indicates corrupted or tampered ciphertext.
	ErrAuthFailed = errors.New("ciphertext authentication failed")
	// ErrVaultLocked indicates attempting to decrypt without an unlocked master key.
	ErrVaultLocked = errors.New("encryption vault is locked: enter the password in Settings")
)

// VaultMeta holds the password-wrapped master key stored inside the index/envelope.
type VaultMeta struct {
	Version int    `json:"v"`
	ID      string `json:"id"`
	Salt    string `json:"salt"`
	Nonce   string `json:"nonce"`
	Key     string `json:"key"`
	At      int64  `json:"at"`
}

// PartCrypto describes how a single uploaded Telegram document part is encrypted.
// Each 1 MiB plaintext block is authenticated with AES-256-GCM using a part-unique
// HKDF-derived key and deterministic nonce (partSalt[0:4] || uint64be(chunkIdx)).
type PartCrypto struct {
	Version   int    `json:"v"`
	Salt      string `json:"salt"`
	PlainSize int64  `json:"plainSize"`
}

// IndexEnvelope wraps the remote index document. When Encrypted is true,
// Telegram never sees filenames, folder hierarchy, chat titles, or tombstones.
type IndexEnvelope struct {
	Format     string          `json:"format"`
	Encrypted  bool            `json:"encrypted"`
	Vault      *VaultMeta      `json:"vault,omitempty"`
	Nonce      string          `json:"nonce,omitempty"`
	Ciphertext string          `json:"ciphertext,omitempty"`
	Data       json.RawMessage `json:"data,omitempty"`
}

// DeriveKeyFingerprint computes a short non-reversible identifier for the master key.
func DeriveKeyFingerprint(masterKey []byte) string {
	h := sha256.New()
	h.Write([]byte("cloudvault-key-id-v1"))
	h.Write(masterKey)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// FingerprintMatches compares a master key against a stored fingerprint in constant time.
func FingerprintMatches(masterKey []byte, expectedID string) bool {
	if len(masterKey) != keyLen || expectedID == "" {
		return false
	}
	got := DeriveKeyFingerprint(masterKey)
	return subtle.ConstantTimeCompare([]byte(got), []byte(expectedID)) == 1
}

func derivePasswordKey(password string, salt []byte) ([]byte, error) {
	normalized := norm.NFC.String(password)
	return scrypt.Key([]byte(normalized), salt, scryptN, scryptR, scryptP, keyLen)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// CreateVault generates a fresh 32-byte random master key and wraps it with password.
func CreateVault(password string) ([]byte, *VaultMeta, error) {
	if len([]rune(password)) < minPassChars {
		return nil, nil, ErrWeakPassword
	}
	masterKey := make([]byte, keyLen)
	if _, err := io.ReadFull(rand.Reader, masterKey); err != nil {
		return nil, nil, err
	}
	meta, err := WrapKey(masterKey, password)
	if err != nil {
		return nil, nil, err
	}
	return masterKey, meta, nil
}

// WrapKey wraps an existing 32-byte master key under password using scrypt + AES-256-GCM.
func WrapKey(masterKey []byte, password string) (*VaultMeta, error) {
	if len(masterKey) != keyLen {
		return nil, fmt.Errorf("invalid master key length: %d", len(masterKey))
	}
	if len([]rune(password)) < minPassChars {
		return nil, ErrWeakPassword
	}
	salt := make([]byte, SaltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	kek, err := derivePasswordKey(password, salt)
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(kek)
	if err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, masterKey, []byte(vaultAAD))
	return &VaultMeta{
		Version: 1,
		ID:      DeriveKeyFingerprint(masterKey),
		Salt:    base64.StdEncoding.EncodeToString(salt),
		Nonce:   base64.StdEncoding.EncodeToString(nonce),
		Key:     base64.StdEncoding.EncodeToString(sealed),
		At:      time.Now().UnixMilli(),
	}, nil
}

// OpenVault unwraps the master key from meta using password.
func OpenVault(meta *VaultMeta, password string) ([]byte, error) {
	if meta == nil {
		return nil, ErrWrongPassword
	}
	salt, err := base64.StdEncoding.DecodeString(meta.Salt)
	if err != nil || len(salt) < 8 {
		return nil, ErrWrongPassword
	}
	nonce, err := base64.StdEncoding.DecodeString(meta.Nonce)
	if err != nil || len(nonce) != 12 {
		return nil, ErrWrongPassword
	}
	sealed, err := base64.StdEncoding.DecodeString(meta.Key)
	if err != nil || len(sealed) < keyLen+int(TagSize) {
		return nil, ErrWrongPassword
	}
	kek, err := derivePasswordKey(password, salt)
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(kek)
	if err != nil {
		return nil, err
	}
	masterKey, err := gcm.Open(nil, nonce, sealed, []byte(vaultAAD))
	if err != nil || len(masterKey) != keyLen {
		return nil, ErrWrongPassword
	}
	if meta.ID != "" && !FingerprintMatches(masterKey, meta.ID) {
		return nil, ErrWrongPassword
	}
	return masterKey, nil
}

// CipherSizeFor returns the exact encrypted document length for a plaintext size.
func CipherSizeFor(plainSize int64) int64 {
	if plainSize <= 0 {
		return 0
	}
	chunks := (plainSize + PlainChunkSize - 1) / PlainChunkSize
	return plainSize + chunks*TagSize
}

// NumChunksFor returns the number of AEAD frames for a plaintext size.
func NumChunksFor(plainSize int64) uint64 {
	if plainSize <= 0 {
		return 0
	}
	return uint64((plainSize + PlainChunkSize - 1) / PlainChunkSize)
}

// DerivePartAEAD creates the AES-256-GCM cipher dedicated to one uploaded file part.
func DerivePartAEAD(masterKey, partSalt []byte) (cipher.AEAD, error) {
	if len(masterKey) != keyLen {
		return nil, ErrVaultLocked
	}
	if len(partSalt) != SaltSize {
		return nil, fmt.Errorf("invalid part salt length: %d", len(partSalt))
	}
	r := hkdf.New(sha256.New, masterKey, partSalt, []byte(partHKDFInfo))
	partKey := make([]byte, keyLen)
	if _, err := io.ReadFull(r, partKey); err != nil {
		return nil, err
	}
	return newGCM(partKey)
}

func chunkNonceAndAAD(partSalt []byte, chunkIdx uint64, isFinal bool) ([]byte, []byte) {
	nonce := make([]byte, 12)
	copy(nonce[0:4], partSalt[0:4])
	binary.BigEndian.PutUint64(nonce[4:12], chunkIdx)

	aad := make([]byte, SaltSize+8+1)
	copy(aad[0:SaltSize], partSalt)
	binary.BigEndian.PutUint64(aad[SaltSize:SaltSize+8], chunkIdx)
	if isFinal {
		aad[SaltSize+8] = 1
	}
	return nonce, aad
}

// PartEncryptor streams plaintext into framed AES-256-GCM ciphertext chunks.
type PartEncryptor struct {
	salt      []byte
	aead      cipher.AEAD
	buf       []byte
	chunkIdx  uint64
	plainSize int64
}

// NewPartEncryptor starts encrypting a new file part with a fresh random salt.
func NewPartEncryptor(masterKey []byte) (*PartEncryptor, error) {
	salt := make([]byte, SaltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	aead, err := DerivePartAEAD(masterKey, salt)
	if err != nil {
		return nil, err
	}
	return &PartEncryptor{
		salt: salt,
		aead: aead,
		buf:  make([]byte, 0, PlainChunkSize),
	}, nil
}

// Write consumes plaintext bytes and returns zero or more complete encrypted chunks.
// Note: to mark the true final chunk cleanly, one trailing chunk is buffered until Close.
func (e *PartEncryptor) Write(p []byte) ([][]byte, error) {
	var out [][]byte
	for len(p) > 0 {
		space := int(PlainChunkSize) - len(e.buf)
		if space == 0 {
			frame := e.seal(e.buf, false)
			out = append(out, frame)
			e.buf = e.buf[:0]
			space = int(PlainChunkSize)
		}
		n := len(p)
		if n > space {
			n = space
		}
		e.buf = append(e.buf, p[:n]...)
		e.plainSize += int64(n)
		p = p[n:]
	}
	return out, nil
}

// Close flushes the final authenticated chunk (isFinal=true) and returns its metadata.
func (e *PartEncryptor) Close() ([]byte, *PartCrypto, error) {
	var finalFrame []byte
	if len(e.buf) > 0 {
		finalFrame = e.seal(e.buf, true)
		e.buf = e.buf[:0]
	}
	return finalFrame, &PartCrypto{
		Version:   1,
		Salt:      base64.StdEncoding.EncodeToString(e.salt),
		PlainSize: e.plainSize,
	}, nil
}

func (e *PartEncryptor) seal(plain []byte, isFinal bool) []byte {
	nonce, aad := chunkNonceAndAAD(e.salt, e.chunkIdx, isFinal)
	e.chunkIdx++
	return e.aead.Seal(nil, nonce, plain, aad)
}

// EncryptAll encrypts a small contiguous buffer into framed chunks (e.g. for tests/helpers).
func EncryptAll(masterKey, plain []byte) ([]byte, *PartCrypto, error) {
	enc, err := NewPartEncryptor(masterKey)
	if err != nil {
		return nil, nil, err
	}
	frames, err := enc.Write(plain)
	if err != nil {
		return nil, nil, err
	}
	last, meta, err := enc.Close()
	if err != nil {
		return nil, nil, err
	}
	var out []byte
	for _, f := range frames {
		out = append(out, f...)
	}
	if last != nil {
		out = append(out, last...)
	}
	return out, meta, nil
}

// DecryptChunk authenticates and decrypts a single chunk frame.
func DecryptChunk(aead cipher.AEAD, partSalt []byte, chunkIdx uint64, isFinal bool, frame []byte) ([]byte, error) {
	if len(frame) < int(TagSize) {
		return nil, ErrAuthFailed
	}
	nonce, aad := chunkNonceAndAAD(partSalt, chunkIdx, isFinal)
	plain, err := aead.Open(nil, nonce, frame, aad)
	if err != nil {
		return nil, ErrAuthFailed
	}
	return plain, nil
}

// EncryptedRangeFor maps an inclusive plaintext byte range [start, end] to the
// inclusive encrypted byte range [encStart, encEnd] and chunk indices [firstChunk, lastChunk].
func EncryptedRangeFor(meta *PartCrypto, start, end int64) (encStart, encEnd int64, firstChunk, lastChunk uint64, err error) {
	if meta == nil || meta.PlainSize <= 0 {
		return 0, -1, 0, 0, nil
	}
	if start < 0 || end < start || end >= meta.PlainSize {
		return 0, 0, 0, 0, fmt.Errorf("plaintext range [%d,%d] out of bounds (size=%d)", start, end, meta.PlainSize)
	}
	firstChunk = uint64(start / PlainChunkSize)
	lastChunk = uint64(end / PlainChunkSize)
	encStart = int64(firstChunk) * EncChunkSize
	lastPlainStart := int64(lastChunk) * PlainChunkSize
	lastPlainLen := meta.PlainSize - lastPlainStart
	if lastPlainLen > PlainChunkSize {
		lastPlainLen = PlainChunkSize
	}
	encEnd = int64(lastChunk)*EncChunkSize + lastPlainLen + TagSize - 1
	return encStart, encEnd, firstChunk, lastChunk, nil
}

// DecodePartSalt decodes the base64 salt from PartCrypto.
func DecodePartSalt(meta *PartCrypto) ([]byte, error) {
	if meta == nil {
		return nil, ErrAuthFailed
	}
	s, err := base64.StdEncoding.DecodeString(meta.Salt)
	if err != nil || len(s) != SaltSize {
		return nil, fmt.Errorf("invalid part salt")
	}
	return s, nil
}

// EncryptIndexEnvelope wraps plainJSON in an AES-256-GCM envelope so Telegram never sees filenames.
func EncryptIndexEnvelope(masterKey []byte, vault *VaultMeta, plainJSON []byte) ([]byte, error) {
	if len(masterKey) != keyLen || vault == nil {
		return nil, ErrVaultLocked
	}
	gcm, err := newGCM(masterKey)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	aad := []byte(indexAAD + ":" + vault.ID)
	sealed := gcm.Seal(nil, nonce, plainJSON, aad)
	env := IndexEnvelope{
		Format:     "cloudvault-index-v1",
		Encrypted:  true,
		Vault:      vault,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed),
	}
	return json.Marshal(env)
}

// PlainIndexEnvelope wraps plainJSON without encryption (when the user has not enabled encryption).
func PlainIndexEnvelope(plainJSON []byte) ([]byte, error) {
	env := IndexEnvelope{
		Format:    "cloudvault-index-v1",
		Encrypted: false,
		Data:      json.RawMessage(plainJSON),
	}
	return json.Marshal(env)
}

// ParseIndexEnvelope parses a downloaded index file. If Encrypted is true and masterKey is nil
// (or does not match), returns the VaultMeta and ErrVaultLocked so the UI can prompt for password.
func ParseIndexEnvelope(raw []byte, masterKey []byte) ([]byte, *VaultMeta, error) {
	var env IndexEnvelope
	if err := json.Unmarshal(raw, &env); err == nil && env.Format == "cloudvault-index-v1" {
		if !env.Encrypted {
			return env.Data, nil, nil
		}
		if len(masterKey) != keyLen || (env.Vault != nil && env.Vault.ID != "" && !FingerprintMatches(masterKey, env.Vault.ID)) {
			return nil, env.Vault, ErrVaultLocked
		}
		nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
		if err != nil || len(nonce) != 12 {
			return nil, env.Vault, ErrAuthFailed
		}
		sealed, err := base64.StdEncoding.DecodeString(env.Ciphertext)
		if err != nil || len(sealed) < int(TagSize) {
			return nil, env.Vault, ErrAuthFailed
		}
		gcm, err := newGCM(masterKey)
		if err != nil {
			return nil, env.Vault, err
		}
		vid := ""
		if env.Vault != nil {
			vid = env.Vault.ID
		}
		plain, err := gcm.Open(nil, nonce, sealed, []byte(indexAAD+":"+vid))
		if err != nil {
			return nil, env.Vault, ErrAuthFailed
		}
		return plain, env.Vault, nil
	}
	// Backwards compatibility: raw unencrypted index JSON
	return raw, nil, nil
}
