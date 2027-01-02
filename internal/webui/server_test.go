package webui

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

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
	if !strings.Contains(string(stateBody), `"preflight"`) {
		t.Fatalf("expected preflight field in /api/state: %s", stateBody)
	}

	// 5. Export & import backup endpoints.
	resp, err = client.Get(base + "/api/backup/export")
	if err != nil {
		t.Fatal(err)
	}
	expBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Disposition"), "cloudvault-metadata-") {
		t.Fatalf("unexpected export response: status=%d disp=%q", resp.StatusCode, resp.Header.Get("Content-Disposition"))
	}
	impPayload, _ := json.Marshal(map[string]string{"envelope": string(expBody)})
	resp, err = client.Post(base+"/api/backup/import", "application/json", bytes.NewReader(impPayload))
	if err != nil {
		t.Fatal(err)
	}
	impResp, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(impResp), `"ok":true`) {
		t.Fatalf("unexpected import response: status=%d body=%s", resp.StatusCode, impResp)
	}

	// 6. Preflight open rejects unknown targets (allowlist only).
	resp, err = client.Post(base+"/api/preflight/open", "application/json", strings.NewReader(`{"target":"https://evil.example"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for disallowed preflight target, got %d", resp.StatusCode)
	}

	// 7. Cross-origin Origin header must be blocked (anti-CSRF).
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

	// 8. Appearance & themes endpoints.
	resp, err = client.Get(base + "/api/themes")
	if err != nil {
		t.Fatal(err)
	}
	themesBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(themesBody), `"default-dark"`) || !strings.Contains(string(themesBody), `"deep-tide"`) {
		t.Fatalf("unexpected /api/themes response: status=%d body=%s", resp.StatusCode, themesBody)
	}
	resp, err = client.Post(base+"/api/appearance", "application/json", strings.NewReader(`{"themeSetting":"default-light","materialSetting":"solid","languageSetting":"en"}`))
	if err != nil {
		t.Fatal(err)
	}
	apBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(apBody), `"theme":"light"`) || !strings.Contains(string(apBody), `"language":"en"`) {
		t.Fatalf("unexpected POST /api/appearance response: status=%d body=%s", resp.StatusCode, apBody)
	}
	resp, err = client.Get(base + "/api/appearance")
	if err != nil {
		t.Fatal(err)
	}
	apGet, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(apGet), `"activeThemeId":"default-light"`) {
		t.Fatalf("unexpected GET /api/appearance response: status=%d body=%s", resp.StatusCode, apGet)
	}
}

func TestWebUIAddonModeHidesUpdates(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{UpdateTag: "v9.9.9", UpdateURL: "https://github.com/aspensors/CloudVault-Drive/releases/tag/v9.9.9"}
	cfg.Defaults()
	addon := true
	eng := engine.New(engine.Options{DataDir: dir, Config: cfg, AddonMode: &addon})
	srv := New(eng)
	launchURL, err := srv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	base := strings.Split(launchURL, "/?token=")[0]
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	if resp, err := client.Get(launchURL); err != nil {
		t.Fatal(err)
	} else {
		_ = resp.Body.Close()
	}

	resp, err := client.Get(base + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	var st engine.State
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		_ = resp.Body.Close()
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if !st.AddonMode || st.Update.Available {
		t.Fatalf("expected addonMode=true and update hidden, got addonMode=%v update=%+v", st.AddonMode, st.Update)
	}

	resp, err = client.Post(base+"/api/update/check", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	updBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(updBody), `"available":false`) {
		t.Fatalf("expected /api/update/check suppressed in addon mode, got status=%d body=%s", resp.StatusCode, updBody)
	}
}

func TestOpenBrowserURLLogsErrorsAndValidatesScheme(t *testing.T) {
	var logs []string
	SetOpenLogFunc(func(s string) { logs = append(logs, s) })
	defer SetOpenLogFunc(nil)

	// Missing xdg-open must log instead of swallowing error silently.
	openBrowserURLWith("linux",
		func(string) (string, error) { return "", errors.New("not found") },
		func(string, ...string) error { t.Fatal("startFn must not be called"); return nil },
		"http://127.0.0.1:12345/?token=abc",
	)
	if len(logs) != 1 || !strings.Contains(logs[0], "xdg-open not found") {
		t.Fatalf("expected missing xdg-open log, got %v", logs)
	}

	// Failing xdg-open must also log clearly.
	logs = nil
	openBrowserURLWith("linux",
		func(string) (string, error) { return "/usr/bin/xdg-open", nil },
		func(string, ...string) error { return errors.New("exit 3") },
		"http://127.0.0.1:12345/?token=abc",
	)
	if len(logs) != 1 || !strings.Contains(logs[0], "Failed to launch xdg-open") {
		t.Fatalf("expected failing xdg-open log, got %v", logs)
	}

	// Non-HTTP(S) external URLs must be rejected cleanly.
	logs = nil
	OpenExternalURL("file:///etc/passwd")
	OpenExternalURL("javascript:alert(1)")
	if len(logs) != 2 || !strings.Contains(logs[0], "Refused") || !strings.Contains(logs[1], "Refused") {
		t.Fatalf("expected refused external URL logs, got %v", logs)
	}
}

func TestQuitEndpointRequiresAuthAndClosesQuitCh(t *testing.T) {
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
	unauth, err := http.Post(base+"/api/quit", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = unauth.Body.Close()
	if unauth.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthenticated /api/quit, got %d", unauth.StatusCode)
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	if resp, err := client.Get(launchURL); err != nil {
		t.Fatal(err)
	} else {
		_ = resp.Body.Close()
	}

	resp, err := client.Post(base+"/api/quit", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for authenticated /api/quit, got %d", resp.StatusCode)
	}

	select {
	case <-srv.QuitCh():
	case <-time.After(time.Second):
		t.Fatal("expected QuitCh to close after POST /api/quit")
	}
}
