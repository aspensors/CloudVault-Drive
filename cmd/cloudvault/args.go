package main

import "strings"

type cliOptions struct {
	Hidden    bool
	NoTray    bool
	DataDir   string
	Theme      string // "", "system", "light", "dark", "black"
	Lang       string // "", "system", "en", "ru"
	Uninstall  bool
	SoftwareGL bool
}

// parseArgs implements the rustyfiles add-on CLI contract:
// recognizes known flags (--flag, --flag=value, --flag value, or single-dash equivalents)
// and silently ignores any unknown flags and their values.
func parseArgs(args []string) cliOptions {
	var opts cliOptions
	for i := 0; i < len(args); i++ {
		raw := args[i]
		if !strings.HasPrefix(raw, "-") || raw == "-" || raw == "--" {
			continue
		}
		trimmed := strings.TrimLeft(raw, "-")
		name, val, hasEq := strings.Cut(trimmed, "=")
		name = strings.ToLower(name)

		nextVal := func() string {
			if hasEq {
				return val
			}
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				return args[i]
			}
			return ""
		}

		switch name {
		case "hidden":
			opts.Hidden = true
		case "no-tray", "notray":
			opts.NoTray = true
		case "uninstall":
			opts.Uninstall = true
		case "software-gl":
			opts.SoftwareGL = true
		case "data-dir":
			if v := nextVal(); v != "" {
				opts.DataDir = v
			}
		case "theme":
			if v := strings.ToLower(strings.TrimSpace(nextVal())); v == "system" || v == "light" || v == "dark" || v == "black" {
				opts.Theme = v
			}
		case "lang":
			v := strings.ToLower(strings.TrimSpace(nextVal()))
			switch {
			case v == "system":
				opts.Lang = "system"
			case v == "ru" || strings.HasPrefix(v, "ru-") || strings.HasPrefix(v, "ru_"):
				opts.Lang = "ru"
			case v == "en" || strings.HasPrefix(v, "en-") || strings.HasPrefix(v, "en_"):
				opts.Lang = "en"
			}
		default:
			// Silently ignore unknown flags per rustyfiles addons.md.
		}
	}
	return opts
}
