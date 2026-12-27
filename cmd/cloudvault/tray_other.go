//go:build !windows

package main

import (
	"fmt"
	"os"

	"cloudvault/internal/engine"
	"cloudvault/internal/webui"
)

func runWithTray(_ *engine.Engine, ui *webui.Server, _ string, hidden bool, sigCh <-chan os.Signal, shutdown func()) {
	if !hidden {
		go webui.OpenAppWindow(ui.LaunchURL())
	}
	fmt.Printf("CloudVault Drive running. Dashboard: %s\n", ui.LaunchURL())
	<-sigCh
	shutdown()
}
