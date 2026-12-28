package syncer

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/gotd/td/tgerr"

	"cloudvault/internal/config"
	"cloudvault/internal/index"
	"cloudvault/internal/storage"
)

type fakeForwardBackend struct {
	storage.Backend
	nextMsgID int
	calls     [][]int
	failErr   error
}

func (f *fakeForwardBackend) ForwardMessages(_ context.Context, _ *config.ChatRef, ids []int, _ *config.ChatRef) ([]int, error) {
	if f.failErr != nil {
		return nil, f.failErr
	}
	cp := append([]int(nil), ids...)
	f.calls = append(f.calls, cp)
	out := make([]int, len(ids))
	for i := range ids {
		f.nextMsgID++
		out[i] = f.nextMsgID
	}
	return out, nil
}

func TestSortSavedToChannelsIdempotent(t *testing.T) {
	idx := index.NewStore("")
	_, _ = idx.MkdirAll("/Telegram/Saved Messages/Music")
	_, _ = idx.PutFile("/Telegram/Saved Messages/Music/song.mp3", 100, []index.PartRef{
		{MsgID: 11, Size: 100, Chat: &config.ChatRef{Type: "self"}},
	}, 1000)
	_, _ = idx.MkdirAll("/Telegram/Saved Messages/Photos")
	_, _ = idx.PutFile("/Telegram/Saved Messages/Photos/pic.jpg", 200, []index.PartRef{
		{MsgID: 12, Size: 200, Chat: &config.ChatRef{Type: "self"}},
	}, 2000)
	// Non-self file must be ignored.
	_, _ = idx.MkdirAll("/Telegram/OtherChat/Videos")
	_, _ = idx.PutFile("/Telegram/OtherChat/Videos/clip.mp4", 300, []index.PartRef{
		{MsgID: 99, Size: 300, Chat: &config.ChatRef{Type: "channel", ID: "555", Hash: "1"}},
	}, 3000)

	created := map[string]*config.ChatRef{}
	chFor := func(_ context.Context, p string) (*config.ChatRef, error) {
		top := index.ParentOf(p)
		if top == "/" || index.Norm(p) == top {
			return nil, nil // matches real folders.Manager.ChannelFor contract
		}
		if r, ok := created[top]; ok {
			return r, nil
		}
		r := &config.ChatRef{Type: "channel", ID: fmt.Sprintf("%d", 1000+len(created)), Hash: "7"}
		created[top] = r
		return r, nil
	}

	back := &fakeForwardBackend{nextMsgID: 500}
	n, err := SortSavedToChannels(context.Background(), back, idx, chFor, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("expected 2 forwarded files, got %d", n)
	}
	if len(created) != 2 || created["/Photos"] == nil || created["/Music"] == nil {
		t.Fatalf("expected only /Photos and /Music channels created, got %+v", created)
	}
	if idx.Get("/Photos/pic.jpg") == nil || idx.Get("/Music/song.mp3") == nil {
		t.Fatal("expected forwarded files linked under /Photos and /Music")
	}

	// Second run must be a no-op (no duplicate forwards or channels).
	n2, err := SortSavedToChannels(context.Background(), back, idx, chFor, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n2 != 0 || len(back.calls) != 2 {
		t.Fatalf("expected idempotent 2nd run: n2=%d calls=%d", n2, len(back.calls))
	}
}

func TestSortSavedToChannelsHandlesLongFloodWait(t *testing.T) {
	idx := index.NewStore("")
	_, _ = idx.MkdirAll("/Telegram/Saved Messages/Music")
	_, _ = idx.PutFile("/Telegram/Saved Messages/Music/a.mp3", 10, []index.PartRef{
		{MsgID: 21, Size: 10, Chat: &config.ChatRef{Type: "self"}},
	}, 1000)

	back := &fakeForwardBackend{failErr: tgerr.New(420, "FLOOD_WAIT_120")}
	chFor := func(_ context.Context, _ string) (*config.ChatRef, error) {
		return &config.ChatRef{Type: "channel", ID: "1001", Hash: "7"}, nil
	}
	var logs []string
	n, err := SortSavedToChannels(context.Background(), back, idx, chFor, func(s string) { logs = append(logs, s) })
	if err == nil || !strings.Contains(err.Error(), "FLOOD_WAIT") || !strings.Contains(err.Error(), "Music forward") {
		t.Fatalf("expected contextual FLOOD_WAIT error on long FLOOD_WAIT, got %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0 forwarded on FLOOD_WAIT, got %d", n)
	}
	if idx.Meta().Sync != nil && len(idx.Meta().Sync.SavedSorted) != 0 {
		t.Fatal("FLOOD_WAIT item must not be marked as forwarded")
	}
	if len(logs) != 0 {
		t.Fatalf("expected no duplicate log when returning FLOOD_WAIT error, got %v", logs)
	}
}

type failOnceForwardBackend struct {
	fakeForwardBackend
	failed bool
}

func (f *failOnceForwardBackend) ForwardMessages(ctx context.Context, from *config.ChatRef, ids []int, to *config.ChatRef) ([]int, error) {
	if !f.failed {
		f.failed = true
		return nil, tgerr.New(420, "FLOOD_WAIT_0")
	}
	return f.fakeForwardBackend.ForwardMessages(ctx, from, ids, to)
}

func TestSortSavedToChannelsRetriesShortFloodWait(t *testing.T) {
	idx := index.NewStore("")
	_, _ = idx.MkdirAll("/Telegram/Saved Messages/Music")
	_, _ = idx.PutFile("/Telegram/Saved Messages/Music/b.mp3", 10, []index.PartRef{
		{MsgID: 22, Size: 10, Chat: &config.ChatRef{Type: "self"}},
	}, 1000)

	back := &failOnceForwardBackend{fakeForwardBackend: fakeForwardBackend{nextMsgID: 700}}
	chFor := func(_ context.Context, _ string) (*config.ChatRef, error) {
		return &config.ChatRef{Type: "channel", ID: "1001", Hash: "7"}, nil
	}
	n, err := SortSavedToChannels(context.Background(), back, idx, chFor, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || idx.Get("/Music/b.mp3") == nil {
		t.Fatalf("expected retry to succeed and link /Music/b.mp3, got n=%d", n)
	}
}
