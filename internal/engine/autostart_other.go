//go:build !windows

package engine

func setAutostart(_ bool) error { return nil }
