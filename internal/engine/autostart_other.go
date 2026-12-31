//go:build !windows

package engine

// SetAutostart is a harmless no-op outside Windows.
func SetAutostart(enabled bool) error { return setAutostart(enabled) }

func autostartSupported() bool { return false }

func setAutostart(_ bool) error { return nil }
