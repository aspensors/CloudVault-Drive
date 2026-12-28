package updater

import (
	"strings"
	"testing"
	"time"
)

func TestUpdaterCompareAllowlistAndSkip(t *testing.T) {
	if Compare("v1.0.0", "v1.2.0") != -1 {
		t.Fatal("expected 1.0.0 < 1.2.0")
	}
	if Compare("1.2.0", "1.2.0") != 0 {
		t.Fatal("expected equal")
	}
	if Compare("v2.0.0", "1.9.9") != 1 {
		t.Fatal("expected 2.0.0 > 1.9.9")
	}
	if !NeedsCheck(0, time.Now()) {
		t.Fatal("expected NeedsCheck when never checked")
	}
	if NeedsCheck(time.Now().UnixMilli(), time.Now()) {
		t.Fatal("expected cached check to skip")
	}
	if !AllowedReleaseURL("owner/repo", "https://github.com/owner/repo/releases/tag/v1.1.0") {
		t.Fatal("expected official URL allowed")
	}
	if AllowedReleaseURL("owner/repo", "https://evil.example/owner/repo/releases/tag/v1.1.0") {
		t.Fatal("expected spoofed URL rejected")
	}
	// Ignored version stays hidden until newer appears.
	if info := Evaluate("1.0.0", "owner/repo", "v1.1.0", "", "1.1.0"); info.Available {
		t.Fatal("expected ignored version hidden")
	}
	if info := Evaluate("1.0.0", "owner/repo", "v1.2.0", "", "1.1.0"); !info.Available {
		t.Fatal("expected newer version shown")
	} else if !strings.Contains(info.Command, "owner/repo") {
		t.Fatalf("expected OS update command containing repo, got %q", info.Command)
	}
	if cmd := UpdateCommand("bad repo; rm -rf /"); cmd != "" {
		t.Fatalf("expected invalid repo rejected, got %q", cmd)
	}
}
