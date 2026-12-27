package folders

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"cloudvault/internal/config"
	"cloudvault/internal/index"
	"cloudvault/internal/storage"
)

const captionWait = 10 * time.Minute

// FolderView summarizes a linked folder-channel for the UI.
type FolderView struct {
	Key     string `json:"key"`
	Path    string `json:"path"`
	Title   string `json:"title"`
	Off     bool   `json:"off"`
	Deleted bool   `json:"deleted"`
	Files   int    `json:"files"`
}

// Manager keeps top-level virtual folders (except /Telegram) synchronized with private Telegram channels.
type Manager struct {
	index   *index.Store
	backend func() storage.Backend
	logFn   func(string)
	orphans func([]index.PartRef)

	mu       sync.Mutex
	pending  map[string]struct{}
	creating map[string]chan struct{}
	timer    *time.Timer
}

// NewManager constructs a bidirectional folder-channel manager.
func NewManager(idx *index.Store, backend func() storage.Backend, logFn func(string), orphans func([]index.PartRef)) *Manager {
	if logFn == nil {
		logFn = func(string) {}
	}
	if orphans == nil {
		orphans = func([]index.PartRef) {}
	}
	return &Manager{
		index:    idx,
		backend:  backend,
		logFn:    logFn,
		orphans:  orphans,
		pending:  map[string]struct{}{},
		creating: map[string]chan struct{}{},
	}
}

// Top returns "/Folder" for any path inside a top-level folder (nil/empty for "/" and "/Telegram").
func (m *Manager) Top(p string) string {
	n := index.Norm(p)
	segs := strings.Split(n, "/")
	if len(segs) < 2 || segs[1] == "" {
		return ""
	}
	top := "/" + segs[1]
	if index.KeyOf(top) == index.KeyOf(storage.TelegramRootFolder) {
		return ""
	}
	return top
}

func (m *Manager) entry(top string) *index.FolderMeta {
	if top == "" {
		return nil
	}
	meta := m.index.Meta()
	if meta.Folders == nil {
		return nil
	}
	return meta.Folders[index.KeyOf(top)]
}

func (m *Manager) byChannel(id string) *index.FolderMeta {
	meta := m.index.Meta()
	for _, f := range meta.Folders {
		if f != nil && f.Ref != nil && f.Ref.ID == id {
			return f
		}
	}
	return nil
}

// ChannelFor returns the private channel backing p (creating one if needed).
func (m *Manager) ChannelFor(ctx context.Context, p string) (*config.ChatRef, error) {
	top := m.Top(p)
	if top == "" || index.Norm(p) == top {
		return nil, nil
	}
	n := m.index.Get(top)
	if n == nil || n.Type != "dir" {
		return nil, nil
	}
	if e := m.entry(top); e != nil && !e.Off {
		return e.Ref, nil
	}
	e, err := m.ensureChannel(ctx, top)
	if err != nil {
		return nil, err
	}
	return e.Ref, nil
}

func (m *Manager) ensureChannel(ctx context.Context, top string) (*index.FolderMeta, error) {
	k := index.KeyOf(top)
	m.mu.Lock()
	if wait, busy := m.creating[k]; busy {
		m.mu.Unlock()
		<-wait
		if e := m.entry(top); e != nil {
			return e, nil
		}
		return nil, fmt.Errorf("folder channel creation failed for %s", top)
	}
	done := make(chan struct{})
	m.creating[k] = done
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.creating, k)
		close(done)
		m.mu.Unlock()
	}()

	if old := m.entry(top); old != nil && old.Off {
		m.index.UpdateMeta(func(meta *index.Meta) {
			if meta.Folders != nil && meta.Folders[k] != nil {
				meta.Folders[k].Off = false
				meta.Folders[k].LastID = 0
				meta.Folders[k].At = time.Now().UnixMilli()
			}
		})
		m.logFn(fmt.Sprintf("Folder %q re-linked to channel %q.", index.BaseOf(top), old.Title))
		return m.entry(top), nil
	}
	b := m.backend()
	if b == nil {
		return nil, fmt.Errorf("not connected to Telegram")
	}
	title := index.BaseOf(top)
	ref, err := b.CreateChannel(ctx, title)
	if err != nil {
		return nil, err
	}
	fm := &index.FolderMeta{Path: top, Title: title, Ref: ref, At: time.Now().UnixMilli()}
	m.index.UpdateMeta(func(meta *index.Meta) {
		if meta.Folders == nil {
			meta.Folders = map[string]*index.FolderMeta{}
		}
		meta.Folders[k] = fm
	})
	m.logFn(fmt.Sprintf("Created private channel %q for folder %s.", title, top))
	return fm, nil
}

// OnCreateFolder schedules channel creation for newly created top-level folders.
func (m *Manager) OnCreateFolder(p string) {
	if top := m.Top(p); top != "" {
		m.mu.Lock()
		m.pending[top] = struct{}{}
		m.mu.Unlock()
		m.schedule()
	}
}

// OnMove updates folder-channel bindings when top-level folders are renamed or moved.
func (m *Manager) OnMove(from, to string, isCopy bool) {
	fromTop, toTop := m.Top(from), m.Top(to)
	e := m.entry(fromTop)
	if !isCopy && e != nil && index.Norm(from) == fromTop {
		if toTop != "" && index.Norm(to) == toTop {
			newTitle := index.BaseOf(toTop)
			m.index.UpdateMeta(func(meta *index.Meta) {
				if meta.Folders == nil {
					return
				}
				old := meta.Folders[index.KeyOf(fromTop)]
				if old == nil {
					return
				}
				delete(meta.Folders, index.KeyOf(fromTop))
				old.Path = toTop
				old.Title = newTitle
				old.At = time.Now().UnixMilli()
				meta.Folders[index.KeyOf(toTop)] = old
			})
			if !e.Off {
				if b := m.backend(); b != nil {
					go func() {
						if err := b.RenameChannel(context.Background(), e.Ref, newTitle); err != nil {
							m.logFn("Could not rename channel: " + err.Error())
						} else {
							m.logFn(fmt.Sprintf("Channel renamed to %q.", newTitle))
						}
					}()
				}
			}
			return
		}
		// Moved out of root: detach without deleting Telegram channel.
		m.index.UpdateMeta(func(meta *index.Meta) {
			if meta.Folders != nil && meta.Folders[index.KeyOf(fromTop)] != nil {
				meta.Folders[index.KeyOf(fromTop)].Off = true
				meta.Folders[index.KeyOf(fromTop)].At = time.Now().UnixMilli()
			}
		})
	}
	if toTop != "" {
		m.mu.Lock()
		m.pending[toTop] = struct{}{}
		m.mu.Unlock()
		m.schedule()
	}
}

// BeforeDelete protects whole linked folders: deleting a top-level folder detaches it
// instead of wiping the backing Telegram channel.
func (m *Manager) BeforeDelete(p string) bool {
	top := m.Top(p)
	e := m.entry(top)
	if e == nil || index.Norm(p) != top || e.Off {
		return false
	}
	m.index.UpdateMeta(func(meta *index.Meta) {
		if meta.Folders != nil && meta.Folders[index.KeyOf(top)] != nil {
			meta.Folders[index.KeyOf(top)].Off = true
			meta.Folders[index.KeyOf(top)].At = time.Now().UnixMilli()
		}
	})
	m.logFn(fmt.Sprintf("Folder %q removed from drive (Telegram channel %q preserved; restore in Sync).", index.BaseOf(top), e.Title))
	return true
}

func (m *Manager) schedule() {
	m.mu.Lock()
	if m.timer != nil {
		m.timer.Stop()
	}
	m.timer = time.AfterFunc(6*time.Second, func() {
		_ = m.ProcessPending(context.Background())
	})
	m.mu.Unlock()
}

// ProcessPending creates channels for queued folders and forwards misplaced files into them.
func (m *Manager) ProcessPending(ctx context.Context) error {
	m.mu.Lock()
	list := make([]string, 0, len(m.pending))
	for top := range m.pending {
		list = append(list, top)
	}
	m.pending = map[string]struct{}{}
	m.mu.Unlock()
	for _, top := range list {
		n := m.index.Get(top)
		if n == nil || n.Type != "dir" {
			continue
		}
		e := m.entry(top)
		var ref *config.ChatRef
		if e != nil && !e.Off {
			ref = e.Ref
		} else {
			created, err := m.ensureChannel(ctx, top)
			if err != nil {
				m.logFn("Could not create folder channel: " + err.Error())
				continue
			}
			ref = created.Ref
		}
		m.reallocate(ctx, top, ref)
	}
	return nil
}

func (m *Manager) reallocate(ctx context.Context, top string, ref *config.ChatRef) {
	b := m.backend()
	if b == nil {
		return
	}
	type item struct {
		path    string
		partIdx int
		part    index.PartRef
	}
	groups := map[string][]item{}
	refs := map[string]*config.ChatRef{}
	for _, n := range m.index.WalkFiles(top) {
		for i, pt := range n.Parts {
			if pt.Chat != nil && pt.Chat.Type == "channel" && pt.Chat.ID == ref.ID {
				continue
			}
			gk := "main"
			if pt.Chat != nil {
				gk = pt.Chat.Type + ":" + pt.Chat.ID
				refs[gk] = pt.Chat
			}
			groups[gk] = append(groups[gk], item{path: n.Path, partIdx: i, part: pt})
		}
	}
	moved := 0
	for gk, items := range groups {
		fromRef := refs[gk]
		for a := 0; a < len(items); a += 100 {
			end := a + 100
			if end > len(items) {
				end = len(items)
			}
			batch := items[a:end]
			ids := make([]int, len(batch))
			for i, it := range batch {
				ids[i] = it.part.MsgID
			}
			newIDs, err := b.ForwardMessages(ctx, fromRef, ids, ref)
			if err != nil {
				m.logFn("Could not forward files into folder channel: " + err.Error())
				continue
			}
			var oldParts []index.PartRef
			for i, it := range batch {
				if i >= len(newIDs) || newIDs[i] == 0 {
					continue
				}
				updated := it.part
				updated.MsgID = newIDs[i]
				updated.Chat = &config.ChatRef{Type: ref.Type, ID: ref.ID, Hash: ref.Hash}
				updated.Owner = true
				if m.index.ReplacePart(it.path, it.partIdx, updated) {
					oldParts = append(oldParts, it.part)
					moved++
				}
			}
			m.orphans(oldParts)
		}
	}
	if moved > 0 {
		m.logFn(fmt.Sprintf("%d file(s) moved into channel for folder %s.", moved, top))
	}
}

// DetectChannels discovers private channels created from phone/other clients, syncs renames, and drops deleted channels.
func (m *Manager) DetectChannels(ctx context.Context) error {
	b := m.backend()
	if b == nil {
		return nil
	}
	channels, err := b.MyPrivateChannels(ctx)
	if err != nil {
		return err
	}
	meta := m.index.Meta()
	syncChats := map[string]*index.SyncChatMeta{}
	if meta.Sync != nil {
		syncChats = meta.Sync.Chats
	}
	seen := map[string]struct{}{}
	for _, c := range channels {
		seen[c.Ref.ID] = struct{}{}
		e := m.byChannel(c.Ref.ID)
		if e != nil {
			if e.Off || c.Title == e.Title {
				continue
			}
			newPath := "/" + storage.SafeFileName(c.Title, "Channel")
			oldPath := e.Path
			if index.KeyOf(newPath) != index.KeyOf(oldPath) && m.index.Get(newPath) == nil && m.index.Get(oldPath) != nil {
				if _, err := m.index.Move(oldPath, newPath, false); err == nil {
					m.index.UpdateMeta(func(mt *index.Meta) {
						if mt.Folders == nil {
							return
						}
						delete(mt.Folders, index.KeyOf(oldPath))
						e.Path = newPath
						e.Title = c.Title
						e.At = time.Now().UnixMilli()
						mt.Folders[index.KeyOf(newPath)] = e
					})
					m.logFn(fmt.Sprintf("Channel renamed on Telegram: %s -> %s", oldPath, newPath))
				}
			} else {
				m.index.UpdateMeta(func(mt *index.Meta) {
					if mt.Folders != nil && mt.Folders[index.KeyOf(oldPath)] != nil {
						mt.Folders[index.KeyOf(oldPath)].Title = c.Title
						mt.Folders[index.KeyOf(oldPath)].At = time.Now().UnixMilli()
					}
				})
			}
			continue
		}
		if sc := syncChats["c"+c.Ref.ID]; sc != nil && sc.On {
			continue // already imported via Sync -> /Telegram
		}
		p := "/" + storage.SafeFileName(c.Title, "Channel")
		if ex := m.index.Get(p); ex != nil && ex.Type != "dir" {
			continue
		}
		if occ := m.entry(p); occ != nil && !occ.Off {
			p += " (channel)"
			if m.index.Get(p) != nil || m.entry(p) != nil {
				continue
			}
		}
		if _, err := m.index.MkdirAll(p); err != nil {
			continue
		}
		m.index.UpdateMeta(func(mt *index.Meta) {
			if mt.Folders == nil {
				mt.Folders = map[string]*index.FolderMeta{}
			}
			mt.Folders[index.KeyOf(p)] = &index.FolderMeta{
				Path:  p,
				Title: c.Title,
				Ref:   &config.ChatRef{Type: "channel", ID: c.Ref.ID, Hash: c.Ref.Hash},
				At:    time.Now().UnixMilli(),
			}
		})
		m.logFn(fmt.Sprintf("Private channel %q added as folder %s.", c.Title, p))
	}

	// Remove entries whose backing channel was deleted on Telegram.
	for k, e := range m.index.Meta().Folders {
		if e == nil || e.Ref == nil {
			continue
		}
		if _, ok := seen[e.Ref.ID]; ok {
			continue
		}
		if b.ChannelExists(ctx, e.Ref) {
			continue
		}
		if m.index.Get(e.Path) != nil {
			_, _ = m.index.Remove(e.Path)
		}
		m.index.UpdateMeta(func(mt *index.Meta) {
			if mt.Folders != nil {
				delete(mt.Folders, k)
			}
		})
		m.logFn(fmt.Sprintf("Channel %q was deleted on Telegram; removed from folders.", e.Title))
	}
	return nil
}

// ImportNew brings media sent directly into folder channels (e.g. from phone) into the virtual drive.
func (m *Manager) ImportNew(ctx context.Context) (int, error) {
	b := m.backend()
	if b == nil {
		return 0, nil
	}
	known := m.index.UsedTags()
	total := 0
	for k, e := range m.index.Meta().Folders {
		if e == nil || e.Off || e.Ref == nil {
			continue
		}
		if m.index.Get(e.Path) == nil {
			_, _ = m.index.MkdirAll(e.Path)
		}
		maxID := e.LastID
		minDeferred := int(^uint(0) >> 1)
		added := 0
		err := b.ScanChannel(ctx, e.Ref, e.LastID, func(msg storage.ScannedMessage) error {
			if msg.MsgID > maxID {
				maxID = msg.MsgID
			}
			if msg.Info == nil {
				return nil
			}
			tag := fmt.Sprintf("c%s:%d", e.Ref.ID, msg.MsgID)
			if _, ok := known[tag]; ok {
				return nil
			}
			caption := strings.TrimSpace(msg.Caption)
			if strings.HasPrefix(caption, "🔒 ") {
				return nil // encrypted file managed strictly by the encrypted index
			}
			dest := e.Path + "/" + storage.SafeFileName(msg.Info.Name, fmt.Sprintf("file_%d", msg.MsgID))
			if strings.HasPrefix(caption, "📁 ") {
				// Fixed Tele2Drive bug: recognize BOTH "(part N/M)" and legacy "(parte N/M)"!
				if storage.IsMultiPartCaption(caption) {
					return nil
				}
				if time.Since(time.Unix(msg.Date, 0)) < captionWait {
					if msg.MsgID < minDeferred {
						minDeferred = msg.MsgID
					}
					return nil
				}
				orig := index.Norm(strings.TrimSpace(strings.TrimPrefix(caption, "📁 ")))
				segs := strings.Split(orig, "/")
				if len(segs) > 2 {
					safe := make([]string, 0, len(segs)-2)
					for _, seg := range segs[2:] {
						safe = append(safe, storage.SafeFileName(seg, "item"))
					}
					dest = e.Path + "/" + strings.Join(safe, "/")
				}
			}
			dir := index.ParentOf(dest)
			if ex := m.index.Get(dir); ex != nil && ex.Type != "dir" {
				return nil
			}
			_, _ = m.index.MkdirAll(dir)
			p := m.index.FreePath(dest)
			mtime := msg.Date * 1000
			if mtime <= 0 {
				mtime = time.Now().UnixMilli()
			}
			if tomb := m.index.Meta().Tombstones[index.KeyOf(p)]; tomb >= mtime {
				known[tag] = struct{}{}
				return nil
			}
			pt := index.PartRef{
				MsgID: msg.MsgID,
				Size:  msg.Info.Size,
				Chat:  &config.ChatRef{Type: "channel", ID: e.Ref.ID, Hash: e.Ref.Hash},
				Owner: true,
				Thumb: msg.Info.Thumb,
			}
			if _, err := m.index.PutFile(p, msg.Info.Size, []index.PartRef{pt}, mtime); err == nil {
				known[tag] = struct{}{}
				added++
				total++
			}
			return nil
		})
		if err != nil {
			m.logFn(fmt.Sprintf("Folder scan error (%s): %v", e.Title, err))
			continue
		}
		if minDeferred != int(^uint(0)>>1) && minDeferred-1 < maxID {
			if minDeferred-1 > e.LastID {
				maxID = minDeferred - 1
			} else {
				maxID = e.LastID
			}
		}
		if maxID != e.LastID {
			m.index.UpdateMeta(func(mt *index.Meta) {
				if mt.Folders != nil && mt.Folders[k] != nil {
					mt.Folders[k].LastID = maxID
				}
			})
		}
		if added > 0 {
			m.logFn(fmt.Sprintf("Channel %q: %d new file(s) added to %s.", e.Title, added, e.Path))
		}
	}
	return total, nil
}

// ReconcileDeleted removes drive entries whose backing messages were deleted directly inside Telegram.
func (m *Manager) ReconcileDeleted(ctx context.Context) error {
	b := m.backend()
	if b == nil {
		return nil
	}
	for _, e := range m.index.Meta().Folders {
		if e == nil || e.Off || e.Ref == nil {
			continue
		}
		type item struct {
			path string
			id   int
		}
		var items []item
		for _, n := range m.index.WalkFiles(e.Path) {
			for _, pt := range n.Parts {
				if pt.Chat != nil && pt.Chat.ID == e.Ref.ID {
					items = append(items, item{path: n.Path, id: pt.MsgID})
				}
			}
		}
		missing := map[string]struct{}{}
		for a := 0; a < len(items); a += 100 {
			end := a + 100
			if end > len(items) {
				end = len(items)
			}
			batch := items[a:end]
			ids := make([]int, len(batch))
			for i, it := range batch {
				ids[i] = it.id
			}
			exists, err := b.MessagesExist(ctx, e.Ref, ids)
			if err != nil {
				break
			}
			for i, it := range batch {
				if i < len(exists) && !exists[i] {
					missing[it.path] = struct{}{}
				}
			}
		}
		for p := range missing {
			removed, err := m.index.Remove(p)
			if err != nil {
				continue
			}
			var rest []index.PartRef
			for _, pt := range removed {
				if pt.Chat == nil || pt.Chat.ID != e.Ref.ID {
					rest = append(rest, pt)
				}
			}
			m.orphans(rest)
		}
		if len(missing) > 0 {
			m.logFn(fmt.Sprintf("Channel %q: %d file(s) deleted on Telegram removed from %s.", e.Title, len(missing), e.Path))
		}
	}
	return nil
}

// ReconcileMainChannel removes drive files whose main-channel messages were deleted directly on Telegram.
func (m *Manager) ReconcileMainChannel(ctx context.Context) error {
	b := m.backend()
	if b == nil {
		return nil
	}
	type item struct {
		path string
		id   int
	}
	var items []item
	for _, n := range m.index.WalkFiles("") {
		for _, pt := range n.Parts {
			if pt.Chat == nil && pt.MsgID > 0 {
				items = append(items, item{path: n.Path, id: pt.MsgID})
			}
		}
	}
	missing := map[string]struct{}{}
	for a := 0; a < len(items); a += 100 {
		end := a + 100
		if end > len(items) {
			end = len(items)
		}
		batch := items[a:end]
		ids := make([]int, len(batch))
		for i, it := range batch {
			ids[i] = it.id
		}
		exists, err := b.MessagesExist(ctx, nil, ids)
		if err != nil {
			return err
		}
		for i, it := range batch {
			if i < len(exists) && !exists[i] {
				missing[it.path] = struct{}{}
			}
		}
	}
	for p := range missing {
		removed, err := m.index.Remove(p)
		if err == nil && len(removed) > 1 {
			m.orphans(removed)
		}
	}
	if len(missing) > 0 {
		m.logFn(fmt.Sprintf("Main channel: %d file(s) deleted on Telegram removed from drive.", len(missing)))
	}
	return nil
}

// Reactivate re-attaches a previously detached folder-channel.
func (m *Manager) Reactivate(key string) (*index.FolderMeta, error) {
	e := m.index.Meta().Folders[key]
	if e == nil {
		return nil, fmt.Errorf("folder not found")
	}
	if e.Deleted {
		return nil, fmt.Errorf("channel was deleted on Telegram")
	}
	if ex := m.entry(e.Path); m.index.Get(e.Path) != nil && ex != nil && ex.Ref.ID != e.Ref.ID {
		return nil, fmt.Errorf("another folder %s already exists", e.Path)
	}
	m.index.ClearTombstonesPrefix(e.Path)
	_, _ = m.index.MkdirAll(e.Path)
	m.index.UpdateMeta(func(mt *index.Meta) {
		if mt.Folders != nil && mt.Folders[key] != nil {
			mt.Folders[key].Off = false
			mt.Folders[key].LastID = 0
			mt.Folders[key].At = time.Now().UnixMilli()
		}
	})
	return e, nil
}

// Forget removes a folder-channel link from the index without touching Telegram.
func (m *Manager) Forget(key string) error {
	e := m.index.Meta().Folders[key]
	if e == nil {
		return fmt.Errorf("folder not found")
	}
	if m.index.Get(e.Path) != nil {
		_, _ = m.index.Remove(e.Path)
	}
	m.index.UpdateMeta(func(mt *index.Meta) {
		if mt.Folders != nil {
			delete(mt.Folders, key)
		}
	})
	m.logFn(fmt.Sprintf("Folder %q forgotten (Telegram untouched).", e.Title))
	return nil
}

// List returns folder-channel entries sorted by path for UI display.
func (m *Manager) List() []FolderView {
	meta := m.index.Meta()
	var out []FolderView
	for k, e := range meta.Folders {
		if e == nil {
			continue
		}
		files := 0
		if !e.Off {
			files = len(m.index.WalkFiles(e.Path))
		}
		out = append(out, FolderView{
			Key:     k,
			Path:    e.Path,
			Title:   e.Title,
			Off:     e.Off,
			Deleted: e.Deleted,
			Files:   files,
		})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path) })
	return out
}
