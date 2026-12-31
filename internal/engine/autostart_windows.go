//go:build windows

package engine

import (
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// SetAutostart adds or removes CloudVaultDrive's HKCU Run entry.
func SetAutostart(enabled bool) error { return setAutostart(enabled) }

func autostartSupported() bool { return true }

func setAutostart(enabled bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enabled {
		err := k.DeleteValue("CloudVaultDrive")
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if !strings.HasPrefix(exe, `"`) {
		exe = `"` + exe + `" --hidden`
	}
	return k.SetStringValue("CloudVaultDrive", exe)
}
