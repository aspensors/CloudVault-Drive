//go:build !windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	maxUnixSocketPath = 96
	showCommand       = "show\n"
)

var (
	showHandlerMu sync.RWMutex
	showHandlerFn func()
)

func setInstanceShowHandler(fn func()) {
	showHandlerMu.Lock()
	showHandlerFn = fn
	showHandlerMu.Unlock()
}

func getInstanceShowHandler() func() {
	showHandlerMu.RLock()
	fn := showHandlerFn
	showHandlerMu.RUnlock()
	return fn
}

func instanceSocketPath(dataDir string) string {
	norm := strings.TrimSpace(dataDir)
	if norm != "" {
		if abs, err := filepath.Abs(norm); err == nil {
			norm = abs
		}
		norm = filepath.Clean(norm)
	}
	primary := filepath.Join(norm, "instance.sock")
	if len(primary) <= maxUnixSocketPath {
		return primary
	}
	sum := sha256.Sum256([]byte(norm))
	return filepath.Join(os.TempDir(), "cv-"+hex.EncodeToString(sum[:8])+".sock")
}

func notifyExistingInstance(sockPath string) {
	conn, err := net.DialTimeout("unix", sockPath, time.Second)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
	_, _ = conn.Write([]byte(showCommand))
}

func startInstanceListener(sockPath string, onShow func()) (func(), error) {
	_ = os.Remove(sockPath)
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				_ = c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
				buf, err := io.ReadAll(io.LimitReader(c, 16))
				if err != nil && len(buf) == 0 {
					return
				}
				// Accept strictly "show\n" — no URLs or arbitrary commands.
				if string(buf) != showCommand {
					return
				}
				if onShow != nil {
					onShow()
				}
			}(conn)
		}
	}()
	return func() {
		_ = ln.Close()
		<-done
		_ = os.Remove(sockPath)
	}, nil
}

func acquireSingleInstance(dataDir string) (func(), bool) {
	_ = os.MkdirAll(dataDir, 0o700)
	f, err := os.OpenFile(filepath.Join(dataDir, "instance.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, true
	}
	sockPath := instanceSocketPath(dataDir)
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		notifyExistingInstance(sockPath)
		return func() {}, false
	}
	stopSock, err := startInstanceListener(sockPath, func() {
		if fn := getInstanceShowHandler(); fn != nil {
			fn()
		}
	})
	if err != nil {
		stopSock = func() {}
	}
	return func() {
		stopSock()
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, true
}

func handleUninstall(_ string) int {
	// User data and settings are intentionally preserved.
	return 0
}
