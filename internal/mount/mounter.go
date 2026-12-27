package mount

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"cloudvault/internal/config"
)

var noiseLogRe = regexp.MustCompile(`(?i)can't change size without --vfs-cache-mode|can't read and write to file without --vfs-cache-mode|is recommended for this remote|symlinks not supported|have no hashes in common`)

// QueueItem represents an upload waiting in rclone's disk cache queue.
type QueueItem struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Uploading bool   `json:"uploading"`
	Tries     int    `json:"tries"`
}

// MountInfo reports active mount details.
type MountInfo struct {
	Target string `json:"target"` // Drive letter ("T") on Windows or mount path on macOS/Linux
	Mode   string `json:"mode"`   // "rclone" | "netuse"
}

// Options configures a mount invocation.
type Options struct {
	Letter      string
	MountPoint  string
	Port        int
	Token       string
	Label       string
	CacheSizeGB int
	UseCache    bool
}

// Mounter manages launching and unmounting rclone (or Windows WebDAV fallback).
type Mounter struct {
	rclonePath string
	cacheDir   string
	logFn      func(string)

	mu      sync.Mutex
	cmd     *exec.Cmd
	jobClose func()
	mode    string
	target  string
	rcURL   string
	rcAuth  string
	onExit  func(error)
}

// NewMounter creates a cross-platform Mounter.
func NewMounter(rclonePath, cacheDir string, logFn func(string)) *Mounter {
	if logFn == nil {
		logFn = func(string) {}
	}
	return &Mounter{
		rclonePath: rclonePath,
		cacheDir:   cacheDir,
		logFn:      logFn,
	}
}

// SetCacheDir updates the rclone cache directory.
func (m *Mounter) SetCacheDir(dir string) {
	m.mu.Lock()
	m.cacheDir = dir
	m.mu.Unlock()
}

// CacheDir returns the active rclone cache directory.
func (m *Mounter) CacheDir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cacheDir
}

// SetOnUnexpectedExit sets a callback fired if rclone terminates unexpectedly.
func (m *Mounter) SetOnUnexpectedExit(fn func(error)) {
	m.mu.Lock()
	m.onExit = fn
	m.mu.Unlock()
}

// HasRclone reports whether rclone binary exists (vendored or on PATH).
func (m *Mounter) HasRclone() bool {
	_, ok := m.resolveRclone()
	return ok
}

func (m *Mounter) resolveRclone() (string, bool) {
	if m.rclonePath != "" {
		if _, err := os.Stat(m.rclonePath); err == nil {
			return m.rclonePath, true
		}
	}
	if p, err := exec.LookPath("rclone"); err == nil {
		return p, true
	}
	return "", false
}

// Info returns current mount info or nil if unmounted.
func (m *Mounter) Info() *MountInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.target == "" {
		return nil
	}
	return &MountInfo{Target: m.target, Mode: m.mode}
}

// HasRC reports whether rclone remote-control API is enabled (cache mode).
func (m *Mounter) HasRC() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rcURL != ""
}

func freeLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	p := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return p, nil
}

// Mount attaches the loopback WebDAV server as a drive letter (Windows) or directory (macOS/Linux).
func (m *Mounter) Mount(ctx context.Context, opts Options) (*MountInfo, error) {
	rcloneBin, hasRclone := m.resolveRclone()
	if runtime.GOOS == "windows" {
		letter := cleanLetter(opts.Letter)
		if DriveExists(letter) {
			return nil, fmt.Errorf("drive %s: is already in use; choose another letter", letter)
		}
		if hasRclone && NativeDriverInstalled() {
			return m.mountRclone(ctx, rcloneBin, letter, letter+":", opts)
		}
		if !NativeDriverInstalled() {
			m.logFn("WinFsp not found — falling back to native Windows WebDAV (50 MB limit per file).")
		}
		return m.mountNetUse(ctx, letter, opts.Port)
	}
	if !hasRclone {
		return nil, fmt.Errorf("rclone binary not found; install rclone to mount on %s", runtime.GOOS)
	}
	mp := opts.MountPoint
	if mp == "" {
		mp = config.DefaultMountPoint()
	}
	if err := os.MkdirAll(mp, 0o700); err != nil {
		return nil, err
	}
	return m.mountRclone(ctx, rcloneBin, mp, mp, opts)
}

func buildRcloneArgsAndEnv(mountArg, cacheDir, tmpDir, emptyConf string, opts Options, rcPort int, rcUser, rcPass string) ([]string, []string) {
	label := opts.Label
	if label == "" {
		label = "CloudVault"
	}
	args := []string{
		"mount", ":webdav:", mountArg,
		fmt.Sprintf("--webdav-url=http://127.0.0.1:%d/", opts.Port),
		"--webdav-vendor=other",
		"--temp-dir=" + tmpDir,
		"--vfs-read-chunk-size=16M",
		"--vfs-read-chunk-size-limit=256M",
		"--buffer-size=1M",
		"--dir-cache-time=3s",
		"--poll-interval=0",
		"--timeout=2h",
		"--contimeout=30s",
		"--low-level-retries=20",
		"--transfers=2",
		"--cache-dir=" + cacheDir,
		"--volname=" + label,
		"--log-level=NOTICE",
		"--no-checksum",
		"--config=" + emptyConf,
	}
	if runtime.GOOS == "windows" {
		args = append(args, "-o", "FileSystemName=CloudVault")
	}
	if opts.UseCache {
		gb := opts.CacheSizeGB
		if gb <= 0 {
			gb = 10
		}
		args = append(args,
			"--vfs-cache-mode=full",
			fmt.Sprintf("--vfs-cache-max-size=%dG", gb),
			"--vfs-cache-max-age=168h",
			"--vfs-write-back=3s",
		)
	} else {
		args = append(args, "--vfs-cache-mode=off")
	}

	env := append(os.Environ(), "TMPDIR="+tmpDir, "TEMP="+tmpDir, "TMP="+tmpDir)
	if opts.Token != "" {
		env = append(env, "RCLONE_WEBDAV_BEARER_TOKEN="+opts.Token)
	}
	if opts.UseCache && rcPort > 0 && rcPass != "" {
		args = append(args, "--rc", fmt.Sprintf("--rc-addr=127.0.0.1:%d", rcPort))
		env = append(env, "RCLONE_RC_USER="+rcUser, "RCLONE_RC_PASS="+rcPass)
	}
	return args, env
}

func (m *Mounter) mountRclone(ctx context.Context, bin, target, mountArg string, opts Options) (*MountInfo, error) {
	cacheDir := m.CacheDir()
	tmpDir := filepath.Join(cacheDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return nil, err
	}
	emptyConf := filepath.Join(cacheDir, "rclone-empty.conf")
	if _, err := os.Stat(emptyConf); err != nil {
		_ = os.WriteFile(emptyConf, []byte{}, 0o600)
	}

	var rcPort int
	var rcUser, rcPass, rcURL, rcAuth string
	if opts.UseCache {
		if p, err := freeLoopbackPort(); err == nil {
			rcPort = p
			rcUser = "cloudvault"
			rcPass = config.RandomHex(16)
			rcURL = fmt.Sprintf("http://127.0.0.1:%d", rcPort)
			rcAuth = "Basic " + base64.StdEncoding.EncodeToString([]byte(rcUser+":"+rcPass))
		}
	}
	args, env := buildRcloneArgsAndEnv(mountArg, cacheDir, tmpDir, emptyConf, opts, rcPort, rcUser, rcPass)

	modeDesc := "(direct upload, no disk cache)"
	if opts.UseCache {
		modeDesc = "(with disk cache)"
	}
	m.logFn(fmt.Sprintf("Mounting with rclone at %s %s", mountArg, modeDesc))

	cmd := exec.Command(bin, args...)
	cmd.Env = env
	hideWindow(cmd)
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	jobClose := attachKillOnClose(cmd)

	var errMu sync.Mutex
	lastErr := ""
	pipeLog := func(r io.Reader) {
		if r == nil {
			return
		}
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || noiseLogRe.MatchString(line) {
				continue
			}
			errMu.Lock()
			lastErr = line
			errMu.Unlock()
			m.logFn("[rclone] " + line)
		}
	}
	go pipeLog(stdout)
	go pipeLog(stderr)

	exitCh := make(chan error, 1)
	m.mu.Lock()
	m.cmd = cmd
	m.jobClose = jobClose
	m.mode = "rclone"
	m.target = target
	m.rcURL = rcURL
	m.rcAuth = rcAuth
	m.mu.Unlock()

	go func() {
		err := cmd.Wait()
		exitCh <- err
		m.mu.Lock()
		unexpected := m.cmd == cmd
		cb := m.onExit
		jc := m.jobClose
		if unexpected {
			m.cmd = nil
			m.jobClose = nil
			m.mode = ""
			m.target = ""
			m.rcURL = ""
			m.rcAuth = ""
		}
		m.mu.Unlock()
		if unexpected && jc != nil {
			jc()
		}
		m.logFn(fmt.Sprintf("rclone exited (%v)", err))
		if unexpected && cb != nil {
			cb(err)
		}
	}()

	// Wait up to 30 seconds for mount target to become accessible.
	for i := 0; i < 60; i++ {
		select {
		case err := <-exitCh:
			errMu.Lock()
			le := lastErr
			errMu.Unlock()
			return nil, fmt.Errorf("rclone failed to mount (%v): %s", err, le)
		case <-ctx.Done():
			_ = m.Unmount()
			return nil, ctx.Err()
		default:
		}
		if isMountedTarget(target) {
			return &MountInfo{Target: target, Mode: "rclone"}, nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	_ = m.Unmount()
	errMu.Lock()
	le := lastErr
	errMu.Unlock()
	return nil, fmt.Errorf("timed out waiting for mount %s: %s", mountArg, le)
}

// Queue queries rclone's loopback RC API for pending uploads (cache mode only).
func (m *Mounter) Queue(ctx context.Context) ([]QueueItem, error) {
	m.mu.Lock()
	url, auth := m.rcURL, m.rcAuth
	m.mu.Unlock()
	if url == "" {
		return nil, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/vfs/queue", bytes.NewReader([]byte("{}")))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", auth)
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	var payload struct {
		Queue []struct {
			ID        int64  `json:"id"`
			Name      string `json:"name"`
			Size      int64  `json:"size"`
			Uploading bool   `json:"uploading"`
			Tries     int    `json:"tries"`
		} `json:"queue"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	out := make([]QueueItem, 0, len(payload.Queue))
	for _, q := range payload.Queue {
		out = append(out, QueueItem{ID: q.ID, Name: q.Name, Size: q.Size, Uploading: q.Uploading, Tries: q.Tries})
	}
	return out, nil
}

// CancelQueued removes a pending file from the mounted path so rclone drops its dirty cache entry.
func (m *Mounter) CancelQueued(relPath string) error {
	m.mu.Lock()
	target := m.target
	m.mu.Unlock()
	if target == "" {
		return nil
	}
	var full string
	if runtime.GOOS == "windows" {
		full = target + `:\` + strings.ReplaceAll(strings.TrimPrefix(relPath, "/"), "/", `\`)
	} else {
		full = filepath.Join(target, filepath.FromSlash(strings.TrimPrefix(relPath, "/")))
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Unmount detaches the drive or mountpoint cleanly.
func (m *Mounter) Unmount() error {
	m.mu.Lock()
	cmd := m.cmd
	jc := m.jobClose
	mode := m.mode
	target := m.target
	m.cmd = nil
	m.jobClose = nil
	m.mode = ""
	m.target = ""
	m.rcURL = ""
	m.rcAuth = ""
	m.mu.Unlock()

	if mode == "netuse" && target != "" {
		unmountNetUse(target)
	}
	if cmd != nil && cmd.Process != nil {
		platformUnmount(target)
		_ = killProcessTree(cmd)
	}
	if jc != nil {
		jc()
	}
	return nil
}

// CleanOldCache deletes obsolete rclone vfs cache folders that have no pending ("Dirty": true) uploads.
func CleanOldCache(cacheDir, keepFolder string) (deleted int, freedBytes int64, kept int) {
	vfsDir := filepath.Join(cacheDir, "vfs")
	metaDir := filepath.Join(cacheDir, "vfsMeta")
	entries, err := os.ReadDir(vfsDir)
	if err != nil {
		return 0, 0, 0
	}
	for _, e := range entries {
		name := e.Name()
		if keepFolder != "" && name == keepFolder {
			continue
		}
		if hasDirtyMeta(filepath.Join(metaDir, name)) {
			kept++
			continue
		}
		freedBytes += dirSize(filepath.Join(vfsDir, name))
		_ = os.RemoveAll(filepath.Join(vfsDir, name))
		_ = os.RemoveAll(filepath.Join(metaDir, name))
		deleted++
	}
	return deleted, freedBytes, kept
}

func hasDirtyMeta(dir string) bool {
	dirty := false
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || dirty {
			return nil
		}
		b, rerr := os.ReadFile(p)
		if rerr == nil && (bytes.Contains(b, []byte(`"Dirty": true`)) || bytes.Contains(b, []byte(`"Dirty":true`))) {
			dirty = true
		}
		return nil
	})
	return dirty
}

func dirSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func cleanLetter(l string) string {
	l = strings.ToUpper(strings.TrimSpace(l))
	for _, r := range l {
		if r >= 'A' && r <= 'Z' {
			return string(r)
		}
	}
	return "T"
}
