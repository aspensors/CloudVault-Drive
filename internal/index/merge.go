package index

import (
	"encoding/json"
	"time"
)

const tombstoneTTLMs int64 = 30 * 24 * 3600 * 1000

func nodeSig(n *Node) string {
	if n == nil {
		return ""
	}
	if n.Type == "dir" {
		return "d"
	}
	b, _ := json.Marshal([]any{n.Size, n.Parts, n.MTime})
	return string(b)
}

func mapNodes(s *Snapshot) map[string]*Node {
	m := map[string]*Node{}
	if s == nil {
		return m
	}
	for i := range s.Nodes {
		n := s.Nodes[i]
		if n.Path == "/" {
			continue
		}
		m[KeyOf(n.Path)] = cloneNode(&n)
	}
	return m
}

func mergeMeta(base, local, remote Meta) Meta {
	out := cloneMeta(remote)
	out.FoldersMigrated = local.FoldersMigrated || remote.FoldersMigrated

	// Sync chats: latest `at` wins, lastId takes max.
	chats := map[string]*SyncChatMeta{}
	cb := map[string]*SyncChatMeta{}
	cl := map[string]*SyncChatMeta{}
	cr := map[string]*SyncChatMeta{}
	if base.Sync != nil {
		cb = base.Sync.Chats
	}
	if local.Sync != nil {
		cl = local.Sync.Chats
	}
	if remote.Sync != nil {
		cr = remote.Sync.Chats
	}
	keys := map[string]struct{}{}
	for k := range cl {
		keys[k] = struct{}{}
	}
	for k := range cr {
		keys[k] = struct{}{}
	}
	for k := range keys {
		l, r := cl[k], cr[k]
		var picked SyncChatMeta
		switch {
		case l == nil:
			picked = *r
		case r == nil:
			picked = *l
		case l.At >= r.At:
			picked = *l
		default:
			picked = *r
		}
		lastID := picked.LastID
		if l != nil && l.LastID > lastID {
			lastID = l.LastID
		}
		if r != nil && r.LastID > lastID {
			lastID = r.LastID
		}
		if b := cb[k]; b != nil && b.LastID > lastID {
			lastID = b.LastID
		}
		picked.LastID = lastID
		cp := picked
		chats[k] = &cp
	}
	var lastSync int64
	if remote.Sync != nil && remote.Sync.Last > lastSync {
		lastSync = remote.Sync.Last
	}
	if local.Sync != nil && local.Sync.Last > lastSync {
		lastSync = local.Sync.Last
	}
	var savedSorted map[string]int
	for _, src := range []*SyncMeta{remote.Sync, local.Sync} {
		if src == nil || len(src.SavedSorted) == 0 {
			continue
		}
		if savedSorted == nil {
			savedSorted = map[string]int{}
		}
		for k, v := range src.SavedSorted {
			if cur, ok := savedSorted[k]; !ok || (cur <= 0 && v > 0) {
				savedSorted[k] = v
			}
		}
	}
	out.Sync = &SyncMeta{Last: lastSync, Chats: chats, SavedSorted: savedSorted}

	// Vault: newest timestamp wins (password rotation on another PC).
	switch {
	case local.Vault != nil && remote.Vault != nil:
		if local.Vault.At >= remote.Vault.At {
			v := *local.Vault
			out.Vault = &v
		} else {
			v := *remote.Vault
			out.Vault = &v
		}
	case local.Vault != nil:
		v := *local.Vault
		out.Vault = &v
	case remote.Vault != nil:
		v := *remote.Vault
		out.Vault = &v
	}

	// Folders <-> channels: merge by channel ID, newest `at` wins, lastId = max.
	byChannel := map[string]*FolderMeta{}
	for _, side := range []map[string]*FolderMeta{base.Folders, remote.Folders, local.Folders} {
		for _, f := range side {
			if f == nil || f.Ref == nil || f.Ref.ID == "" {
				continue
			}
			id := f.Ref.ID
			cur := byChannel[id]
			cp := *f
			if f.Ref != nil {
				r := *f.Ref
				cp.Ref = &r
			}
			if cur == nil {
				byChannel[id] = &cp
				continue
			}
			lastID := cur.LastID
			if cp.LastID > lastID {
				lastID = cp.LastID
			}
			if cp.At >= cur.At {
				cp.LastID = lastID
				byChannel[id] = &cp
			} else {
				cur.LastID = lastID
			}
		}
	}
	activeIDs := map[string]struct{}{}
	for _, side := range []map[string]*FolderMeta{local.Folders, remote.Folders} {
		for _, f := range side {
			if f != nil && f.Ref != nil && f.Ref.ID != "" {
				activeIDs[f.Ref.ID] = struct{}{}
			}
		}
	}
	out.Folders = map[string]*FolderMeta{}
	for id := range activeIDs {
		if f, ok := byChannel[id]; ok {
			out.Folders[KeyOf(f.Path)] = f
		}
	}
	return out
}

// MergeSnapshots performs a 3-way merge of base, local, and remote index snapshots.
// Returns the merged snapshot and whether it is identical to remote.
func MergeSnapshots(base *Snapshot, local, remote Snapshot) (Snapshot, bool) {
	B := mapNodes(base)
	L := mapNodes(&local)
	R := mapNodes(&remote)
	now := time.Now().UnixMilli()

	tombstones := map[string]int64{}
	for _, src := range []map[string]int64{local.Meta.Tombstones, remote.Meta.Tombstones} {
		for k, at := range src {
			if at <= 0 {
				continue
			}
			if at > 1_000_000_000_000 && now-at > tombstoneTTLMs {
				continue
			}
			if at > tombstones[k] {
				tombstones[k] = at
			}
		}
	}

	keys := map[string]struct{}{}
	for k := range L {
		keys[k] = struct{}{}
	}
	for k := range R {
		keys[k] = struct{}{}
	}
	outMap := map[string]*Node{}
	for k := range keys {
		b, l, r := B[k], L[k], R[k]
		sb, sl, sr := nodeSig(b), nodeSig(l), nodeSig(r)
		var picked *Node
		switch {
		case l != nil && r != nil:
			switch {
			case sl == sr:
				picked = l
			case sl == sb:
				picked = r
			case sr == sb:
				picked = l
			case r.MTime > l.MTime:
				picked = r
			default:
				picked = l
			}
		case l != nil:
			if !(b != nil && sl == sb) {
				picked = l
			}
		default:
			if !(b != nil && sr == sb) {
				picked = r
			}
		}
		if picked != nil {
			if tAt := tombstones[k]; tAt > 0 {
				nt := picked.MTime
				if picked.CTime > nt {
					nt = picked.CTime
				}
				if tAt >= nt {
					picked = nil
				} else {
					delete(tombstones, k)
				}
			}
		}
		if picked != nil {
			outMap[k] = picked
		}
	}

	var baseMeta Meta
	if base != nil {
		baseMeta = base.Meta
	}
	meta := mergeMeta(baseMeta, local.Meta, remote.Meta)
	if len(tombstones) > 0 {
		meta.Tombstones = tombstones
	} else {
		meta.Tombstones = nil
	}

	nodes := make([]Node, 0, len(outMap))
	for _, n := range outMap {
		nodes = append(nodes, *n)
	}
	equal := len(nodes) == len(R)
	if equal {
		for _, n := range nodes {
			if nodeSig(R[KeyOf(n.Path)]) != nodeSig(&n) {
				equal = false
				break
			}
		}
	}
	if equal {
		equal = sameJSON(meta.Sync, remote.Meta.Sync) &&
			sameJSON(meta.Folders, remote.Meta.Folders) &&
			sameJSON(meta.Vault, remote.Meta.Vault) &&
			sameJSON(meta.Tombstones, remote.Meta.Tombstones)
	}
	rev := local.Rev
	if remote.Rev > rev {
		rev = remote.Rev
	}
	if !equal {
		rev++
	}
	return Snapshot{
		App:     "cloudvault-drive",
		Version: 1,
		Rev:     rev,
		SavedAt: now,
		Nodes:   nodes,
		Meta:    meta,
	}, equal
}

func sameJSON(a, b any) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return string(ab) == string(bb)
}
