package folders

import (
	"context"
	"testing"
	"time"

	"cloudvault/internal/config"
	"cloudvault/internal/index"
	"cloudvault/internal/storage"
)

type fakeFolderBackend struct {
	messages []storage.ScannedMessage
}

func (f *fakeFolderBackend) NewUpload(storage.UploadRequest) storage.UploadStream { return nil }
func (f *fakeFolderBackend) ReadRange(context.Context, index.PartRef, int64, int64, func([]byte) error) error {
	return nil
}
func (f *fakeFolderBackend) DeleteMessages(context.Context, []int, *config.ChatRef) error { return nil }
func (f *fakeFolderBackend) CreateChannel(context.Context, string) (*config.ChatRef, error) {
	return &config.ChatRef{Type: "channel", ID: "77", Hash: "88"}, nil
}
func (f *fakeFolderBackend) RenameChannel(context.Context, *config.ChatRef, string) error { return nil }
func (f *fakeFolderBackend) ForwardMessages(context.Context, *config.ChatRef, []int, *config.ChatRef) ([]int, error) {
	return nil, nil
}
func (f *fakeFolderBackend) MessagesExist(context.Context, *config.ChatRef, []int) ([]bool, error) {
	return nil, nil
}
func (f *fakeFolderBackend) ChannelExists(context.Context, *config.ChatRef) bool { return true }
func (f *fakeFolderBackend) MyPrivateChannels(context.Context) ([]storage.DialogInfo, error) {
	return nil, nil
}
func (f *fakeFolderBackend) ScanChannel(_ context.Context, _ *config.ChatRef, _ int, fn func(storage.ScannedMessage) error) error {
	for _, m := range f.messages {
		if err := fn(m); err != nil {
			return err
		}
	}
	return nil
}
func (f *fakeFolderBackend) ListDialogs(context.Context) ([]storage.DialogInfo, error) { return nil, nil }
func (f *fakeFolderBackend) ScanMedia(context.Context, *config.ChatRef, int, func(storage.ScannedMessage) error) error {
	return nil
}
func (f *fakeFolderBackend) BackupIndex(context.Context, []byte, int64) (int, error) { return 0, nil }
func (f *fakeFolderBackend) FindLatestIndex(context.Context, int) (*storage.RemoteIndex, error) {
	return nil, nil
}
func (f *fakeFolderBackend) Prefetch([]index.Node) {}

func TestMultiPartCaptionBugFixAndDeleteProtection(t *testing.T) {
	idx := index.NewStore("")
	_, _ = idx.Mkdir("/Movies")
	ref := &config.ChatRef{Type: "channel", ID: "77", Hash: "88"}
	idx.UpdateMeta(func(m *index.Meta) {
		m.Folders = map[string]*index.FolderMeta{
			"/movies": {Path: "/Movies", Title: "Movies", Ref: ref, At: 100},
		}
	})
	old := time.Now().Add(-2 * time.Hour).Unix()
	fb := &fakeFolderBackend{
		messages: []storage.ScannedMessage{
			{MsgID: 1, Date: old, Caption: "📁 /Movies/big.mkv (part 1/3)", Info: &storage.MediaInfo{Name: "big.mkv.part001", Size: 100}},
			{MsgID: 2, Date: old, Caption: "📁 /Movies/big.mkv (parte 2/3)", Info: &storage.MediaInfo{Name: "big.mkv.part002", Size: 100}},
			{MsgID: 3, Date: old, Caption: "🔒 CloudVault (encrypted)", Info: &storage.MediaInfo{Name: "abcd.cvb", Size: 116}},
			{MsgID: 4, Date: old, Caption: "", Info: &storage.MediaInfo{Name: "phone_clip.mp4", Size: 500}},
		},
	}
	mgr := NewManager(idx, func() storage.Backend { return fb }, nil, nil)
	n, err := mgr.ImportNew(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("expected only phone_clip.mp4 to import (skipping EN/PT parts and encrypted), got %d", n)
	}
	if idx.Get("/Movies/phone_clip.mp4") == nil {
		t.Fatal("expected phone_clip.mp4 in /Movies")
	}
	// Whole-folder deletion must return true (preserve Telegram channel).
	if !mgr.BeforeDelete("/Movies") {
		t.Fatal("expected BeforeDelete(/Movies) to preserve channel")
	}
	if !idx.Meta().Folders["/movies"].Off {
		t.Fatal("expected folder to be marked Off (detached)")
	}
}
