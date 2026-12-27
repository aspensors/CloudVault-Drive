package syncer

import (
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"cloudvault/internal/config"
	"cloudvault/internal/index"
	"cloudvault/internal/storage"
)

// Progress reports live media-import progress to the UI.
type Progress struct {
	Chat  string `json:"chat"`
	Added int    `json:"added"`
	Seen  int    `json:"seen"`
}

// ImportChats scans enabled Telegram conversations and creates reference-only index entries
// under /Telegram/<Chat>/<Category>. Original messages are never copied or deleted.
func ImportChats(
	ctx context.Context,
	b storage.Backend,
	idx *index.Store,
	chats []*index.SyncChatMeta,
	logFn func(string),
	onProgress func(Progress),
) (int, error) {
	if logFn == nil {
		logFn = func(string) {}
	}
	known := idx.UsedTags()
	total := 0
	for _, c := range chats {
		if ctx.Err() != nil {
			break
		}
		if c == nil || !c.On || c.Ref == nil {
			continue
		}
		baseFolder := storage.TelegramRootFolder + "/" + storage.SafeFileName(c.Title, "Chat")
		prefix := refPrefix(c.Ref)
		maxID := c.LastID
		added, seen := 0, 0
		if onProgress != nil {
			onProgress(Progress{Chat: c.Title, Added: 0, Seen: 0})
		}
		err := b.ScanMedia(ctx, c.Ref, c.LastID, func(msg storage.ScannedMessage) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			seen++
			if msg.MsgID > maxID {
				maxID = msg.MsgID
			}
			if msg.Info == nil {
				return nil
			}
			tag := fmt.Sprintf("%s:%d", prefix, msg.MsgID)
			if _, ok := known[tag]; ok {
				return nil
			}
			cat := storage.ClassifyMedia(msg.Info.Name, msg.Info.Mime)
			dir := baseFolder + "/" + cat
			_, _ = idx.MkdirAll(dir)
			p := idx.FreePath(dir + "/" + storage.SafeFileName(msg.Info.Name, fmt.Sprintf("file_%d", msg.MsgID)))
			mtime := msg.Date * 1000
			if mtime <= 0 {
				mtime = time.Now().UnixMilli()
			}
			if tomb := idx.Meta().Tombstones[index.KeyOf(p)]; tomb >= mtime {
				known[tag] = struct{}{}
				return nil
			}
			pt := index.PartRef{
				MsgID: msg.MsgID,
				Size:  msg.Info.Size,
				Chat:  &config.ChatRef{Type: c.Ref.Type, ID: c.Ref.ID, Hash: c.Ref.Hash},
				Owner: false, // imported: never delete original on Telegram
				Thumb: msg.Info.Thumb,
			}
			if _, err := idx.PutFile(p, msg.Info.Size, []index.PartRef{pt}, mtime); err == nil {
				known[tag] = struct{}{}
				added++
				total++
				if onProgress != nil && added%10 == 0 {
					onProgress(Progress{Chat: c.Title, Added: added, Seen: seen})
				}
			}
			return nil
		})
		if err != nil && ctx.Err() == nil {
			logFn(fmt.Sprintf("Sync error (%s): %v", c.Title, err))
			continue
		}
		chatKey := c.Key
		now := time.Now().UnixMilli()
		updateFn := func(mt *index.Meta) {
			if mt.Sync == nil || mt.Sync.Chats == nil {
				return
			}
			if cur := mt.Sync.Chats[chatKey]; cur != nil {
				if maxID > cur.LastID {
					cur.LastID = maxID
				}
				cur.Synced = now
			}
		}
		if added > 0 {
			idx.UpdateMeta(updateFn)
		} else {
			idx.UpdateMetaQuiet(updateFn)
		}
		logFn(fmt.Sprintf("Sync: %s -> %d new file(s).", c.Title, added))
	}
	return total, nil
}

func refPrefix(ref *config.ChatRef) string {
	switch ref.Type {
	case "self":
		return "self"
	case "channel":
		return "c" + ref.ID
	case "chat":
		return "g" + ref.ID
	default:
		return "u" + ref.ID
	}
}

var categoryOrder = []string{"Photos", "Videos", "Music", "Documents", "Programs", "Archives", "Other"}

const forwardBatchSize = 20

// SortSavedToChannels forwards Saved Messages files (part.Chat.Type == "self")
// into per-category private channels (/<Category>) using Telegram server-side
// forwarding (zero re-upload, originals stay in Saved Messages). Already-forwarded
// message IDs are recorded in Meta.Sync.SavedSorted so subsequent runs are idempotent.
func SortSavedToChannels(
	ctx context.Context,
	b storage.Backend,
	idx *index.Store,
	channelFor func(context.Context, string) (*config.ChatRef, error),
	logFn func(string),
) (int, error) {
	if logFn == nil {
		logFn = func(string) {}
	}
	if channelFor == nil {
		return 0, nil
	}
	meta := idx.Meta()
	sorted := map[string]int{}
	if meta.Sync != nil {
		for k, v := range meta.Sync.SavedSorted {
			sorted[k] = v
		}
	}
	knownCats := map[string]bool{}
	for _, c := range categoryOrder {
		knownCats[c] = true
	}

	type pendingItem struct {
		node index.Node
		part index.PartRef
		cat  string
	}
	byCat := map[string][]pendingItem{}
	for _, n := range idx.WalkFiles(storage.TelegramRootFolder) {
		if len(n.Parts) != 1 {
			continue
		}
		pt := n.Parts[0]
		if pt.Chat == nil || pt.Chat.Type != "self" || pt.MsgID <= 0 {
			continue
		}
		key := strconv.Itoa(pt.MsgID)
		if _, done := sorted[key]; done {
			continue
		}
		cat := path.Base(path.Dir(n.Path))
		if !knownCats[cat] {
			cat = storage.ClassifyMedia(path.Base(n.Path), "")
		}
		byCat[cat] = append(byCat[cat], pendingItem{node: n, part: pt, cat: cat})
	}

	selfRef := &config.ChatRef{Type: "self"}
	usedTags := idx.UsedTags()
	forwardedTotal := 0
	batchCount := 0

	for _, cat := range categoryOrder {
		items := byCat[cat]
		if len(items) == 0 {
			continue
		}
		if ctx.Err() != nil {
			return forwardedTotal, ctx.Err()
		}
		top := "/" + cat
		_, _ = idx.MkdirAll(top)
		// folders.Manager.ChannelFor ignores bare top-level folder paths (expects a child path inside the folder).
		chRef, err := channelFor(ctx, top+"/_")
		if err != nil {
			fmtErr := storage.FormatError(err)
			logFn(fmt.Sprintf("Sort saved (%s channel): %v", cat, fmtErr))
			if strings.Contains(fmtErr.Error(), "FLOOD_WAIT") {
				return forwardedTotal, nil
			}
			continue
		}
		if chRef == nil {
			logFn(fmt.Sprintf("Sort saved (%s): skipped — folder channel could not be resolved.", cat))
			continue
		}
		prefix := refPrefix(chRef)

		for start := 0; start < len(items); start += forwardBatchSize {
			if ctx.Err() != nil {
				return forwardedTotal, ctx.Err()
			}
			if batchCount > 0 {
				select {
				case <-time.After(time.Second):
				case <-ctx.Done():
					return forwardedTotal, ctx.Err()
				}
			}
			end := start + forwardBatchSize
			if end > len(items) {
				end = len(items)
			}
			batch := items[start:end]
			ids := make([]int, len(batch))
			for i, it := range batch {
				ids[i] = it.part.MsgID
			}
			dstIDs, ferr := b.ForwardMessages(ctx, selfRef, ids, chRef)
			batchCount++
			if ferr != nil {
				fmtErr := storage.FormatError(ferr)
				logFn(fmt.Sprintf("Sort saved (%s forward): %v", cat, fmtErr))
				if strings.Contains(fmtErr.Error(), "FLOOD_WAIT") {
					return forwardedTotal, nil
				}
				break
			}
			record := make(map[string]int, len(batch))
			for i, it := range batch {
				dstID := -1
				if i < len(dstIDs) && dstIDs[i] > 0 {
					dstID = dstIDs[i]
				}
				record[strconv.Itoa(it.part.MsgID)] = dstID
				sorted[strconv.Itoa(it.part.MsgID)] = dstID
				if dstID > 0 {
					tag := fmt.Sprintf("%s:%d", prefix, dstID)
					if _, exists := usedTags[tag]; !exists {
						p := idx.FreePath(top + "/" + path.Base(it.node.Path))
						pt := index.PartRef{
							MsgID: dstID,
							Size:  it.part.Size,
							Chat:  &config.ChatRef{Type: chRef.Type, ID: chRef.ID, Hash: chRef.Hash},
							Owner: false,
							Thumb: it.part.Thumb,
						}
						if _, err := idx.PutFile(p, it.node.Size, []index.PartRef{pt}, it.node.MTime); err == nil {
							usedTags[tag] = struct{}{}
						}
					}
				}
				forwardedTotal++
			}
			idx.UpdateMeta(func(m *index.Meta) {
				if m.Sync == nil {
					m.Sync = &index.SyncMeta{}
				}
				if m.Sync.SavedSorted == nil {
					m.Sync.SavedSorted = map[string]int{}
				}
				for k, v := range record {
					m.Sync.SavedSorted[k] = v
				}
			})
		}
		logFn(fmt.Sprintf("Sorted Saved Messages -> channel %q (%d item(s)).", cat, len(items)))
	}
	return forwardedTotal, nil
}
