package appearance

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// SanitizeColor validates strictly #RRGGBB or #RRGGBBAA (alpha last).
func SanitizeColor(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if len(s) != 7 && len(s) != 9 {
		return "", false
	}
	if s[0] != '#' {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return "", false
		}
	}
	return strings.ToUpper(s), true
}

// ApplyAlpha replaces the alpha channel of a validated #RRGGBB or #RRGGBBAA color.
func ApplyAlpha(hexColor string, alpha float64) string {
	clean, ok := SanitizeColor(hexColor)
	if !ok {
		return hexColor
	}
	if alpha < 0 {
		alpha = 0
	} else if alpha > 1 {
		alpha = 1
	}
	a := int(math.Round(alpha * 255))
	return fmt.Sprintf("%s%02X", clean[:7], a)
}

// SanitizeFont rejects CSS injection tokens and returns a safe font family name or "".
func SanitizeFont(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len([]rune(s)) > 64 {
		return ""
	}
	low := strings.ToLower(s)
	if strings.Contains(low, "url(") || strings.Contains(low, "expression(") {
		return ""
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '_' {
			continue
		}
		return ""
	}
	return s
}

// NormalizeMaterial maps accepted material names to canonical look.json tokens.
func NormalizeMaterial(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mica":
		return "mica"
	case "micaalt", "mica_alt":
		return "mica_alt"
	case "acrylic":
		return "acrylic"
	case "solid":
		return "solid"
	case "glass":
		return "glass"
	default:
		return ""
	}
}

// NormalizeMaterialSetting validates user-selectable material overrides.
func NormalizeMaterialSetting(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return "auto"
	case "mica":
		return "mica"
	case "micaalt", "mica_alt":
		return "micaalt"
	case "acrylic":
		return "acrylic"
	case "solid":
		return "solid"
	default:
		return "auto"
	}
}

// NormalizeThemeSetting validates persisted theme preferences.
func NormalizeThemeSetting(raw string) string {
	s := strings.TrimSpace(raw)
	switch strings.ToLower(s) {
	case "", "auto":
		return "auto"
	case "system":
		return "system"
	case "light":
		return "light"
	case "dark":
		return "dark"
	case "black":
		return "black"
	case "default-dark", "default-light", "charcoal", "deep-tide":
		return strings.ToLower(s)
	}
	if strings.HasPrefix(s, "theme:") {
		name := strings.TrimPrefix(s, "theme:")
		if isSafeThemeName(name) {
			return "theme:" + name
		}
	}
	return "auto"
}

// NormalizeLanguageSetting validates persisted language preferences.
func NormalizeLanguageSetting(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "en":
		return "en"
	case "ru":
		return "ru"
	default:
		return "auto"
	}
}

// ResolveSupportedLang maps a look.json or CLI language tag to a supported UI language.
// Returns "" if raw is empty or "system".
func ResolveSupportedLang(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "system" {
		return ""
	}
	if s == "ru" || strings.HasPrefix(s, "ru-") || strings.HasPrefix(s, "ru_") {
		return "ru"
	}
	return "en"
}

// isSafeThemeName forbids path traversal, hidden folders, and separators.
func isSafeThemeName(name string) bool {
	if name == "" || len(name) > 80 {
		return false
	}
	if strings.HasPrefix(name, ".") || strings.Contains(name, "..") {
		return false
	}
	if strings.ContainsAny(name, `/\:*?"<>|`) {
		return false
	}
	return true
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampFloat(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func mergePalette(base, overlay Palette) Palette {
	apply := func(dst *string, src string) {
		if c, ok := SanitizeColor(src); ok {
			*dst = c
		}
	}
	apply(&base.Window, overlay.Window)
	apply(&base.Sidebar, overlay.Sidebar)
	apply(&base.Content, overlay.Content)
	apply(&base.Card, overlay.Card)
	apply(&base.Text, overlay.Text)
	apply(&base.TextSecondary, overlay.TextSecondary)
	apply(&base.TextTertiary, overlay.TextTertiary)
	apply(&base.Border, overlay.Border)
	apply(&base.Divider, overlay.Divider)
	apply(&base.Accent, overlay.Accent)
	apply(&base.AccentText, overlay.AccentText)
	apply(&base.Hover, overlay.Hover)
	apply(&base.Pressed, overlay.Pressed)
	apply(&base.Selection, overlay.Selection)
	apply(&base.Danger, overlay.Danger)
	return base
}

func parseTOMLString(val string) (string, bool) {
	v := strings.TrimSpace(val)
	if len(v) < 2 {
		return "", false
	}
	quote := v[0]
	if quote != '"' && quote != '\'' {
		return "", false
	}
	var out strings.Builder
	escaped := false
	for i := 1; i < len(v); i++ {
		ch := v[i]
		if quote == '"' {
			if escaped {
				switch ch {
				case '"', '\\':
					out.WriteByte(ch)
				case 'n':
					out.WriteByte('\n')
				case 't':
					out.WriteByte('\t')
				default:
					out.WriteByte(ch)
				}
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
		}
		if ch == quote {
			rest := strings.TrimSpace(v[i+1:])
			if rest != "" && !strings.HasPrefix(rest, "#") {
				return "", false
			}
			return out.String(), true
		}
		out.WriteByte(ch)
	}
	return "", false
}

func parseTOMLInt(val string) (int, bool) {
	if idx := strings.IndexByte(val, '#'); idx >= 0 {
		val = val[:idx]
	}
	v := strings.TrimSpace(val)
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, false
	}
	return n, true
}
