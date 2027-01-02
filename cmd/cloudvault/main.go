package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"cloudvault/internal/config"
	"cloudvault/internal/engine"
	"cloudvault/internal/webui"
)

var optSoftwareGL bool

func main() {
	initDPIAwareness()
	opts := parseArgs(os.Args[1:])
	optSoftwareGL = opts.SoftwareGL

	// Load optional local .env overrides (never hardcoded in source).
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		config.LoadDotEnv(filepath.Join(exeDir, ".env"))
		config.LoadDotEnv(filepath.Join(filepath.Dir(exeDir), ".env"))
	}
	config.LoadDotEnv(".env")

	dataDir := opts.DataDir
	if dataDir == "" {
		dataDir = config.DefaultDataDir()
	}

	// Handle --uninstall before acquireSingleInstance and before opening any window.
	if opts.Uninstall {
		os.Exit(handleUninstall(dataDir))
	}

	releaseLock, ok := acquireSingleInstance(dataDir)
	if !ok {
		fmt.Fprintln(os.Stderr, "CloudVault Drive is already running.")
		return
	}
	defer releaseLock()

	cfg, warnings, err := config.Load(dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load config: %v\n", err)
		os.Exit(1)
	}

	rclonePath, winfspMSI := locateVendorAssets()
	eng := engine.New(engine.Options{
		DataDir:    dataDir,
		RclonePath: rclonePath,
		WinFspMSI:  winfspMSI,
		Config:     cfg,
		LogFile:    filepath.Join(dataDir, "cloudvault.log"),
		CLITheme:   opts.Theme,
		CLILang:    opts.Lang,
	})
	for _, w := range warnings {
		eng.Log("Config warning: " + w)
	}

	ui := webui.New(eng)
	launchURL, err := ui.Start()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start local UI server: %v\n", err)
		os.Exit(1)
	}
	eng.Log("CloudVault Drive UI ready on 127.0.0.1")
	eng.Start()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	shutdown := func() {
		eng.Shutdown()
		ui.Close()
	}

	if opts.NoTray {
		eng.SetHasTray(false)
		setInstanceShowHandler(func() {
			go webui.OpenAppWindow(launchURL)
		})
		if !opts.Hidden {
			go webui.OpenAppWindow(launchURL)
		}
		fmt.Printf("CloudVault Drive running. Open: %s\n", launchURL)
		select {
		case <-sigCh:
		case <-ui.QuitCh():
		}
		shutdown()
		return
	}

	runWithTray(eng, ui, dataDir, opts.Hidden, sigCh, shutdown)
}

func locateVendorAssets() (rclonePath, winfspMSI string) {
	candidates := []string{"."}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append([]string{dir, filepath.Dir(dir)}, candidates...)
	}
	for _, base := range candidates {
		rc := filepath.Join(base, "deps", "rclone.exe")
		if rclonePath == "" {
			if _, err := os.Stat(rc); err == nil {
				rclonePath = rc
			} else if _, err := os.Stat(filepath.Join(base, "deps", "rclone")); err == nil {
				rclonePath = filepath.Join(base, "deps", "rclone")
			}
		}
		msi := filepath.Join(base, "deps", "winfsp.msi")
		if winfspMSI == "" {
			if _, err := os.Stat(msi); err == nil {
				winfspMSI = msi
			}
		}
	}
	return rclonePath, winfspMSI
}
