package engine

import (
	"context"
	"errors"
	"testing"

	"cloudvault/internal/config"
)

func TestShouldSkipFinalBackupLog(t *testing.T) {
	if !shouldSkipFinalBackupLog(true, errors.New("rpcDoRequest: engine was closed")) {
		t.Fatal("expected engine was closed during shutdown to skip error log")
	}
	if !shouldSkipFinalBackupLog(true, context.Canceled) {
		t.Fatal("expected context.Canceled during shutdown to skip error log")
	}
	if !shouldSkipFinalBackupLog(true, errors.New("client is closed")) {
		t.Fatal("expected client is closed during shutdown to skip error log")
	}
	if shouldSkipFinalBackupLog(false, errors.New("engine was closed")) {
		t.Fatal("must not suppress error log when not shutting down")
	}
	if shouldSkipFinalBackupLog(true, errors.New("FLOOD_WAIT (12)")) {
		t.Fatal("must still log unrelated errors during shutdown")
	}
}

func TestSetHasTrayReflectedInState(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Defaults()
	eng := New(Options{DataDir: dir, Config: cfg})
	eng.SetHasTray(false)
	if eng.State().HasTray {
		t.Fatal("expected HasTray=false")
	}
	eng.SetHasTray(true)
	if !eng.State().HasTray {
		t.Fatal("expected HasTray=true")
	}
}
