package index

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"cloudvault/internal/config"
	"cloudvault/internal/crypto"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrExists       = errors.New("already exists")
	ErrIsDir        = errors.New("is a directory")
	ErrNotDir       = errors.New("not a directory")
	ErrInvalidPath  = errors.New("invalid path")
	ErrDeleteRoot   = errors.New("cannot delete root directory")
)

// PartRef points to one Telegram message backing part of a file.
type PartRef struct {
	MsgID  int                `json:"msgId"`
	Size   int64              `json:"size"` // Plaintext byte size (virtual FS size)
	Chat   *config.ChatRef    `json:"chat,omitempty"`
	Owner  bool               `json:"owner,omitempty"` // True only for messages in app-owned channels
	Thumb  string             `json:"thumb,omitempty"` // Telegram photo thumbSize code
	Crypto *crypto.PartCrypto `json:"cx,omitempty"`    // Non-nil when encrypted with chunked AEAD
}

// Tag returns a globally unique identifier for the backing Telegram message.
func (p PartRef) Tag() string {
	if p.Chat == nil {
		return fmt.Sprintf("main:%d", p.MsgID)
	}
	switch p.Chat.Type {
	case "self":
		return fmt.Sprintf("self:%d", p.MsgID)
	case "channel":
		return fmt.Sprintf("c%s:%d", p.Chat.ID, p.MsgID)
	case "chat":
		return fmt.Sprintf("g%s:%d", p.Chat.ID, p.MsgID)
	default:
		return fmt.Sprintf("u%s:%d", p.Chat.ID, p.MsgID)
	}
}

// Node represents a file or directory in the virtual drive tree.
type Node struct {
	Path  string    `json:"path"`
	Type  string    `json:"type"` // "dir" | "file"
	Size  int64     `json:"size,omitempty"`
	Parts []PartRef `json:"parts,omitempty"`
	MTime int64     `json:"mtime"`
	CTime int64     `json:"ctime"`
}

// SyncChatMeta tracks incremental import state for one Telegram conversation.
type SyncChatMeta struct {
	Key    string          `json:"key"`
	Title  string          `json:"title"`
	Kind   string          `json:"kind"` // "saved" | "channel" | "group"
	Ref    *config.ChatRef `json:"ref"`
	On     bool            `json:"on"`
	LastID int             `json:"lastId,omitempty"`
	Synced int64           `json:"synced,omitempty"`
	At     int64           `json:"at"`
}

// SyncMeta holds conversation import settings and last run timestamp.
type SyncMeta struct {
	Last        int64                    `json:"last,omitempty"`
	Chats       map[string]*SyncChatMeta `json:"chats,omitempty"`
	SavedSorted map[string]int           `json:"savedSorted,omitempty"` // self msgID -> forwarded channel msgID (-1 if unknown)
}

// FolderMeta links a top-level virtual directory to a private Telegram broadcast channel.
type FolderMeta struct {
	Path    string          `json:"path"`
	Title   string          `json:"title"`
	Ref     *config.ChatRef `json:"ref"`
	LastID  int             `json:"lastId,omitempty"`
	Off     bool            `json:"off,omitempty"`
	Deleted bool            `json:"deleted,omitempty"`
	At      int64           `json:"at"`
}

// Meta holds index-level metadata synchronized across computers.
type Meta struct {
	Tombstones      map[string]int64        `json:"tombstones,omitempty"`
	Sync            *SyncMeta               `json:"sync,omitempty"`
	Folders         map[string]*FolderMeta  `json:"folders,omitempty"`
	FoldersMigrated bool                    `json:"foldersMigrated,omitempty"`
	Vault           *crypto.VaultMeta       `json:"vault,omitempty"`
}

// Snapshot is the serializable representation of the index.
type Snapshot struct {
	App     string `json:"app"`
	Version int    `json:"version"`
	Rev     int64  `json:"rev"`
	SavedAt int64  `json:"savedAt"`
	Nodes   []Node `json:"nodes"`
	Meta    Meta   `json:"meta"`
}

// Stats summarizes virtual drive contents.
type Stats struct {
	Files int   `json:"files"`
	Dirs  int   `json:"dirs"`
	Bytes int64 `json:"bytes"`
}

// Norm normalizes a virtual POSIX path, eliminating traversal segments.
func Norm(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	var parts []string
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
			continue
		}
		parts = append(parts, seg)
	}
	return "/" + strings.Join(parts, "/")
}

// KeyOf returns the case-insensitive lookup key (matching Windows filesystem semantics).
func KeyOf(p string) string { return strings.ToLower(Norm(p)) }

// ParentOf returns the parent directory of a virtual path.
func ParentOf(p string) string {
	n := Norm(p)
	i := strings.LastIndex(n, "/")
	if i <= 0 {
		return "/"
	}
	return n[:i]
}

// BaseOf returns the final path segment.
func BaseOf(p string) string {
	n := Norm(p)
	return n[strings.LastIndex(n, "/")+1:]
}

// Store is a thread-safe virtual filesystem tree persisted to JSON.
type Store struct {
	mu       sync.RWMutex
	file     string
	nodes    map[string]*Node
	children map[string]map[string]struct{}
	rev      int64
	meta     Meta
	onChange func()
	saveMu   sync.Mutex
	timer    *time.Timer
}

// NewStore creates an initialized Store backed by file.
func NewStore(file string) *Store {
	s := &Store{
		file:     file,
		nodes:    map[string]*Node{},
		children: map[string]map[string]struct{}{},
	}
	s.resetLocked()
	return s
}

// SetOnChange registers a callback invoked after any mutation (without holding lock).
func (s *Store) SetOnChange(fn func()) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *Store) resetLocked() {
	s.nodes = map[string]*Node{}
	s.children = map[string]map[string]struct{}{}
	s.meta = Meta{}
	now := time.Now().UnixMilli()
	s.nodes["/"] = &Node{Path: "/", Type: "dir", MTime: now, CTime: now}
	s.children["/"] = map[string]struct{}{}
}

// Reset clears the index back to an empty root directory.
func (s *Store) Reset() {
	s.mu.Lock()
	s.rev = 0
	s.resetLocked()
	s.mu.Unlock()
}

// Load reads the local JSON index from disk. Returns false if missing/unreadable.
func (s *Store) Load() bool {
	b, err := os.ReadFile(s.file)
	if err != nil {
		return false
	}
	var snap Snapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		return false
	}
	s.FromSnapshot(snap)
	return true
}

// FromSnapshot replaces the entire in-memory tree with snap.
func (s *Store) FromSnapshot(snap Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetLocked()
	s.rev = snap.Rev
	s.meta = cloneMeta(snap.Meta)
	list := make([]Node, len(snap.Nodes))
	copy(list, snap.Nodes)
	sort.Slice(list, func(i, j int) bool { return len(list[i].Path) < len(list[j].Path) })
	for i := range list {
		n := cloneNode(&list[i])
		if n.Path == "/" {
			continue
		}
		s.insertLocked(n)
	}
}

// Snapshot returns a deep copy of the index state.
func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	nodes := make([]Node, 0, len(s.nodes))
	for _, n := range s.nodes {
		nodes = append(nodes, *cloneNode(n))
	}
	return Snapshot{
		App:     "cloudvault-drive",
		Version: 1,
		Rev:     s.rev,
		SavedAt: time.Now().UnixMilli(),
		Nodes:   nodes,
		Meta:    cloneMeta(s.meta),
	}
}

// Rev returns the current revision counter.
func (s *Store) Rev() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.rev
}

// Meta returns a deep copy of index metadata.
func (s *Store) Meta() Meta {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneMeta(s.meta)
}

// UpdateMeta mutates metadata under lock and triggers persistence + backup.
func (s *Store) UpdateMeta(fn func(m *Meta)) {
	s.mu.Lock()
	fn(&s.meta)
	cb := s.changedLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// UpdateMetaQuiet mutates metadata and schedules a local disk flush without bumping rev
// or triggering remote Telegram backup (used for idle sync timestamps).
func (s *Store) UpdateMetaQuiet(fn func(m *Meta)) {
	s.mu.Lock()
	fn(&s.meta)
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = time.AfterFunc(400*time.Millisecond, func() { _ = s.SaveNow() })
	s.mu.Unlock()
}

func (s *Store) tombLocked(k string, at int64) {
	if s.meta.Tombstones == nil {
		s.meta.Tombstones = map[string]int64{}
	}
	s.meta.Tombstones[k] = at
}

func (s *Store) clearTombLocked(k string) {
	if s.meta.Tombstones == nil {
		return
	}
	delete(s.meta.Tombstones, k)
	if len(s.meta.Tombstones) == 0 {
		s.meta.Tombstones = nil
	}
}

// ClearTombstonesPrefix removes tombstones under p (inclusive).
func (s *Store) ClearTombstonesPrefix(p string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.meta.Tombstones == nil {
		return
	}
	k := KeyOf(p)
	pre := k + "/"
	if k == "/" {
		pre = "/"
	}
	for tk := range s.meta.Tombstones {
		if tk == k || strings.HasPrefix(tk, pre) {
			delete(s.meta.Tombstones, tk)
		}
	}
	if len(s.meta.Tombstones) == 0 {
		s.meta.Tombstones = nil
	}
}

func (s *Store) insertLocked(n *Node) {
	k := KeyOf(n.Path)
	pk := KeyOf(ParentOf(n.Path))
	if _, ok := s.nodes[pk]; !ok {
		_, _ = s.mkdirpLocked(ParentOf(n.Path), true)
	}
	s.nodes[k] = n
	if s.children[pk] == nil {
		s.children[pk] = map[string]struct{}{}
	}
	s.children[pk][k] = struct{}{}
	if n.Type == "dir" && s.children[k] == nil {
		s.children[k] = map[string]struct{}{}
	}
}

func (s *Store) changedLocked() func() {
	s.rev++
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = time.AfterFunc(400*time.Millisecond, func() { _ = s.SaveNow() })
	return s.onChange
}

// SaveNow flushes the index atomically to disk.
func (s *Store) SaveNow() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()
	if s.file == "" {
		return nil
	}
	snap := s.Snapshot()
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.file), 0o700); err != nil {
		return err
	}
	tmp := s.file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.file); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Get returns a deep copy of the node at p, or nil.
func (s *Store) Get(p string) *Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n, ok := s.nodes[KeyOf(p)]
	if !ok {
		return nil
	}
	return cloneNode(n)
}

// List returns deep copies of immediate children of directory p.
func (s *Store) List(p string) []Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	set := s.children[KeyOf(p)]
	out := make([]Node, 0, len(set))
	for ck := range set {
		if n, ok := s.nodes[ck]; ok {
			out = append(out, *cloneNode(n))
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path) })
	return out
}

// WalkFiles returns deep copies of all file nodes in the tree (or under prefix if non-empty).
func (s *Store) WalkFiles(prefix string) []Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	pre := ""
	if prefix != "" && Norm(prefix) != "/" {
		pre = KeyOf(prefix) + "/"
	}
	var out []Node
	for k, n := range s.nodes {
		if n.Type != "file" {
			continue
		}
		if pre != "" && !strings.HasPrefix(k, pre) {
			continue
		}
		out = append(out, *cloneNode(n))
	}
	return out
}

func (s *Store) mkdirpLocked(p string, silent bool) (*Node, error) {
	n := Norm(p)
	if n == "/" {
		return s.nodes["/"], nil
	}
	k := KeyOf(n)
	if ex, ok := s.nodes[k]; ok {
		if ex.Type != "dir" {
			return nil, ErrNotDir
		}
		return ex, nil
	}
	if _, err := s.mkdirpLocked(ParentOf(n), true); err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	node := &Node{Path: n, Type: "dir", MTime: now, CTime: now}
	s.insertLocked(node)
	s.clearTombLocked(k)
	if silent {
		s.rev++
	}
	return node, nil
}

// MkdirAll ensures directory p and all parents exist.
func (s *Store) MkdirAll(p string) (*Node, error) {
	s.mu.Lock()
	node, err := s.mkdirpLocked(p, false)
	var cb func()
	if err == nil {
		cb = s.changedLocked()
	}
	var cp *Node
	if node != nil {
		cp = cloneNode(node)
	}
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return cp, err
}

// Mkdir creates a single new directory; parent must already exist.
func (s *Store) Mkdir(p string) (*Node, error) {
	n := Norm(p)
	s.mu.Lock()
	if _, ok := s.nodes[KeyOf(n)]; ok {
		s.mu.Unlock()
		return nil, ErrExists
	}
	parent, ok := s.nodes[KeyOf(ParentOf(n))]
	if !ok || parent.Type != "dir" {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	node, err := s.mkdirpLocked(n, true)
	var cb func()
	if err == nil {
		cb = s.changedLocked()
	}
	var cp *Node
	if node != nil {
		cp = cloneNode(node)
	}
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return cp, err
}

// PutFile inserts or replaces a file node and returns any superseded PartRefs for orphan GC.
func (s *Store) PutFile(p string, size int64, parts []PartRef, mtime int64) ([]PartRef, error) {
	n := Norm(p)
	s.mu.Lock()
	parent, ok := s.nodes[KeyOf(ParentOf(n))]
	if !ok || parent.Type != "dir" {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	k := KeyOf(n)
	old := s.nodes[k]
	if old != nil && old.Type == "dir" {
		s.mu.Unlock()
		return nil, ErrIsDir
	}
	now := time.Now().UnixMilli()
	if mtime <= 0 {
		mtime = now
	}
	ctime := now
	finalPath := n
	var oldParts []PartRef
	if old != nil {
		ctime = old.CTime
		finalPath = old.Path
		oldParts = append([]PartRef(nil), old.Parts...)
	}
	node := &Node{
		Path:  finalPath,
		Type:  "file",
		Size:  size,
		Parts: cloneParts(parts),
		MTime: mtime,
		CTime: ctime,
	}
	if old != nil {
		s.nodes[k] = node
	} else {
		s.insertLocked(node)
	}
	s.clearTombLocked(k)
	cb := s.changedLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return oldParts, nil
}

// ReplacePart updates one matching PartRef in place (used when forwarding files into a folder channel).
func (s *Store) ReplacePart(filePath string, partIndex int, updated PartRef) bool {
	s.mu.Lock()
	n, ok := s.nodes[KeyOf(filePath)]
	if !ok || n.Type != "file" || partIndex < 0 || partIndex >= len(n.Parts) {
		s.mu.Unlock()
		return false
	}
	n.Parts[partIndex] = clonePart(updated)
	cb := s.changedLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true
}

// UpdateSinglePartSize reconciles an unencrypted single-part Telegram photo whose stored size
// (e.g. from PhotoSizeProgressive.Sizes) exceeded the actual EOF returned by upload.getFile.
// It never deletes files and only updates when the backing PartRef still matches.
func (s *Store) UpdateSinglePartSize(filePath string, expected PartRef, newSize int64) bool {
	if newSize <= 0 || expected.Crypto != nil || expected.Thumb == "" {
		return false
	}
	s.mu.Lock()
	n, ok := s.nodes[KeyOf(filePath)]
	if !ok || n.Type != "file" || len(n.Parts) != 1 {
		s.mu.Unlock()
		return false
	}
	cur := n.Parts[0]
	if cur.Crypto != nil || cur.Thumb != expected.Thumb || cur.Tag() != expected.Tag() || newSize >= cur.Size {
		s.mu.Unlock()
		return false
	}
	n.Parts[0].Size = newSize
	n.Size = newSize
	cb := s.changedLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true
}

// ReconcilePhotoPartSize updates any single-part unencrypted photo matching expected (by Tag & Thumb)
// when its stored size exceeded Telegram's confirmed EOF size. Used by background prefetch.
func (s *Store) ReconcilePhotoPartSize(expected PartRef, newSize int64) int {
	if newSize <= 0 || expected.Crypto != nil || expected.Thumb == "" {
		return 0
	}
	targetTag := expected.Tag()
	updated := 0
	s.mu.Lock()
	for _, n := range s.nodes {
		if n.Type != "file" || len(n.Parts) != 1 {
			continue
		}
		cur := n.Parts[0]
		if cur.Crypto != nil || cur.Thumb != expected.Thumb || cur.Tag() != targetTag || newSize >= cur.Size {
			continue
		}
		n.Parts[0].Size = newSize
		n.Size = newSize
		updated++
	}
	var cb func()
	if updated > 0 {
		cb = s.changedLocked()
	}
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return updated
}

// SetMTime updates a node's modification time (Unix ms) if it exists and mtime > 0.
func (s *Store) SetMTime(p string, mtime int64) bool {
	if mtime <= 0 {
		return false
	}
	s.mu.Lock()
	n, ok := s.nodes[KeyOf(p)]
	if !ok {
		s.mu.Unlock()
		return false
	}
	if n.MTime == mtime {
		s.mu.Unlock()
		return true
	}
	n.MTime = mtime
	cb := s.changedLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return true
}

// Remove deletes a file or directory tree recursively and returns removed PartRefs.
func (s *Store) Remove(p string) ([]PartRef, error) {
	k := KeyOf(p)
	if k == "/" {
		return nil, ErrDeleteRoot
	}
	s.mu.Lock()
	removed, err := s.removeLocked(k, time.Now().UnixMilli())
	var cb func()
	if err == nil {
		cb = s.changedLocked()
	}
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return removed, err
}

func (s *Store) removeLocked(k string, now int64) ([]PartRef, error) {
	node, ok := s.nodes[k]
	if !ok {
		return nil, ErrNotFound
	}
	var removed []PartRef
	var walk func(key string)
	walk = func(key string) {
		nd := s.nodes[key]
		if nd == nil {
			return
		}
		if nd.Type == "dir" {
			var kids []string
			for ck := range s.children[key] {
				kids = append(kids, ck)
			}
			for _, ck := range kids {
				walk(ck)
			}
		} else {
			removed = append(removed, cloneParts(nd.Parts)...)
		}
		delete(s.nodes, key)
		delete(s.children, key)
		s.tombLocked(key, now)
	}
	parentKey := KeyOf(ParentOf(node.Path))
	walk(k)
	if pkSet := s.children[parentKey]; pkSet != nil {
		delete(pkSet, k)
	}
	return removed, nil
}

// Move renames or moves a node without re-uploading anything to Telegram.
func (s *Store) Move(from, to string, overwrite bool) ([]PartRef, error) {
	srcNorm := Norm(from)
	dstNorm := Norm(to)
	srcKey := KeyOf(srcNorm)
	dstKey := KeyOf(dstNorm)

	s.mu.Lock()
	src, ok := s.nodes[srcKey]
	if !ok {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if srcKey == dstKey && src.Path == dstNorm {
		s.mu.Unlock()
		return nil, nil
	}
	if srcKey != dstKey && strings.HasPrefix(dstKey+"/", srcKey+"/") {
		s.mu.Unlock()
		return nil, ErrInvalidPath
	}
	parent, ok := s.nodes[KeyOf(ParentOf(dstNorm))]
	if !ok || parent.Type != "dir" {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	now := time.Now().UnixMilli()
	var removed []PartRef
	if ex, exists := s.nodes[dstKey]; exists && dstKey != srcKey {
		if !overwrite {
			s.mu.Unlock()
			return nil, ErrExists
		}
		if ex.Type == "dir" && src.Type == "file" {
			s.mu.Unlock()
			return nil, ErrIsDir
		}
		var err error
		removed, err = s.removeLocked(dstKey, now)
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
	var items []*Node
	var walk func(key string)
	walk = func(key string) {
		nd := s.nodes[key]
		if nd == nil {
			return
		}
		items = append(items, nd)
		if nd.Type == "dir" {
			for ck := range s.children[key] {
				walk(ck)
			}
		}
	}
	walk(srcKey)
	oldRoot := src.Path
	oldParentKey := KeyOf(ParentOf(oldRoot))
	for _, nd := range items {
		k := KeyOf(nd.Path)
		delete(s.nodes, k)
		delete(s.children, k)
		s.tombLocked(k, now)
	}
	if set := s.children[oldParentKey]; set != nil {
		delete(set, srcKey)
	}
	for _, nd := range items {
		nd.Path = dstNorm + nd.Path[len(oldRoot):]
		s.insertLocked(nd)
		s.clearTombLocked(KeyOf(nd.Path))
	}
	cb := s.changedLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return removed, nil
}

// Copy duplicates index entries sharing the same Telegram messages (zero re-upload).
func (s *Store) Copy(from, to string, overwrite bool) ([]PartRef, error) {
	dstNorm := Norm(to)
	srcKey := KeyOf(from)
	dstKey := KeyOf(dstNorm)

	s.mu.Lock()
	src, ok := s.nodes[srcKey]
	if !ok {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if srcKey != dstKey && strings.HasPrefix(dstKey+"/", srcKey+"/") {
		s.mu.Unlock()
		return nil, ErrInvalidPath
	}
	parent, ok := s.nodes[KeyOf(ParentOf(dstNorm))]
	if !ok || parent.Type != "dir" {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	var removed []PartRef
	if _, exists := s.nodes[dstKey]; exists {
		if !overwrite {
			s.mu.Unlock()
			return nil, ErrExists
		}
		var err error
		removed, err = s.removeLocked(dstKey, time.Now().UnixMilli())
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
	var items []*Node
	var walk func(key string)
	walk = func(key string) {
		nd := s.nodes[key]
		if nd == nil {
			return
		}
		items = append(items, cloneNode(nd))
		if nd.Type == "dir" {
			for ck := range s.children[key] {
				walk(ck)
			}
		}
	}
	walk(srcKey)
	oldRoot := src.Path
	for _, nd := range items {
		nd.Path = dstNorm + nd.Path[len(oldRoot):]
		s.insertLocked(nd)
		s.clearTombLocked(KeyOf(nd.Path))
	}
	cb := s.changedLocked()
	s.mu.Unlock()
	if cb != nil {
		cb()
	}
	return removed, nil
}

// UsedTags returns the set of all message tags currently referenced by any file node.
func (s *Store) UsedTags() map[string]struct{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	used := map[string]struct{}{}
	for _, n := range s.nodes {
		if n.Type == "file" {
			for _, pt := range n.Parts {
				used[pt.Tag()] = struct{}{}
			}
		}
	}
	return used
}

// FreePath returns a collision-free virtual path like "photo (2).jpg".
func (s *Store) FreePath(p string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := Norm(p)
	if _, ok := s.nodes[KeyOf(n)]; !ok {
		return n
	}
	ext := path.Ext(n)
	base := n[:len(n)-len(ext)]
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, ok := s.nodes[KeyOf(cand)]; !ok {
			return cand
		}
	}
}

// Stats returns aggregate counts of files, directories, and virtual plaintext bytes.
func (s *Store) Stats() Stats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var st Stats
	for _, n := range s.nodes {
		if n.Type == "file" {
			st.Files++
			st.Bytes += n.Size
		} else {
			st.Dirs++
		}
	}
	if st.Dirs > 0 {
		st.Dirs-- // exclude root "/"
	}
	return st
}

func clonePart(p PartRef) PartRef {
	out := p
	if p.Chat != nil {
		c := *p.Chat
		out.Chat = &c
	}
	if p.Crypto != nil {
		cx := *p.Crypto
		out.Crypto = &cx
	}
	return out
}

func cloneParts(parts []PartRef) []PartRef {
	if len(parts) == 0 {
		return nil
	}
	out := make([]PartRef, len(parts))
	for i, p := range parts {
		out[i] = clonePart(p)
	}
	return out
}

func cloneNode(n *Node) *Node {
	if n == nil {
		return nil
	}
	cp := *n
	cp.Parts = cloneParts(n.Parts)
	return &cp
}

func cloneMeta(m Meta) Meta {
	var out Meta
	b, err := json.Marshal(m)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}
