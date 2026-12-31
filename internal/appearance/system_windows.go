//go:build windows

package appearance

import "golang.org/x/sys/windows/registry"

// SystemTheme returns "light" or "dark" based on Windows AppsUseLightTheme.
func SystemTheme() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return "dark"
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return "dark"
	}
	if v == 1 {
		return "light"
	}
	return "dark"
}
