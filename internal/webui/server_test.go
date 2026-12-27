package webui

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"cloudvault/internal/config"
	"cloudvault/internal/engine"
)

func TestWebUISecurityAndEndpoints(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Defaults()
	eng := engine.New(engine.Options{DataDir: dir, Config: cfg})
	srv := New(eng)
	launchURL, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	base := strings.Split(launchURL, "/?token=")[0]

	// 1. Unauthenticated root must return 403.
	resp, err := http.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", resp.StatusCode)
	}

	// 2. Bad token must return 403.
	resp, err = http.Get(base + "/?token=deadbeef")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 with wrong token, got %d", resp.StatusCode)
	}

	// 3. Valid token sets HttpOnly SameSite=Strict cookie and redirects to /.
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err = client.Get(launchURL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "CloudVault Drive") {
		t.Fatalf("expected 200 dashboard HTML, got status=%d", resp.StatusCode)
	}
	if resp.Header.Get("Content-Security-Policy") == "" || resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing security headers: %+v", resp.Header)
	}

	// 4. /api/state works with session cookie and exposes no secrets.
	resp, err = client.Get(base + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	stateBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.Contains(string(stateBody), "apiHash") || strings.Contains(string(stateBody), "masterKey") {
		t.Fatalf("unexpected /api/state response: status=%d body=%s", resp.StatusCode, stateBody)
	}

	// 5. Cross-origin Origin header must be blocked (anti-CSRF).
	req, _ := http.NewRequest("GET", base+"/api/state", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-origin request, got %d", resp.StatusCode)
	}
}
