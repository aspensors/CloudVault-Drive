//go:build windows

package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func protectSecret(dataDir string, plaintext []byte) (string, error) {
	if len(plaintext) == 0 {
		return "", nil
	}
	in := bytesToDataBlob(plaintext)
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return protectLocal(dataDir, plaintext)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	sealed := unsafe.Slice(out.Data, out.Size)
	cp := make([]byte, len(sealed))
	copy(cp, sealed)
	return "dpapi:" + base64.StdEncoding.EncodeToString(cp), nil
}

func unprotectSecret(dataDir, encoded string) ([]byte, error) {
	if strings.HasPrefix(encoded, "local:") {
		return unprotectLocal(dataDir, encoded)
	}
	raw := strings.TrimPrefix(encoded, "dpapi:")
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, err
	}
	in := bytesToDataBlob(b)
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	plain := unsafe.Slice(out.Data, out.Size)
	cp := make([]byte, len(plain))
	copy(cp, plain)
	return cp, nil
}

func bytesToDataBlob(b []byte) windows.DataBlob {
	if len(b) == 0 {
		return windows.DataBlob{}
	}
	return windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func protectLocal(dataDir string, plaintext []byte) (string, error) {
	k, err := loadOrCreateLocalKey(dataDir)
	if err != nil {
		return "", err
	}
	blk, err := aes.NewCipher(k)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	out := gcm.Seal(nonce, nonce, plaintext, []byte("cloudvault-local-v1"))
	return "local:" + base64.StdEncoding.EncodeToString(out), nil
}

func unprotectLocal(dataDir, encoded string) ([]byte, error) {
	k, err := loadOrCreateLocalKey(dataDir)
	if err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, "local:"))
	if err != nil || len(b) < 28 {
		return nil, errors.New("invalid local secret blob")
	}
	blk, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, b[:12], b[12:], []byte("cloudvault-local-v1"))
}
