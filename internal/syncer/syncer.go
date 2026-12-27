package syncer

import (
	"context"
	"fmt"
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
		idx.UpdateMeta(func(mt *index.Meta) {
			if mt.Sync == nil || mt.Sync.Chats == nil {
				return
			}
			if cur := mt.Sync.Chats[chatKey]; cur != nil {
				if maxID > cur.LastID {
					cur.LastID = maxID
				}
				cur.Synced = now
			}
		})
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
