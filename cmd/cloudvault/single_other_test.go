//go:build !windows

package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestInstanceSocketPathLongFallback(t *testing.T) {
	shortDir := t.TempDir()
	shortSock := instanceSocketPath(shortDir)
	if filepath.Dir(shortSock) != filepath.Clean(shortDir) || filepath.Base(shortSock) != "instance.sock" {
		t.Fatalf("expected short socket inside dataDir, got %q", shortSock)
	}

	longDir := filepath.Join(shortDir, strings.Repeat("a", 120))
	longSock := instanceSocketPath(longDir)
	if filepath.Dir(longSock) != filepath.Clean(os.TempDir()) {
		t.Fatalf("expected long socket fallback in TempDir (%q), got %q", os.TempDir(), longSock)
	}
	base := filepath.Base(longSock)
	if !strings.HasPrefix(base, "cv-") || !strings.HasSuffix(base, ".sock") {
		t.Fatalf("unexpected fallback socket name %q", base)
	}
	if len(longSock) > maxUnixSocketPath {
		t.Fatalf("fallback socket path still too long (%d): %q", len(longSock), longSock)
	}
}

func TestInstanceSocketWakeupAndAllowlist(t *testing.T) {
	dir := t.TempDir()
	sockPath := instanceSocketPath(dir)
	var hits atomic.Int32
	stop, err := startInstanceListener(sockPath, func() {
		hits.Add(1)
	})
	if err != nil {
		t.Fatalf("startInstanceListener failed: %v", err)
	}

	info, err := os.Stat(sockPath)
	if err != nil {
		stop()
		t.Fatalf("stat socket failed: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		stop()
		t.Fatalf("expected socket perm 0600, got %o", perm)
	}

	send := func(msg string) {
		c, derr := net.DialTimeout("unix", sockPath, time.Second)
		if derr != nil {
			t.Fatalf("dial socket failed: %v", derr)
		}
		_, _ = c.Write([]byte(msg))
		_ = c.Close()
	}

	// Disallowed payloads must be ignored.
	for _, bad := range []string{"http://evil.example\n", "quit\n", "show extra\n", "show\r\n", "show"} {
		send(bad)
	}
	time.Sleep(80 * time.Millisecond)
	if got := hits.Load(); got != 0 {
		stop()
		t.Fatalf("disallowed commands triggered show handler %d times", got)
	}

	// Exact "show\n" must wake handler.
	send("show\n")
	deadline := time.Now().Add(time.Second)
	for hits.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := hits.Load(); got != 1 {
		stop()
		t.Fatalf("expected 1 show wakeup, got %d", got)
	}

	// Cleanup must remove socket file.
	stop()
	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("expected socket to be removed on stop, stat err=%v", err)
	}
}
