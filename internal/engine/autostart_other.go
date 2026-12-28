//go:build !windows

package engine

func autostartSupported() bool { return false }

func setAutostart(_ bool) error { return nil }
