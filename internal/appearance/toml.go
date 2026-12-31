package appearance

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const maxThemeTOMLBytes = 256 * 1024

// ParsedTheme holds the supported subset of a rustyfiles theme.toml file.
type ParsedTheme struct {
	ID          string
	Name        string
	Font        string
	TextPercent int
	Backdrop    string
	HasDark     bool
	HasLight    bool
	Dark        Palette
	Light       Palette
}

// ParseThemeTOML parses the safe subset of rustyfiles theme.toml:
// top-level font, text_percent (clamped 75..125), [dark], [light], and [appearance].backdrop.
// Unknown keys/sections and malformed lines are safely ignored.
func ParseThemeTOML(id, name string, data []byte) ParsedTheme {
	out := ParsedTheme{ID: id, Name: name}
	section := ""
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[[") {
			section = "ignored"
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			sec := strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			switch sec {
			case "dark", "light", "appearance":
				section = sec
			default:
				section = "ignored"
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		switch section {
		case "":
			switch key {
			case "font":
				if s, ok := parseTOMLString(v); ok {
					if clean := SanitizeFont(s); clean != "" {
						out.Font = clean
					}
				}
			case "text_percent":
				if n, ok := parseTOMLInt(v); ok {
					out.TextPercent = clampInt(n, 75, 125)
				}
			}
		case "appearance":
			if key == "backdrop" {
				if s, ok := parseTOMLString(v); ok {
					if m := NormalizeMaterial(s); m != "" {
						out.Backdrop = m
					}
				}
			}
		case "dark":
			if s, ok := parseTOMLString(v); ok {
				if c, ok := SanitizeColor(s); ok {
					if applyThemeColor(&out.Dark, key, c) {
						out.HasDark = true
					}
				}
			}
		case "light":
			if s, ok := parseTOMLString(v); ok {
				if c, ok := SanitizeColor(s); ok {
					if applyThemeColor(&out.Light, key, c) {
						out.HasLight = true
					}
				}
			}
		}
	}
	return out
}

func applyThemeColor(p *Palette, key, color string) bool {
	switch key {
	case "window_bg", "window":
		p.Window = color
	case "sidebar_bg", "sidebar":
		p.Sidebar = color
	case "content_bg", "content":
		p.Content = color
	case "card_bg", "card":
		p.Card = color
	case "text":
		p.Text = color
	case "text_secondary":
		p.TextSecondary = color
	case "text_tertiary":
		p.TextTertiary = color
	case "border":
		p.Border = color
	case "divider":
		p.Divider = color
	case "accent":
		p.Accent = color
	case "accent_text":
		p.AccentText = color
	case "hover":
		p.Hover = color
	case "pressed":
		p.Pressed = color
	case "selection":
		p.Selection = color
	case "danger":
		p.Danger = color
	default:
		return false
	}
	return true
}

// ScanThemesDir scans <themesDir>/<name>/theme.toml safely (no traversal, no symlinks, <= 256 KiB).
func ScanThemesDir(themesDir string) []ParsedTheme {
	if themesDir == "" {
		return nil
	}
	realRoot, err := filepath.EvalSymlinks(themesDir)
	if err != nil {
		return nil
	}
	realRoot = filepath.Clean(realRoot)
	entries, err := os.ReadDir(realRoot)
	if err != nil {
		return nil
	}
	var out []ParsedTheme
	for _, ent := range entries {
		name := ent.Name()
		if !isSafeThemeName(name) {
			continue
		}
		if ent.Type()&os.ModeSymlink != 0 || !ent.IsDir() {
			continue
		}
		tdir := filepath.Join(realRoot, name)
		realSub, err := filepath.EvalSymlinks(tdir)
		if err != nil || !isWithinDir(realRoot, realSub) {
			continue
		}
		tfile := filepath.Join(realSub, "theme.toml")
		linfo, err := os.Lstat(tfile)
		if err != nil || linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
			continue
		}
		if linfo.Size() <= 0 || linfo.Size() > maxThemeTOMLBytes {
			continue
		}
		realFile, err := filepath.EvalSymlinks(tfile)
		if err != nil || !isWithinDir(realRoot, realFile) {
			continue
		}
		raw, err := os.ReadFile(realFile)
		if err != nil || len(raw) > maxThemeTOMLBytes {
			continue
		}
		out = append(out, ParseThemeTOML("theme:"+name, name, raw))
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func isWithinDir(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}
