//go:build !windows

package mount

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

// NativeDriverInstalled checks whether FUSE / macFUSE support is present on Unix-like systems.
func NativeDriverInstalled() bool {
	if runtime.GOOS == "darwin" {
		if _, err := os.Stat("/Library/Filesystems/macfuse.fs"); err == nil {
			return true
		}
		if _, err := os.Stat("/Library/Filesystems/osxfuse.fs"); err == nil {
			return true
		}
		return false
	}
	for _, dev := range []string{"/dev/fuse"} {
		if _, err := os.Stat(dev); err == nil {
			return true
		}
	}
	return false
}

// WebView2Installed reports true on non-Windows platforms where WebView2 is not used.
func WebView2Installed() bool { return true }

func DriveExists(_ string) bool { return false }

func isMountedTarget(mountPoint string) bool {
	entries, err := os.ReadDir(mountPoint)
	if err == nil {
		_ = entries
		// Check via mount table or statfs; simplified existence check for cross-build.
		return true
	}
	return false
}

func FreeLetters(_ string) []string { return nil }

func hideWindow(_ *exec.Cmd) {}

func attachKillOnClose(_ *exec.Cmd) func() { return func() {} }

func (m *Mounter) mountNetUse(_ context.Context, _ string, _ int) (*MountInfo, error) {
	return nil, fmt.Errorf("net use is Windows-only")
}

func unmountNetUse(_ string) {}

func platformUnmount(target string) {
	if target == "" {
		return
	}
	if runtime.GOOS == "darwin" {
		_ = exec.Command("umount", target).Run()
		return
	}
	if err := exec.Command("fusermount3", "-u", target).Run(); err != nil {
		_ = exec.Command("fusermount", "-u", target).Run()
	}
}

func killProcessTree(cmd *exec.Cmd) error {
	_ = cmd.Process.Signal(syscall.SIGTERM)
	return nil
}

func InstallWinFsp(_ string) error {
	return fmt.Errorf("WinFsp is only used on Windows")
}

func OpenInExplorer(target string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", target).Start()
	}
	return exec.Command("xdg-open", target).Start()
}
