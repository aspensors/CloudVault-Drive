package storage

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gotd/td/tgerr"
)

func TestFormatError(t *testing.T) {
	if FormatError(nil) != nil {
		t.Fatal("expected nil for nil error")
	}
	fw := tgerr.New(420, "FLOOD_WAIT_28")
	if got := FormatError(fw).Error(); !strings.Contains(got, "FLOOD_WAIT") || !strings.Contains(got, "28s") {
		t.Fatalf("unexpected flood wait message: %q", got)
	}
	if got := FormatError(context.DeadlineExceeded).Error(); !strings.Contains(got, "VPN") {
		t.Fatalf("unexpected deadline message: %q", got)
	}
	if got := FormatError(errors.New("rpc error code 400: API_ID_INVALID")).Error(); !strings.Contains(got, "API_ID_INVALID") {
		t.Fatalf("unexpected api key message: %q", got)
	}
	plain := errors.New("something else")
	if FormatError(plain) != plain {
		t.Fatal("expected unrelated error to pass through unchanged")
	}
}
