package main

import "testing"

func TestParseArgsRustyfilesContract(t *testing.T) {
	opts := parseArgs([]string{
		"--theme=black",
		"--lang", "ru-RU",
		"--hidden",
		"--no-tray",
		"--data-dir", `C:\Temp\cv-test`,
		"--unknown-flag=123",
		"--snip",
		"stray-positional",
		"--uninstall",
		"--software-gl",
	})
	if opts.Theme != "black" {
		t.Fatalf("expected theme=black, got %q", opts.Theme)
	}
	if opts.Lang != "ru" {
		t.Fatalf("expected lang=ru, got %q", opts.Lang)
	}
	if !opts.Hidden || !opts.NoTray || !opts.Uninstall || !opts.SoftwareGL {
		t.Fatalf("expected bool flags true, got %+v", opts)
	}
	if opts.DataDir != `C:\Temp\cv-test` {
		t.Fatalf("unexpected data-dir: %q", opts.DataDir)
	}

	// Unknown and invalid values are ignored safely without error.
	opts2 := parseArgs([]string{"--theme=neon", "--lang=system", "--foo=bar", "--bar"})
	if opts2.Theme != "" || opts2.Lang != "system" || opts2.Uninstall {
		t.Fatalf("unexpected fallback parse result: %+v", opts2)
	}
}
