//go:build !windows

package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"strings"
)

func protectSecret(dataDir string, plaintext []byte) (string, error) {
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

func unprotectSecret(dataDir, encoded string) ([]byte, error) {
	if !strings.HasPrefix(encoded, "local:") {
		return nil, errors.New("secret encrypted with Windows DPAPI cannot be read on this OS")
	}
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
