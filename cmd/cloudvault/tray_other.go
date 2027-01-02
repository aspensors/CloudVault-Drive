//go:build !windows && !(linux && gui)

package main

import (
	"fmt"
	"os"

	"cloudvault/internal/engine"
	"cloudvault/internal/webui"
)

func runWithTray(eng *engine.Engine, ui *webui.Server, _ string, hidden bool, sigCh <-chan os.Signal, shutdown func()) {
	eng.SetHasTray(false)
	setInstanceShowHandler(func() {
		go webui.OpenAppWindow(ui.LaunchURL())
	})
	defer setInstanceShowHandler(nil)

	if !hidden {
		go webui.OpenAppWindow(ui.LaunchURL())
	}
	fmt.Printf("CloudVault Drive running. Dashboard: %s\n", ui.LaunchURL())
	select {
	case <-sigCh:
	case <-ui.QuitCh():
	}
	shutdown()
}
