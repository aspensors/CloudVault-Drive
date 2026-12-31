package appearance

import (
	"bytes"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	maxLookJSONBytes = 256 * 1024
	watchInterval    = time.Second
)

// Options configures a new appearance Manager.
type Options struct {
	ExePath      string
	DataDir      string
	LookPath     string // optional override (used in tests)
	CLITheme     string // "", "system", "light", "dark", "black"
	CLILang      string // "", "system", "en", "ru"
	FallbackLang string // existing app language ("ru" | "en")
	AddonMode    *bool  // optional override (used in tests)
	Prefs        Preferences
	OnChange     func(Resolved)
	SystemTheme  func() string // optional override (used in tests)
}

// LookFilePath returns RUSTYFILES_LOOK if set, otherwise <exeDir>/../../look.json.
func LookFilePath(exePath string) string {
	if env := strings.TrimSpace(os.Getenv("RUSTYFILES_LOOK")); env != "" {
		return env
	}
	if exePath == "" {
		return ""
	}
	dir := filepath.Dir(exePath)
	return filepath.Clean(filepath.Join(dir, "..", "..", "look.json"))
}

// DetectAddonMode reports whether CloudVault is running as a rustyfiles add-on.
func DetectAddonMode(exePath string) bool {
	if strings.TrimSpace(os.Getenv("RUSTYFILES_LOOK")) != "" {
		return true
	}
	if exePath == "" {
		return false
	}
	norm := strings.ToLower(path.Clean(strings.ReplaceAll(exePath, "\\", "/")))
	return strings.Contains(norm, "/addons/") || strings.Contains(norm, "/rustyfiles-addons/")
}

// Manager loads, watches, validates, and resolves appearance settings from look.json,
// CLI preferences, OS theme, built-in presets, and local theme.toml folders.
type Manager struct {
	mu           sync.Mutex
	lookPath     string
	themesDir    string
	addonMode    bool
	cliTheme     string
	cliLang      string
	fallbackLang string
	prefs        Preferences
	sysThemeFn   func() string
	onChange     func(Resolved)

	lastLookRaw []byte
	lastLook    *LookFile
	lastEmitted []byte

	stopOnce sync.Once
	stopCh   chan struct{}
	doneCh   chan struct{}
	started  bool
}

// NewManager creates an appearance Manager and reads any existing look.json snapshot immediately.
func NewManager(opts Options) *Manager {
	lookPath := opts.LookPath
	if lookPath == "" {
		lookPath = LookFilePath(opts.ExePath)
	}
	addon := DetectAddonMode(opts.ExePath)
	if opts.AddonMode != nil {
		addon = *opts.AddonMode
	}
	sysFn := opts.SystemTheme
	if sysFn == nil {
		sysFn = SystemTheme
	}
	fbLang := ResolveSupportedLang(opts.FallbackLang)
	if fbLang == "" {
		fbLang = "ru"
	}
	themesDir := ""
	if opts.DataDir != "" {
		themesDir = filepath.Join(opts.DataDir, "themes")
	}
	m := &Manager{
		lookPath:     lookPath,
		themesDir:    themesDir,
		addonMode:    addon,
		cliTheme:     strings.ToLower(strings.TrimSpace(opts.CLITheme)),
		cliLang:      ResolveSupportedLang(opts.CLILang),
		fallbackLang: fbLang,
		prefs: Preferences{
			ThemeSetting:    NormalizeThemeSetting(opts.Prefs.ThemeSetting),
			MaterialSetting: NormalizeMaterialSetting(opts.Prefs.MaterialSetting),
			LanguageSetting: NormalizeLanguageSetting(opts.Prefs.LanguageSetting),
		},
		sysThemeFn: sysFn,
		onChange:   opts.OnChange,
		stopCh:     make(chan struct{}),
		doneCh:     make(chan struct{}),
	}
	m.readLookFile()
	return m
}

// AddonMode reports whether updater/banner should be suppressed for rustyfiles add-on runs.
func (m *Manager) AddonMode() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.addonMode
}

// ThemesDir returns <dataDir>/themes.
func (m *Manager) ThemesDir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.themesDir
}

// SetOnChange updates the live change callback.
func (m *Manager) SetOnChange(fn func(Resolved)) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

// Start launches a lightweight polling watcher for look.json (reopens by path on atomic rename).
func (m *Manager) Start() {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return
	}
	m.started = true
	m.mu.Unlock()

	go func() {
		defer close(m.doneCh)
		ticker := time.NewTicker(watchInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				m.ReloadNow()
			case <-m.stopCh:
				return
			}
		}
	}()
}

// Stop terminates the look.json watcher goroutine cleanly.
func (m *Manager) Stop() {
	m.stopOnce.Do(func() {
		close(m.stopCh)
	})
	m.mu.Lock()
	started := m.started
	m.mu.Unlock()
	if started {
		<-m.doneCh
	}
}

// ReloadNow checks look.json immediately and fires OnChange if the resolved appearance changed.
func (m *Manager) ReloadNow() bool {
	m.mu.Lock()
	changed := m.readLookFile()
	if !changed {
		m.mu.Unlock()
		return false
	}
	res := m.resolveLocked()
	encoded, _ := json.Marshal(res)
	if bytes.Equal(encoded, m.lastEmitted) {
		m.mu.Unlock()
		return false
	}
	m.lastEmitted = encoded
	cb := m.onChange
	m.mu.Unlock()
	if cb != nil {
		cb(res)
	}
	return true
}

// SetPrefs updates persisted user appearance overrides and notifies listeners.
func (m *Manager) SetPrefs(p Preferences) Resolved {
	m.mu.Lock()
	m.prefs = Preferences{
		ThemeSetting:    NormalizeThemeSetting(p.ThemeSetting),
		MaterialSetting: NormalizeMaterialSetting(p.MaterialSetting),
		LanguageSetting: NormalizeLanguageSetting(p.LanguageSetting),
	}
	res := m.resolveLocked()
	m.lastEmitted, _ = json.Marshal(res)
	cb := m.onChange
	m.mu.Unlock()
	if cb != nil {
		cb(res)
	}
	return res
}

// Prefs returns current appearance preferences.
func (m *Manager) Prefs() Preferences {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.prefs
}

// ListThemes returns all built-in presets followed by valid local <dataDir>/themes/*/theme.toml themes.
func (m *Manager) ListThemes() []ThemeInfo {
	m.mu.Lock()
	tdir := m.themesDir
	m.mu.Unlock()
	presets := BuiltinPresets()
	out := make([]ThemeInfo, 0, len(presets)+4)
	for _, p := range presets {
		out = append(out, ThemeInfo{
			ID:       p.ID,
			Name:     p.Name,
			Source:   "builtin",
			Mode:     p.Mode,
			HasDark:  p.Mode == "dark" || p.Mode == "black",
			HasLight: p.Mode == "light",
			Backdrop: p.Material,
		})
	}
	for _, lt := range ScanThemesDir(tdir) {
		out = append(out, ThemeInfo{
			ID:          lt.ID,
			Name:        lt.Name,
			Source:      "local",
			HasDark:     lt.HasDark,
			HasLight:    lt.HasLight,
			Font:        lt.Font,
			TextPercent: lt.TextPercent,
			Backdrop:    lt.Backdrop,
		})
	}
	return out
}

// Resolve returns the current sanitized appearance snapshot.
func (m *Manager) Resolve() Resolved {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.resolveLocked()
}

func (m *Manager) readLookFile() bool {
	if m.lookPath == "" {
		return false
	}
	info, err := os.Stat(m.lookPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxLookJSONBytes {
		return false
	}
	raw, err := os.ReadFile(m.lookPath)
	if err != nil || len(raw) == 0 || len(raw) > maxLookJSONBytes {
		return false
	}
	if bytes.Equal(raw, m.lastLookRaw) {
		return false
	}
	parsed, ok := parseLookJSON(raw)
	if !ok {
		// Retain last valid snapshot on malformed or partial JSON.
		return false
	}
	m.lastLookRaw = append([]byte(nil), raw...)
	m.lastLook = parsed
	return true
}

func parseLookJSON(raw []byte) (*LookFile, bool) {
	var lf LookFile
	if err := json.Unmarshal(raw, &lf); err != nil {
		return nil, false
	}
	if lf.Version < 1 {
		return nil, false
	}
	switch strings.ToLower(strings.TrimSpace(lf.Theme)) {
	case "light", "dark", "black":
		lf.Theme = strings.ToLower(strings.TrimSpace(lf.Theme))
	default:
		lf.Theme = ""
	}
	lf.Language = strings.TrimSpace(lf.Language)
	if c, ok := SanitizeColor(lf.Accent); ok {
		lf.Accent = c
	} else {
		lf.Accent = ""
	}
	lf.Font = SanitizeFont(lf.Font)
	if lf.TextPercent != 0 {
		lf.TextPercent = clampInt(lf.TextPercent, 87, 125)
	}
	lf.Material = NormalizeMaterial(lf.Material)
	if lf.Material == "glass" && lf.Glass != nil {
		g := *lf.Glass
		g.Frost = clampFloat(g.Frost, 0, 100)
		g.Tint = clampFloat(g.Tint, 0, 100)
		g.Refraction = clampFloat(g.Refraction, 0, 100)
		g.Saturation = clampFloat(g.Saturation, 0, 100)
		g.Surface = clampFloat(g.Surface, 0, 100)
		lf.Glass = &g
	} else {
		lf.Glass = nil
	}
	return &lf, true
}

func (m *Manager) resolveLocked() Resolved {
	res := Resolved{
		ThemeSetting:    m.prefs.ThemeSetting,
		MaterialSetting: m.prefs.MaterialSetting,
		LanguageSetting: m.prefs.LanguageSetting,
		Font:            DefaultFont,
		TextPercent:     100,
		AddonMode:       m.addonMode,
		LookPath:        m.lookPath,
		LookLoaded:      m.lastLook != nil,
		ThemesDir:       m.themesDir,
	}

	// 1. Resolve Language: explicit user pref -> look.json (when auto) -> CLI --lang -> fallback config lang.
	switch m.prefs.LanguageSetting {
	case "en", "ru":
		res.Language = m.prefs.LanguageSetting
	default:
		if m.lastLook != nil {
			if l := ResolveSupportedLang(m.lastLook.Language); l != "" {
				res.Language = l
			}
		}
		if res.Language == "" && m.cliLang != "" {
			res.Language = m.cliLang
		}
		if res.Language == "" {
			res.Language = m.fallbackLang
		}
	}

	// 2. Resolve Theme, Palette, Font, TextPercent, Material, and Glass.
	defaultDark, _ := presetByID("default-dark")
	defaultLight, _ := presetByID("default-light")
	applyPreset := func(p Preset, src string) {
		res.Source = src
		res.Theme = p.Mode
		res.ActiveThemeID = p.ID
		res.Material = p.Material
		res.Colors = p.Palette
	}

	switch {
	case m.prefs.ThemeSetting == "auto" && m.lastLook != nil:
		lf := m.lastLook
		mode := lf.Theme
		if mode == "" {
			mode = m.sysThemeFn()
		}
		base := defaultDark
		switch mode {
		case "light":
			base = defaultLight
		case "black":
			base, _ = presetByID("black")
		}
		applyPreset(base, "look.json")
		res.Theme = mode
		res.ActiveThemeID = "look.json"
		res.Colors = mergePalette(base.Palette, lf.Colors)
		if lf.Accent != "" {
			res.Colors.Accent = lf.Accent
		}
		if lf.Font != "" {
			res.Font = lf.Font
		}
		if lf.TextPercent >= 87 && lf.TextPercent <= 125 {
			res.TextPercent = lf.TextPercent
		}
		if lf.Material != "" {
			res.Material = lf.Material
		}
		if res.Theme == "black" {
			res.Material = "solid"
		}
		if res.Material == "glass" {
			g := GlassParams{Frost: 50, Tint: 50, Refraction: 50, Saturation: 50, Surface: 50}
			if lf.Glass != nil {
				g = *lf.Glass
			}
			res.Glass = &g
		}

	case m.prefs.ThemeSetting == "auto" && (m.cliTheme == "light" || m.cliTheme == "dark" || m.cliTheme == "black"):
		id := "default-dark"
		if m.cliTheme == "light" {
			id = "default-light"
		} else if m.cliTheme == "black" {
			id = "black"
		}
		p, _ := presetByID(id)
		applyPreset(p, "cli")

	case m.prefs.ThemeSetting == "auto" || m.prefs.ThemeSetting == "system":
		if m.sysThemeFn() == "light" {
			applyPreset(defaultLight, "system")
		} else {
			applyPreset(defaultDark, "system")
		}

	case strings.HasPrefix(m.prefs.ThemeSetting, "theme:"):
		targetID := m.prefs.ThemeSetting
		var found *ParsedTheme
		for _, lt := range ScanThemesDir(m.themesDir) {
			if lt.ID == targetID {
				cp := lt
				found = &cp
				break
			}
		}
		if found == nil {
			if m.sysThemeFn() == "light" {
				applyPreset(defaultLight, "system")
			} else {
				applyPreset(defaultDark, "system")
			}
		} else {
			useLight := m.sysThemeFn() == "light"
			if useLight && !found.HasLight && found.HasDark {
				useLight = false
			} else if !useLight && !found.HasDark && found.HasLight {
				useLight = true
			}
			base := defaultDark
			overlay := found.Dark
			if useLight {
				base = defaultLight
				overlay = found.Light
			}
			applyPreset(base, "theme.toml")
			res.ActiveThemeID = found.ID
			res.Colors = mergePalette(base.Palette, overlay)
			if found.Font != "" {
				res.Font = found.Font
			}
			if found.TextPercent >= 75 && found.TextPercent <= 125 {
				res.TextPercent = found.TextPercent
			}
			if found.Backdrop != "" {
				res.Material = found.Backdrop
			}
		}

	default:
		id := m.prefs.ThemeSetting
		switch id {
		case "dark":
			id = "default-dark"
		case "light":
			id = "default-light"
		}
		p, ok := presetByID(id)
		if !ok {
			p = defaultDark
		}
		applyPreset(p, "preset")
	}

	// 3. Apply explicit material override (black always keeps solid base per look.md).
	if m.prefs.MaterialSetting != "auto" && res.Theme != "black" {
		if norm := NormalizeMaterial(m.prefs.MaterialSetting); norm != "" {
			res.Material = norm
			res.Glass = nil
		}
	}

	// 4. Compute effective DWM backdrop and honest glass -> acrylic fallback washes.
	switch res.Material {
	case "mica":
		res.EffectiveBackdrop = "mica"
	case "mica_alt":
		res.EffectiveBackdrop = "mica_alt"
	case "acrylic":
		res.EffectiveBackdrop = "acrylic"
	case "glass":
		res.EffectiveBackdrop = "acrylic"
		surface := 50.0
		if res.Glass != nil {
			surface = res.Glass.Surface
		}
		dark := res.Theme != "light"
		wa, ca := GlassWashes(surface, dark)
		res.GlassWindowAlpha = wa
		res.GlassContentAlpha = ca
		res.Colors.Window = ApplyAlpha(res.Colors.Window, wa)
		res.Colors.Content = ApplyAlpha(res.Colors.Content, ca)
		res.Colors.Sidebar = "#00000000"
	default:
		res.Material = "solid"
		res.EffectiveBackdrop = "solid"
	}

	return res
}
