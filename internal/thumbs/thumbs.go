package thumbs

import (
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"cloudvault/internal/index"
)

// ThumbExtRe matches file types whose thumbnails/icons benefit from background warm-up.
var ThumbExtRe = regexp.MustCompile(`(?i)\.(jpe?g|png|gif|webp|bmp|heic|tiff?|mp4|mkv|mov|avi|wmv|webm|m4v|3gp|mp3|m4a|flac|wma|pdf|docx?|xlsx?|pptx?|exe|epub|psd|svg)$`)

// Info reports thumbnail warm-up status.
type Info struct {
	Active  bool   `json:"active"`
	Running bool   `json:"running"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Current string `json:"current,omitempty"`
}

// Manager pre-warms thumbnails and file icons without PowerShell Add-Type compilation.
// On Windows it invokes native COM IShellItemImageFactory directly via syscall inside a
// low-priority background goroutine (zero external scripts, zero AV false positives).
type Manager struct {
	index    *index.Store
	targetFn func() string
	logFn    func(string)
	onChange func()

	mu       sync.Mutex
	active   bool
	running  bool
	doneSet  map[string]int64
	priority []string
	current  string
	info     Info
	stopCh   chan struct{}
}

// NewManager creates a thumbnail pre-warmer.
func NewManager(idx *index.Store, targetFn func() string, logFn func(string), onChange func()) *Manager {
	if logFn == nil {
		logFn = func(string) {}
	}
	if onChange == nil {
		onChange = func() {}
	}
	return &Manager{
		index:    idx,
		targetFn: targetFn,
		logFn:    logFn,
		onChange: onChange,
		doneSet:  map[string]int64{},
	}
}

// Start begins periodic thumbnail warm-up for mounted drives.
func (m *Manager) Start() {
	m.mu.Lock()
	if m.active {
		m.mu.Unlock()
		return
	}
	m.active = true
	m.stopCh = make(chan struct{})
	stopCh := m.stopCh
	m.mu.Unlock()

	go m.loop(stopCh)
	m.onChange()
}

// Stop halts background thumbnail warm-up.
func (m *Manager) Stop() {
	m.mu.Lock()
	if !m.active {
		m.mu.Unlock()
		return
	}
	m.active = false
	ch := m.stopCh
	m.stopCh = nil
	m.current = ""
	m.running = false
	m.mu.Unlock()
	if ch != nil {
		close(ch)
	}
	m.onChange()
}

// Prioritize pushes newly browsed directory files to the front of the warm-up queue.
func (m *Manager) Prioritize(files []index.Node) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.active {
		return
	}
	var fresh []string
	seen := map[string]struct{}{}
	for _, f := range files {
		if f.Type != "file" || f.Size <= 0 || !ThumbExtRe.MatchString(f.Path) {
			continue
		}
		k := thumbKey(f)
		if _, ok := m.doneSet[k]; ok {
			continue
		}
		fresh = append(fresh, f.Path)
		seen[f.Path] = struct{}{}
	}
	if len(fresh) == 0 {
		return
	}
	merged := make([]string, 0, len(fresh)+len(m.priority))
	merged = append(merged, fresh...)
	for _, p := range m.priority {
		if _, dup := seen[p]; !dup {
			merged = append(merged, p)
		}
	}
	if len(merged) > 500 {
		merged = merged[:500]
	}
	m.priority = merged
}

// Info returns a snapshot of current progress.
func (m *Manager) Info() Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Info{
		Active:  m.active,
		Running: m.running,
		Done:    m.info.Done,
		Total:   m.info.Total,
		Current: m.current,
	}
}

func (m *Manager) loop(stopCh <-chan struct{}) {
	// Wait briefly after mount so Explorer settles.
	select {
	case <-time.After(15 * time.Second):
	case <-stopCh:
		return
	}
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		m.runBatch(stopCh)
		select {
		case <-stopCh:
			return
		case <-ticker.C:
		}
	}
}

func (m *Manager) runBatch(stopCh <-chan struct{}) {
	target := m.targetFn()
	if target == "" {
		return
	}
	all := m.index.WalkFiles("")
	var pend []index.Node
	total := 0
	m.mu.Lock()
	for _, n := range all {
		if n.Size <= 0 || !ThumbExtRe.MatchString(n.Path) {
			continue
		}
		total++
		if _, ok := m.doneSet[thumbKey(n)]; !ok {
			pend = append(pend, n)
		}
	}
	m.info = Info{Done: total - len(pend), Total: total}
	if len(pend) == 0 {
		m.running = false
		m.current = ""
		m.mu.Unlock()
		m.onChange()
		return
	}
	byPath := map[string]index.Node{}
	for _, n := range pend {
		byPath[n.Path] = n
	}
	var batch []index.Node
	for _, p := range m.priority {
		if n, ok := byPath[p]; ok {
			batch = append(batch, n)
			delete(byPath, p)
			if len(batch) >= 20 {
				break
			}
		}
	}
	var remain []string
	for _, p := range m.priority {
		if _, ok := byPath[p]; ok {
			remain = append(remain, p)
		}
	}
	m.priority = remain
	if len(batch) < 20 {
		var rest []index.Node
		for _, n := range byPath {
			rest = append(rest, n)
		}
		sort.Slice(rest, func(i, j int) bool { return rest[i].MTime > rest[j].MTime })
		take := 20 - len(batch)
		if take > len(rest) {
			take = len(rest)
		}
		batch = append(batch, rest[:take]...)
	}
	m.running = true
	m.mu.Unlock()
	m.onChange()

	for _, n := range batch {
		select {
		case <-stopCh:
			return
		default:
		}
		fullPath := localPath(target, n.Path)
		m.mu.Lock()
		m.current = n.Path
		m.mu.Unlock()
		m.onChange()

		warmNativeThumbnail(fullPath)

		m.mu.Lock()
		m.doneSet[thumbKey(n)] = time.Now().UnixMilli()
		m.info.Done++
		m.mu.Unlock()
	}
	m.mu.Lock()
	m.running = false
	m.current = ""
	m.mu.Unlock()
	m.onChange()
}

func thumbKey(n index.Node) string {
	return fmt.Sprintf("%s|%d|%d", n.Path, n.MTime, n.Size)
}

func localPath(target, virtual string) string {
	if runtime.GOOS == "windows" {
		return target + `:\` + strings.ReplaceAll(strings.TrimPrefix(virtual, "/"), "/", `\`)
	}
	return filepath.Join(target, filepath.FromSlash(strings.TrimPrefix(virtual, "/")))
}
