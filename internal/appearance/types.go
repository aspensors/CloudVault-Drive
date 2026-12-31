package appearance

// Palette matches the rustyfiles look.json v1 colors contract.
type Palette struct {
	Window        string `json:"window"`
	Sidebar       string `json:"sidebar"`
	Content       string `json:"content"`
	Card          string `json:"card"`
	Text          string `json:"text"`
	TextSecondary string `json:"text_secondary"`
	TextTertiary  string `json:"text_tertiary"`
	Border        string `json:"border"`
	Divider       string `json:"divider"`
	Accent        string `json:"accent"`
	AccentText    string `json:"accent_text"`
	Hover         string `json:"hover"`
	Pressed       string `json:"pressed"`
	Selection     string `json:"selection"`
	Danger        string `json:"danger"`
}

// GlassParams holds the five 0-100 HyperGlass controls from look.json v1.
type GlassParams struct {
	Frost      float64 `json:"frost"`
	Tint       float64 `json:"tint"`
	Refraction float64 `json:"refraction"`
	Saturation float64 `json:"saturation"`
	Surface    float64 `json:"surface"`
}

// LookFile is the parsed representation of rustyfiles look.json (v1).
// Unknown fields are intentionally ignored for forward compatibility.
type LookFile struct {
	Version      int          `json:"version"`
	Theme        string       `json:"theme"`
	ThemeSetting string       `json:"theme_setting"`
	Language     string       `json:"language"`
	Accent       string       `json:"accent"`
	Font         string       `json:"font"`
	TextPercent  int          `json:"text_percent"`
	Material     string       `json:"material"`
	Glass        *GlassParams `json:"glass"`
	Colors       Palette      `json:"colors"`
}

// Preferences are user-selected overrides stored in CloudVault config.json.
type Preferences struct {
	ThemeSetting    string `json:"themeSetting"`    // "auto" | "system" | "light" | "dark" | "black" | preset ID | "theme:<folder>"
	MaterialSetting string `json:"materialSetting"` // "auto" | "mica" | "micaalt" | "acrylic" | "solid"
	LanguageSetting string `json:"languageSetting"` // "auto" | "en" | "ru"
}

// ThemeInfo describes a built-in preset or discovered local theme.toml folder.
type ThemeInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Source      string `json:"source"` // "builtin" | "local"
	Mode        string `json:"mode,omitempty"`
	HasDark     bool   `json:"hasDark"`
	HasLight    bool   `json:"hasLight"`
	Font        string `json:"font,omitempty"`
	TextPercent int    `json:"textPercent,omitempty"`
	Backdrop    string `json:"backdrop,omitempty"`
}

// Resolved is the sanitized appearance snapshot pushed to the UI and Windows DWM layer.
type Resolved struct {
	Source            string       `json:"source"` // "look.json" | "cli" | "system" | "preset" | "theme.toml"
	Theme             string       `json:"theme"`  // "light" | "dark" | "black"
	ThemeSetting      string       `json:"themeSetting"`
	ActiveThemeID     string       `json:"activeThemeId"`
	Language          string       `json:"language"` // "en" | "ru"
	LanguageSetting   string       `json:"languageSetting"`
	Font              string       `json:"font"`
	TextPercent       int          `json:"textPercent"`
	Material          string       `json:"material"`          // "mica" | "mica_alt" | "acrylic" | "solid" | "glass"
	MaterialSetting   string       `json:"materialSetting"`   // "auto" | "mica" | "micaalt" | "acrylic" | "solid"
	EffectiveBackdrop string       `json:"effectiveBackdrop"` // "mica" | "mica_alt" | "acrylic" | "solid"
	Glass             *GlassParams `json:"glass,omitempty"`
	GlassWindowAlpha  float64      `json:"glassWindowAlpha,omitempty"`
	GlassContentAlpha float64      `json:"glassContentAlpha,omitempty"`
	Colors            Palette      `json:"colors"`
	AddonMode         bool         `json:"addonMode"`
	LookPath          string       `json:"lookPath,omitempty"`
	LookLoaded        bool         `json:"lookLoaded"`
	ThemesDir         string       `json:"themesDir"`
}

// Preset represents one built-in appearance preset.
type Preset struct {
	ID       string
	Name     string
	Mode     string // "dark" | "light" | "black"
	Material string
	Palette  Palette
}

// DefaultFont is the cross-platform readable fallback stack primary family.
const DefaultFont = "Segoe UI Variable Text"

// BuiltinPresets returns the 5 built-in presets (Default Dark, Default Light, Black, Charcoal, Deep Tide).
func BuiltinPresets() []Preset {
	return []Preset{
		{
			ID:       "default-dark",
			Name:     "Default Dark",
			Mode:     "dark",
			Material: "mica",
			Palette: Palette{
				Window:        "#202020",
				Sidebar:       "#191919",
				Content:       "#141414",
				Card:          "#252525",
				Text:          "#FFFFFFF0",
				TextSecondary: "#FFFFFFB3",
				TextTertiary:  "#FFFFFF75",
				Border:        "#FFFFFF18",
				Divider:       "#FFFFFF14",
				Accent:        "#29F7FF",
				AccentText:    "#000000E6",
				Hover:         "#FFFFFF12",
				Pressed:       "#FFFFFF1C",
				Selection:     "#FFFFFF18",
				Danger:        "#FF99A4",
			},
		},
		{
			ID:       "default-light",
			Name:     "Default Light",
			Mode:     "light",
			Material: "mica",
			Palette: Palette{
				Window:        "#F3F3F3",
				Sidebar:       "#EAEAEA",
				Content:       "#FAFAFA",
				Card:          "#FFFFFF",
				Text:          "#1A1A1AE6",
				TextSecondary: "#1A1A1AB3",
				TextTertiary:  "#1A1A1A80",
				Border:        "#00000018",
				Divider:       "#00000014",
				Accent:        "#0067C0",
				AccentText:    "#FFFFFF",
				Hover:         "#0000000C",
				Pressed:       "#00000014",
				Selection:     "#00000010",
				Danger:        "#C42B1C",
			},
		},
		{
			ID:       "black",
			Name:     "Black",
			Mode:     "black",
			Material: "solid",
			Palette: Palette{
				Window:        "#000000",
				Sidebar:       "#000000",
				Content:       "#080808",
				Card:          "#121212",
				Text:          "#FFFFFFF0",
				TextSecondary: "#FFFFFFB3",
				TextTertiary:  "#FFFFFF75",
				Border:        "#FFFFFF22",
				Divider:       "#FFFFFF1A",
				Accent:        "#29F7FF",
				AccentText:    "#000000E6",
				Hover:         "#FFFFFF14",
				Pressed:       "#FFFFFF20",
				Selection:     "#FFFFFF1A",
				Danger:        "#FF99A4",
			},
		},
		{
			ID:       "charcoal",
			Name:     "Charcoal",
			Mode:     "dark",
			Material: "solid",
			Palette: Palette{
				Window:        "#1B1D21",
				Sidebar:       "#16181C",
				Content:       "#202328",
				Card:          "#282C33",
				Text:          "#ECEFF4",
				TextSecondary: "#BAC2CF",
				TextTertiary:  "#8892A2",
				Border:        "#FFFFFF1A",
				Divider:       "#FFFFFF14",
				Accent:        "#7AB8FF",
				AccentText:    "#0A1624",
				Hover:         "#FFFFFF10",
				Pressed:       "#FFFFFF1A",
				Selection:     "#7AB8FF24",
				Danger:        "#FF99A4",
			},
		},
		{
			ID:       "deep-tide",
			Name:     "Deep Tide",
			Mode:     "dark",
			Material: "acrylic",
			Palette: Palette{
				Window:        "#0B1821",
				Sidebar:       "#081219",
				Content:       "#0E202C",
				Card:          "#142B3A",
				Text:          "#E8F3FA",
				TextSecondary: "#A9C4D6",
				TextTertiary:  "#7492A6",
				Border:        "#FFFFFF1A",
				Divider:       "#FFFFFF14",
				Accent:        "#38BDF8",
				AccentText:    "#041824",
				Hover:         "#FFFFFF10",
				Pressed:       "#FFFFFF1A",
				Selection:     "#38BDF824",
				Danger:        "#FF8FA3",
			},
		},
	}
}

func presetByID(id string) (Preset, bool) {
	for _, p := range BuiltinPresets() {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// GlassWashes linearly interpolates the rustyfiles look.md glass surface opacity table.
// Surface is clamped to [0, 100]:
//
//	0   -> 0 / 0
//	50  -> 0.18 / 0.22 (dark) | 0.20 / 0.35 (light)
//	100 -> 0.40 / 0.45 (dark) | 0.30 / 0.50 (light)
func GlassWashes(surface float64, dark bool) (windowAlpha, contentAlpha float64) {
	if surface < 0 {
		surface = 0
	} else if surface > 100 {
		surface = 100
	}
	var w50, c50, w100, c100 float64
	if dark {
		w50, c50, w100, c100 = 0.18, 0.22, 0.40, 0.45
	} else {
		w50, c50, w100, c100 = 0.20, 0.35, 0.30, 0.50
	}
	if surface <= 50 {
		t := surface / 50.0
		return w50 * t, c50 * t
	}
	t := (surface - 50.0) / 50.0
	return w50 + (w100-w50)*t, c50 + (c100-c50)*t
}
