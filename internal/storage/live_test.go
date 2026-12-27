package storage

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"cloudvault/internal/config"
)

func TestLiveValidateAPIKey(t *testing.T) {
	if os.Getenv("CLOUDVAULT_LIVE_TEST") != "1" {
		t.Skip("set CLOUDVAULT_LIVE_TEST=1 to validate credentials against Telegram")
	}
	config.LoadDotEnv("../../.env")
	idStr := strings.TrimSpace(os.Getenv("CLOUDVAULT_API_ID"))
	hash := strings.TrimSpace(os.Getenv("CLOUDVAULT_API_HASH"))
	apiID, err := strconv.Atoi(idStr)
	if err != nil || apiID <= 0 || len(hash) != 32 {
		t.Fatal("CLOUDVAULT_API_ID or CLOUDVAULT_API_HASH missing/invalid in .env")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := ValidateAPIKey(ctx, apiID, hash); err != nil {
		t.Fatalf("Telegram rejected or failed to validate key (api_id=%d): %v", apiID, err)
	}
	t.Logf("Telegram ACCEPTED api_id=%d (auth.exportLoginToken succeeded)", apiID)
}
