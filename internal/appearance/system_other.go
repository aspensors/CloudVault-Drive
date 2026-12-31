//go:build !windows

package appearance

import (
	"os"
	"strings"
)

// SystemTheme uses lightweight environment hints on Linux/macOS and falls back to "dark".
func SystemTheme() string {
	gtk := strings.ToLower(os.Getenv("GTK_THEME"))
	if strings.Contains(gtk, "light") {
		return "light"
	}
	return "dark"
}
