package appearance

import (
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestLookJSONParsingUnknownFieldsAndGlassWashes(t *testing.T) {
	dir := t.TempDir()
	lookPath := filepath.Join(dir, "look.json")
	raw := `{
		"version": 1,
		"theme": "dark",
		"theme_setting": "system",
		"language": "en",
		"accent": "#29f7ff",
		"font": "Segoe UI Variable Text",
		"text_percent": 140,
		"material": "glass",
		"future_unknown_field": {"nested": [1, 2, 3]},
		"glass": {"frost": 52, "tint": 50, "refraction": 67, "saturation": 62, "surface": 50},
		"colors": {
			"window": "#20202066",
			"sidebar": "#00000000",
			"content": "#14141473",
			"card": "not-a-color",
			"accent": "#29f7ff",
			"accent_text": "#000000e6",
			"danger": "#ff99a4"
		}
	}`
	if err := os.WriteFile(lookPath, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	addon := true
	m := NewManager(Options{
		LookPath:  lookPath,
		DataDir:   dir,
		AddonMode: &addon,
	})
	res := m.Resolve()
	if res.Source != "look.json" || res.Theme != "dark" || res.Language != "en" {
		t.Fatalf("unexpected resolved metadata: %+v", res)
	}
	if res.TextPercent != 125 {
		t.Fatalf("expected text_percent clamped to 125, got %d", res.TextPercent)
	}
	if res.Colors.Accent != "#29F7FF" || res.Colors.AccentText != "#000000E6" {
		t.Fatalf("expected normalized hex colors, got accent=%s accentText=%s", res.Colors.Accent, res.Colors.AccentText)
	}
	if res.Colors.Card != "#252525" {
		t.Fatalf("invalid color should fall back to preset card color, got %s", res.Colors.Card)
	}
	if res.EffectiveBackdrop != "acrylic" || res.Colors.Sidebar != "#00000000" {
		t.Fatalf("expected glass fallback to acrylic with clear sidebar, got backdrop=%s sidebar=%s", res.EffectiveBackdrop, res.Colors.Sidebar)
	}
	if math.Abs(res.GlassWindowAlpha-0.18) > 0.001 || math.Abs(res.GlassContentAlpha-0.22) > 0.001 {
		t.Fatalf("unexpected dark surface=50 alphas: win=%v content=%v", res.GlassWindowAlpha, res.GlassContentAlpha)
	}

	// Verify interpolation points from docs/addons/look.md.
	w0, c0 := GlassWashes(0, false)
	w50, c50 := GlassWashes(50, false)
	w100, c100 := GlassWashes(100, false)
	w75, c75 := GlassWashes(75, true)
	if w0 != 0 || c0 != 0 || math.Abs(w50-0.20) > 0.001 || math.Abs(c50-0.35) > 0.001 || math.Abs(w100-0.30) > 0.001 || math.Abs(c100-0.50) > 0.001 {
		t.Fatalf("unexpected light glass washes: (%v,%v) (%v,%v) (%v,%v)", w0, c0, w50, c50, w100, c100)
	}
	if math.Abs(w75-0.29) > 0.001 || math.Abs(c75-0.335) > 0.001 {
		t.Fatalf("unexpected dark surface=75 interpolation: (%v,%v)", w75, c75)
	}
}

func TestLookLiveReloadAtomicRenameAndBadJSONFallback(t *testing.T) {
	dir := t.TempDir()
	lookPath := filepath.Join(dir, "look.json")
	writeAtomic := func(s string) {
		tmp := lookPath + ".tmp"
		if err := os.WriteFile(tmp, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, lookPath); err != nil {
			t.Fatal(err)
		}
	}

	writeAtomic(`{"version":1,"theme":"dark","language":"en","accent":"#29F7FF","material":"mica"}`)
	var changes atomic.Int32
	m := NewManager(Options{
		LookPath: lookPath,
		DataDir:  dir,
		OnChange: func(_ Resolved) { changes.Add(1) },
	})
	m.Start()
	defer m.Stop()

	if m.Resolve().Theme != "dark" || m.Resolve().Material != "mica" {
		t.Fatalf("unexpected initial look: %+v", m.Resolve())
	}

	// Corrupt write must preserve last valid snapshot.
	writeAtomic(`{"version":1,"theme":"light", broken json`)
	time.Sleep(50 * time.Millisecond)
	if m.ReloadNow() {
		t.Fatal("malformed look.json must not trigger change")
	}
	if m.Resolve().Theme != "dark" || m.Resolve().Colors.Accent != "#29F7FF" {
		t.Fatalf("last valid snapshot was overwritten: %+v", m.Resolve())
	}

	// Valid atomic rename updates theme, material, language, and fires callback.
	writeAtomic(`{"version":1,"theme":"light","language":"ru","accent":"#0067C0","material":"solid","text_percent":112}`)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if m.Resolve().Theme == "light" && changes.Load() >= 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	got := m.Resolve()
	if got.Theme != "light" || got.Language != "ru" || got.Material != "solid" || got.TextPercent != 112 || changes.Load() == 0 {
		t.Fatalf("expected atomic rename reload, got %+v changes=%d", got, changes.Load())
	}
}

func TestThemeTOMLParserSecurityAndClamping(t *testing.T) {
	dir := t.TempDir()
	themesDir := filepath.Join(dir, "themes")
	nordDir := filepath.Join(themesDir, "Nord")
	if err := os.MkdirAll(nordDir, 0o700); err != nil {
		t.Fatal(err)
	}
	toml := `
font = "Fira Code"
text_percent = 50

[appearance]
backdrop = "micaalt"

[dark]
window_bg = "#2E3440"
accent = "#88C0D0"
card_bg = "#3B4252CC"
danger = "red; background:url(https://evil.example)"

[light]
accent = "#5E81AC"

[[file_colors]]
extensions = ["go"]
color = "#00ADD8"
`
	if err := os.WriteFile(filepath.Join(nordDir, "theme.toml"), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}

	// Attempt CSS injection font in another theme.
	badDir := filepath.Join(themesDir, "Injected")
	if err := os.MkdirAll(badDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, "theme.toml"), []byte("font = \"Arial; } body { background:url(x) \"\ntext_percent = 200\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Path traversal setting must normalize back to "auto".
	if got := NormalizeThemeSetting("theme:../../Windows"); got != "auto" {
		t.Fatalf("expected traversal rejected, got %q", got)
	}
	if got := SanitizeFont("Segoe; url(evil)"); got != "" {
		t.Fatalf("expected CSS injection font rejected, got %q", got)
	}

	m := NewManager(Options{
		DataDir:     dir,
		LookPath:    filepath.Join(dir, "missing-look.json"),
		SystemTheme: func() string { return "dark" },
		Prefs:       Preferences{ThemeSetting: "theme:Nord", MaterialSetting: "auto"},
	})
	res := m.Resolve()
	if res.Source != "theme.toml" || res.Font != "Fira Code" || res.TextPercent != 75 || res.Material != "mica_alt" {
		t.Fatalf("unexpected Nord theme resolve: %+v", res)
	}
	if res.Colors.Accent != "#88C0D0" || res.Colors.Window != "#2E3440" || res.Colors.Card != "#3B4252CC" {
		t.Fatalf("unexpected Nord colors: %+v", res.Colors)
	}
	if res.Colors.Danger != "#FF99A4" {
		t.Fatalf("invalid danger color should fall back, got %s", res.Colors.Danger)
	}

	inj := m.SetPrefs(Preferences{ThemeSetting: "theme:Injected"})
	if inj.Font != DefaultFont || inj.TextPercent != 125 {
		t.Fatalf("expected injected font ignored and percent clamped to 125, got font=%q pct=%d", inj.Font, inj.TextPercent)
	}

	if len(ScanThemesDir(themesDir)) != 2 {
		t.Fatalf("expected 2 valid local themes, got %d", len(ScanThemesDir(themesDir)))
	}
}

func TestDetectAddonMode(t *testing.T) {
	t.Setenv("RUSTYFILES_LOOK", "")
	if !DetectAddonMode(`C:\Users\demo\AppData\Local\rustyfiles-addons\cloudvault-drive\1.1.0\cloudvault-drive.exe`) {
		t.Fatal("expected rustyfiles-addons path to enable addon mode")
	}
	if DetectAddonMode(`C:\Apps\CloudVault\CloudVault.exe`) {
		t.Fatal("standalone path should not enable addon mode")
	}
	t.Setenv("RUSTYFILES_LOOK", `C:\temp\look.json`)
	if !DetectAddonMode(`C:\Apps\CloudVault\CloudVault.exe`) {
		t.Fatal("RUSTYFILES_LOOK env should enable addon mode")
	}
}
