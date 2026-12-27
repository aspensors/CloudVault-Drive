//go:build windows

package mount

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const createNoWindow = 0x08000000

// NativeDriverInstalled checks whether WinFsp is installed.
func NativeDriverInstalled() bool {
	candidates := []string{
		`C:\Program Files (x86)\WinFsp\bin\winfsp-x64.dll`,
		`C:\Program Files\WinFsp\bin\winfsp-x64.dll`,
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

// WebView2Installed checks whether Microsoft Edge WebView2 Runtime is registered on Windows.
func WebView2Installed() bool {
	keys := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`},
	}
	for _, entry := range keys {
		k, err := registry.OpenKey(entry.root, entry.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, verr := k.GetStringValue("pv")
		_ = k.Close()
		if verr == nil && v != "" && v != "0.0.0.0" {
			return true
		}
	}
	return false
}

// DriveExists checks drive accessibility asynchronously with a timeout so serving goroutines never deadlock.
func DriveExists(letter string) bool {
	l := cleanLetter(letter)
	ch := make(chan bool, 1)
	go func() {
		_, err := os.Stat(l + `:\`)
		if err == nil {
			ch <- true
			return
		}
		ch <- !os.IsNotExist(err)
	}()
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second):
		return true
	}
}

func isMountedTarget(letter string) bool {
	return DriveExists(letter)
}

// FreeLetters returns unused drive letters D..Z.
func FreeLetters(skip string) []string {
	skip = strings.ToUpper(skip)
	var letters []string
	used := make([]bool, 23)
	var wg sync.WaitGroup
	for i := 0; i < 23; i++ {
		l := string(rune('D' + i))
		if l == skip {
			used[i] = true
			continue
		}
		wg.Add(1)
		go func(idx int, dr string) {
			defer wg.Done()
			used[idx] = DriveExists(dr)
		}(i, l)
	}
	wg.Wait()
	for i := 0; i < 23; i++ {
		if !used[i] {
			letters = append(letters, string(rune('D'+i)))
		}
	}
	return letters
}

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}

// attachKillOnClose binds a child process (rclone.exe) to a Windows Job Object with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE so the OS automatically terminates rclone if
// CloudVault exits unexpectedly or crashes (preventing orphaned dead drive letters).
func attachKillOnClose(cmd *exec.Cmd) func() {
	if cmd == nil || cmd.Process == nil {
		return func() {}
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return func() {}
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return func() {}
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return func() {}
	}
	err = windows.AssignProcessToJobObject(job, proc)
	_ = windows.CloseHandle(proc)
	if err != nil {
		_ = windows.CloseHandle(job)
		return func() {}
	}
	return func() {
		_ = windows.CloseHandle(job)
	}
}

func (m *Mounter) mountNetUse(ctx context.Context, letter string, port int) (*MountInfo, error) {
	_ = exec.CommandContext(ctx, "sc", "start", "WebClient").Run()
	cmd := exec.CommandContext(ctx, "net", "use", letter+":", fmt.Sprintf("http://127.0.0.1:%d/", port), "/persistent:no")
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("native WebDAV mount (net use) failed: %s — install WinFsp for full mode", strings.TrimSpace(string(out)))
	}
	m.mu.Lock()
	m.mode = "netuse"
	m.target = letter
	m.mu.Unlock()
	return &MountInfo{Target: letter, Mode: "netuse"}, nil
}

func unmountNetUse(letter string) {
	cmd := exec.Command("net", "use", letter+":", "/delete", "/y")
	hideWindow(cmd)
	_ = cmd.Run()
}

func platformUnmount(_ string) {}

func killProcessTree(cmd *exec.Cmd) error {
	_ = cmd.Process.Kill()
	tk := exec.Command("taskkill", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
	hideWindow(tk)
	return tk.Run()
}

// InstallWinFsp launches the bundled WinFsp MSI installer interactively (passive UI).
func InstallWinFsp(msiPath string) error {
	if NativeDriverInstalled() {
		return nil
	}
	if _, err := os.Stat(msiPath); err != nil {
		return fmt.Errorf("winfsp.msi not found at %s", msiPath)
	}
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	msiexec := filepath.Join(sysRoot, "System32", "msiexec.exe")
	cmd := exec.Command(msiexec, "/i", msiPath, "/passive", "/norestart")
	if err := cmd.Run(); err != nil {
		return err
	}
	if !NativeDriverInstalled() {
		return fmt.Errorf("WinFsp installation did not complete")
	}
	return nil
}

// OpenInExplorer opens a mounted drive letter or local folder in Windows Explorer.
func OpenInExplorer(target string) error {
	p := target
	if len(p) == 1 {
		p += `:\`
	}
	cmd := exec.Command("explorer.exe", p)
	return cmd.Start()
}
