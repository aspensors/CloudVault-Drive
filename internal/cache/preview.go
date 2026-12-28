package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type entry struct {
	size   int64
	usedAt time.Time
}

// PreviewCache stores first/last 1 MiB chunks and PE icon blocks on disk with LRU eviction.
// Filenames use SHA-256 hashes (no plaintext paths or weak SHA-1).
type PreviewCache struct {
	mu      sync.Mutex
	dir     string
	limit   int64
	total   int64
	entries map[string]*entry
}

// NewPreviewCache loads an existing cache directory and enforces limitBytes.
func NewPreviewCache(dir string, limitBytes int64) *PreviewCache {
	c := &PreviewCache{
		dir:     dir,
		limit:   limitBytes,
		entries: map[string]*entry{},
	}
	if dir != "" && limitBytes > 0 {
		c.load()
	}
	return c
}

func (c *PreviewCache) load() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return
	}
	list, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, de := range list {
		if de.IsDir() {
			continue
		}
		name := de.Name()
		if !strings.HasSuffix(name, ".bin") {
			_ = os.Remove(filepath.Join(c.dir, name))
			continue
		}
		info, err := de.Info()
		if err != nil {
			continue
		}
		c.entries[name] = &entry{size: info.Size(), usedAt: info.ModTime()}
		c.total += info.Size()
	}
	c.evictLocked()
}

func (c *PreviewCache) fileName(key string, offset int64) string {
	sum := sha256.Sum256([]byte(key + "@" + string(rune(0)) + formatInt(offset)))
	return hex.EncodeToString(sum[:]) + ".bin"
}

func formatInt(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// Enabled reports whether caching is currently active.
func (c *PreviewCache) Enabled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dir != "" && c.limit > 0
}

// Dir returns the cache directory path.
func (c *PreviewCache) Dir() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dir
}

// Get returns a cached block if present.
func (c *PreviewCache) Get(key string, offset int64) []byte {
	c.mu.Lock()
	if c.dir == "" || c.limit <= 0 {
		c.mu.Unlock()
		return nil
	}
	name := c.fileName(key, offset)
	ent, ok := c.entries[name]
	dir := c.dir
	c.mu.Unlock()
	if !ok {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(dir, name))
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if cur, exists := c.entries[name]; exists {
			c.total -= cur.size
			delete(c.entries, name)
		}
		return nil
	}
	if ent != nil {
		ent.usedAt = time.Now()
	}
	return data
}

// Put writes a block atomically and evicts oldest entries if over the limit.
func (c *PreviewCache) Put(key string, offset int64, data []byte) {
	if len(data) == 0 {
		return
	}
	c.mu.Lock()
	if c.dir == "" || c.limit <= 0 {
		c.mu.Unlock()
		return
	}
	name := c.fileName(key, offset)
	if _, exists := c.entries[name]; exists {
		c.mu.Unlock()
		return
	}
	dir := c.dir
	c.mu.Unlock()

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	target := filepath.Join(dir, name)
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return
	}
	tmp := f.Name()
	cleanup := func() { _ = os.Remove(tmp) }
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		cleanup()
		return
	}
	if err := f.Close(); err != nil {
		cleanup()
		return
	}
	if err := os.Rename(tmp, target); err != nil {
		cleanup()
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[name]; exists {
		return
	}
	c.entries[name] = &entry{size: int64(len(data)), usedAt: time.Now()}
	c.total += int64(len(data))
	c.evictLocked()
}

func (c *PreviewCache) evictLocked() {
	if c.limit <= 0 || c.total <= c.limit {
		return
	}
	type item struct {
		name string
		ent  *entry
	}
	items := make([]item, 0, len(c.entries))
	for k, v := range c.entries {
		items = append(items, item{name: k, ent: v})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ent.usedAt.Before(items[j].ent.usedAt) })
	target := int64(float64(c.limit) * 0.85)
	for _, it := range items {
		if c.total <= target {
			break
		}
		delete(c.entries, it.name)
		c.total -= it.ent.size
		_ = os.Remove(filepath.Join(c.dir, it.name))
	}
}

// Reconfigure updates cache directory and/or size limit safely.
func (c *PreviewCache) Reconfigure(dir string, limitBytes int64) {
	c.mu.Lock()
	dirChanged := dir != c.dir
	c.dir = dir
	c.limit = limitBytes
	if dirChanged {
		c.entries = map[string]*entry{}
		c.total = 0
	}
	c.mu.Unlock()
	if limitBytes <= 0 {
		c.Clear()
		return
	}
	if dirChanged {
		c.load()
		return
	}
	c.mu.Lock()
	c.evictLocked()
	c.mu.Unlock()
}

// Clear removes all cached preview files.
func (c *PreviewCache) Clear() {
	c.mu.Lock()
	dir := c.dir
	names := make([]string, 0, len(c.entries))
	for k := range c.entries {
		names = append(names, k)
	}
	c.entries = map[string]*entry{}
	c.total = 0
	c.mu.Unlock()
	if dir == "" {
		return
	}
	for _, n := range names {
		_ = os.Remove(filepath.Join(dir, n))
	}
}

// Info reports current preview cache usage.
type Info struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
	Limit int64 `json:"limit"`
}

func (c *PreviewCache) Info() Info {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Info{Files: len(c.entries), Bytes: c.total, Limit: c.limit}
}
