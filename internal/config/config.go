package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Config holds persisted application settings. Secrets are stored encrypted in *Enc fields.
type Config struct {
	APIID             int    `json:"apiId,omitempty"`
	APIHash           string `json:"-"`
	APIHashEnc        string `json:"apiHashEnc,omitempty"`
	Session           string `json:"-"`
	SessionEnc        string `json:"sessionEnc,omitempty"`
	MasterKey         []byte `json:"-"`
	MasterKeyEnc      string `json:"masterKeyEnc,omitempty"`
	Channel           *ChatRef `json:"channel,omitempty"`
	LastBackupMsgID   int    `json:"lastBackupMsgId,omitempty"`
	Letter            string `json:"letter,omitempty"`
	MountPoint        string `json:"mountPoint,omitempty"`
	UploadMode        string `json:"uploadMode,omitempty"` // "direct" (default) | "cache"
	CacheSizeGB       int    `json:"cacheSizeGB,omitempty"`
	CacheDir          string `json:"cacheDir,omitempty"`
	PreviewCacheMB    *int   `json:"previewCacheMB,omitempty"`
	ThumbnailsEnabled *bool  `json:"thumbnailsEnabled,omitempty"`
	TelegramFolder    *bool  `json:"telegramFolder,omitempty"`
	ArchiveChannels   *bool  `json:"archiveChannels,omitempty"`
	AutoMount         *bool  `json:"autoMount,omitempty"`
	AutoStart         bool   `json:"autoStart,omitempty"`
	EncryptUploads    bool   `json:"encryptUploads,omitempty"`
	SyncAuto          *bool  `json:"syncAuto,omitempty"`
	SyncMode          string `json:"syncMode,omitempty"` // "interval" | "schedule"
	SyncIntervalMin   int    `json:"syncIntervalMin,omitempty"`
	SyncTime          string `json:"syncTime,omitempty"` // "HH:MM"
	SortSavedChannels bool   `json:"sortSavedChannels,omitempty"`
	Language          string `json:"language,omitempty"` // "ru" | "en"
	ThemeSetting      string `json:"themeSetting,omitempty"`    // "auto" | "system" | "light" | "dark" | "black" | preset | "theme:<dir>"
	MaterialSetting   string `json:"materialSetting,omitempty"` // "auto" | "mica" | "micaalt" | "acrylic" | "solid"
	LanguageSetting   string `json:"languageSetting,omitempty"` // "auto" | "en" | "ru"
	UpdateRepo        string `json:"updateRepo,omitempty"`
	UpdateCheckedAt   int64  `json:"updateCheckedAt,omitempty"`
	UpdateTag         string `json:"updateTag,omitempty"`
	UpdateURL         string `json:"updateUrl,omitempty"`
	UpdateIgnored     string `json:"updateIgnored,omitempty"`
	WinFspPrompted    bool   `json:"winfspPrompted,omitempty"`

	// Preserved undecryptable blobs so a transient keystore error never destroys saved logins.
	unreadable map[string]string
}

// ChatRef identifies a Telegram peer saved inside config/index.
type ChatRef struct {
	Type  string `json:"type"`            // "self" | "channel" | "chat" | "user"
	ID    string `json:"id,omitempty"`    // numeric string
	Hash  string `json:"hash,omitempty"`  // access_hash numeric string
	Title string `json:"title,omitempty"` // display title (config.channel)
}

// DefaultDataDir returns the platform-appropriate application data directory.
func DefaultDataDir() string {
	// Portable mode: if a "portable" marker or CloudVault-data folder exists next to the executable.
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		portableData := filepath.Join(dir, "CloudVault-data")
		if _, err := os.Stat(portableData); err == nil {
			return portableData
		}
		if _, err := os.Stat(filepath.Join(dir, "portable")); err == nil {
			return portableData
		}
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "CloudVaultDrive")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cloudvault")
}

// DefaultMountPoint returns the default mount location for non-Windows platforms.
func DefaultMountPoint() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "CloudVaultDrive")
}

// Defaults fills missing optional fields with sensible defaults.
func (c *Config) Defaults() {
	if c.Letter == "" {
		c.Letter = "T"
	}
	if c.MountPoint == "" && runtime.GOOS != "windows" {
		c.MountPoint = DefaultMountPoint()
	}
	if c.UploadMode != "cache" {
		c.UploadMode = "direct"
	}
	if c.CacheSizeGB <= 0 {
		c.CacheSizeGB = 10
	}
	if c.PreviewCacheMB == nil {
		v := 1024
		c.PreviewCacheMB = &v
	}
	if c.ThumbnailsEnabled == nil {
		v := true
		c.ThumbnailsEnabled = &v
	}
	if c.TelegramFolder == nil {
		v := true
		c.TelegramFolder = &v
	}
	if c.ArchiveChannels == nil {
		v := true
		c.ArchiveChannels = &v
	}
	if c.AutoMount == nil {
		v := true
		c.AutoMount = &v
	}
	if c.SyncAuto == nil {
		v := true
		c.SyncAuto = &v
	}
	if c.SyncMode != "schedule" {
		c.SyncMode = "interval"
	}
	if c.SyncIntervalMin < 5 {
		c.SyncIntervalMin = 15
	}
	if c.SyncTime == "" {
		c.SyncTime = "03:00"
	}
	if c.Language != "en" {
		c.Language = "ru"
	}
	if c.ThemeSetting == "" {
		c.ThemeSetting = "auto"
	}
	if c.MaterialSetting == "" {
		c.MaterialSetting = "auto"
	}
	if c.LanguageSetting == "" {
		c.LanguageSetting = "auto"
	}
	if c.UpdateRepo == "" {
		c.UpdateRepo = "aspensors/CloudVault-Drive"
	}
}

// EffectiveAPI returns the active Telegram api_id and api_hash, preferring user config
// over environment overrides (CLOUDVAULT_API_ID / CLOUDVAULT_API_HASH).
func (c *Config) EffectiveAPI() (int, string, string) {
	if c.APIID > 0 && c.APIHash != "" {
		return c.APIID, c.APIHash, "user"
	}
	envID := strings.TrimSpace(os.Getenv("CLOUDVAULT_API_ID"))
	envHash := strings.ToLower(strings.TrimSpace(os.Getenv("CLOUDVAULT_API_HASH")))
	if id, err := strconv.Atoi(envID); err == nil && id > 0 && len(envHash) == 32 {
		return id, envHash, "env"
	}
	return 0, "", "none"
}

// LoadDotEnv loads KEY=VALUE pairs from a local .env file without overwriting existing env vars.
func LoadDotEnv(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}

// Load reads config.json (falling back to config.json.bak if corrupted) and decrypts secrets.
func Load(dataDir string) (*Config, []string, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, nil, err
	}
	cfgPath := filepath.Join(dataDir, "config.json")
	bakPath := cfgPath + ".bak"
	var warnings []string

	var raw []byte
	for _, p := range []string{cfgPath, bakPath} {
		b, err := os.ReadFile(p)
		if err == nil {
			var probe json.RawMessage
			if json.Unmarshal(b, &probe) == nil {
				raw = b
				if p == bakPath {
					warnings = append(warnings, "config.json unreadable; restored from backup")
				}
				break
			}
			warnings = append(warnings, fmt.Sprintf("%s contains invalid JSON", filepath.Base(p)))
		} else if !errors.Is(err, os.ErrNotExist) {
			warnings = append(warnings, fmt.Sprintf("could not read %s: %v", filepath.Base(p), err))
		}
	}

	cfg := &Config{unreadable: map[string]string{}}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, cfg); err != nil {
			return nil, warnings, err
		}
	}
	if cfg.APIHashEnc != "" {
		if pt, err := unprotectSecret(dataDir, cfg.APIHashEnc); err == nil {
			cfg.APIHash = string(pt)
		} else {
			cfg.unreadable["apiHashEnc"] = cfg.APIHashEnc
			warnings = append(warnings, "could not decrypt apiHash (preserved)")
		}
	}
	if cfg.SessionEnc != "" {
		if pt, err := unprotectSecret(dataDir, cfg.SessionEnc); err == nil {
			cfg.Session = string(pt)
		} else {
			cfg.unreadable["sessionEnc"] = cfg.SessionEnc
			warnings = append(warnings, "could not decrypt session (preserved)")
		}
	}
	if cfg.MasterKeyEnc != "" {
		if pt, err := unprotectSecret(dataDir, cfg.MasterKeyEnc); err == nil {
			cfg.MasterKey = pt
		} else {
			cfg.unreadable["masterKeyEnc"] = cfg.MasterKeyEnc
			warnings = append(warnings, "could not decrypt masterKey (preserved)")
		}
	}
	cfg.Defaults()
	return cfg, warnings, nil
}

// Save encrypts secrets, writes atomically via temp file + rename, and refreshes config.json.bak.
func Save(dataDir string, cfg *Config) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	out := *cfg
	out.APIHashEnc = ""
	out.SessionEnc = ""
	out.MasterKeyEnc = ""

	if cfg.APIHash != "" {
		enc, err := protectSecret(dataDir, []byte(cfg.APIHash))
		if err != nil {
			return err
		}
		out.APIHashEnc = enc
		delete(cfg.unreadable, "apiHashEnc")
	} else if prev, ok := cfg.unreadable["apiHashEnc"]; ok {
		out.APIHashEnc = prev
	}

	if cfg.Session != "" {
		enc, err := protectSecret(dataDir, []byte(cfg.Session))
		if err != nil {
			return err
		}
		out.SessionEnc = enc
		delete(cfg.unreadable, "sessionEnc")
	} else if prev, ok := cfg.unreadable["sessionEnc"]; ok {
		out.SessionEnc = prev
	}

	if len(cfg.MasterKey) > 0 {
		enc, err := protectSecret(dataDir, cfg.MasterKey)
		if err != nil {
			return err
		}
		out.MasterKeyEnc = enc
		delete(cfg.unreadable, "masterKeyEnc")
	} else if prev, ok := cfg.unreadable["masterKeyEnc"]; ok {
		out.MasterKeyEnc = prev
	}

	data, err := json.MarshalIndent(&out, "", "  ")
	if err != nil {
		return err
	}
	cfgPath := filepath.Join(dataDir, "config.json")
	tmpPath := cfgPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, cfgPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.WriteFile(cfgPath+".bak", data, 0o600)
	return nil
}

// ClearUnreadable drops preserved ciphertext when user explicitly logs out or resets key.
func (c *Config) ClearUnreadable(field string) {
	if c.unreadable != nil {
		delete(c.unreadable, field)
	}
}

// loadOrCreateLocalKey returns a 32-byte machine-local key stored with mode 0600.
func loadOrCreateLocalKey(dataDir string) ([]byte, error) {
	p := filepath.Join(dataDir, "local-key.bin")
	if b, err := os.ReadFile(p); err == nil && len(b) == 32 {
		return b, nil
	}
	k := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, k); err != nil {
		return nil, err
	}
	if err := os.WriteFile(p, k, 0o600); err != nil {
		return nil, err
	}
	return k, nil
}

// RandomHex returns n cryptographically random bytes encoded as lowercase hex.
func RandomHex(n int) string {
	b := make([]byte, n)
	_, _ = io.ReadFull(rand.Reader, b)
	return fmt.Sprintf("%x", b)
}

// EncodeB64 encodes bytes cleanly for config JSON.
func EncodeB64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
