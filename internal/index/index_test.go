package index

import (
	"testing"

	"cloudvault/internal/config"
)

func TestStoreCRUDAndZeroReuploadRefcount(t *testing.T) {
	s := NewStore("")
	if _, err := s.Mkdir("/Docs"); err != nil {
		t.Fatal(err)
	}
	p1 := PartRef{MsgID: 101, Size: 500, Owner: true}
	if _, err := s.PutFile("/Docs/report.pdf", 500, []PartRef{p1}, 1000); err != nil {
		t.Fatal(err)
	}
	// Copy shares the exact same Telegram message tag
	if _, err := s.Copy("/Docs/report.pdf", "/Docs/report-copy.pdf", false); err != nil {
		t.Fatal(err)
	}
	if st := s.Stats(); st.Files != 2 || st.Dirs != 1 || st.Bytes != 1000 {
		t.Fatalf("unexpected stats: %+v", st)
	}
	// Remove original -> message tag MUST still be used by the copy
	removed, err := s.Remove("/Docs/report.pdf")
	if err != nil || len(removed) != 1 {
		t.Fatalf("remove failed: %v %+v", err, removed)
	}
	used := s.UsedTags()
	if _, ok := used[p1.Tag()]; !ok {
		t.Fatal("shared message tag should still be in UsedTags!")
	}
	// Move copy to renamed path (case-insensitive check)
	if _, err := s.Move("/docs/report-copy.pdf", "/Docs/final.pdf", false); err != nil {
		t.Fatal(err)
	}
	if s.Get("/Docs/final.pdf") == nil || s.Get("/Docs/report-copy.pdf") != nil {
		t.Fatal("move failed")
	}
	if s.Get("/DOCS/FINAL.PDF") == nil {
		t.Fatal("case-insensitive lookup failed")
	}
	// Cannot move folder into itself
	if _, err := s.Move("/Docs", "/Docs/sub", false); err == nil {
		t.Fatal("expected error moving dir into itself")
	}
}

func TestMergeSnapshotsThreeWay(t *testing.T) {
	base := &Snapshot{
		Rev: 1,
		Nodes: []Node{
			{Path: "/", Type: "dir"},
			{Path: "/a.txt", Type: "file", Size: 1, MTime: 100, Parts: []PartRef{{MsgID: 1, Size: 1}}},
			{Path: "/b.txt", Type: "file", Size: 2, MTime: 100, Parts: []PartRef{{MsgID: 2, Size: 2}}},
		},
		Meta: Meta{
			Folders: map[string]*FolderMeta{
				"/f": {Path: "/f", Title: "F", Ref: &config.ChatRef{Type: "channel", ID: "99"}, LastID: 10, At: 100},
			},
		},
	}
	local := Snapshot{
		Rev: 2,
		Nodes: []Node{
			{Path: "/", Type: "dir"},
			// local kept a.txt, deleted b.txt (tombstone), added c.txt
			{Path: "/a.txt", Type: "file", Size: 1, MTime: 100, Parts: []PartRef{{MsgID: 1, Size: 1}}},
			{Path: "/c.txt", Type: "file", Size: 3, MTime: 200, Parts: []PartRef{{MsgID: 3, Size: 3}}},
		},
		Meta: Meta{
			Tombstones: map[string]int64{"/b.txt": 250},
			Folders: map[string]*FolderMeta{
				"/f": {Path: "/f", Title: "F", Ref: &config.ChatRef{Type: "channel", ID: "99"}, LastID: 20, At: 150},
			},
		},
	}
	remote := Snapshot{
		Rev: 2,
		Nodes: []Node{
			{Path: "/", Type: "dir"},
			// remote edited a.txt, kept b.txt, added d.txt
			{Path: "/a.txt", Type: "file", Size: 10, MTime: 300, Parts: []PartRef{{MsgID: 10, Size: 10}}},
			{Path: "/b.txt", Type: "file", Size: 2, MTime: 100, Parts: []PartRef{{MsgID: 2, Size: 2}}},
			{Path: "/d.txt", Type: "file", Size: 4, MTime: 300, Parts: []PartRef{{MsgID: 4, Size: 4}}},
		},
		Meta: Meta{
			Folders: map[string]*FolderMeta{
				"/f-renamed": {Path: "/F-Renamed", Title: "F-Renamed", Ref: &config.ChatRef{Type: "channel", ID: "99"}, LastID: 15, At: 250},
			},
		},
	}
	merged, eq := MergeSnapshots(base, local, remote)
	if eq {
		t.Fatal("expected merged != remote")
	}
	ms := NewStore("")
	ms.FromSnapshot(merged)
	if n := ms.Get("/a.txt"); n == nil || n.Size != 10 {
		t.Fatalf("expected remote edit on /a.txt to win, got %+v", n)
	}
	if ms.Get("/b.txt") != nil {
		t.Fatal("expected local deletion of /b.txt to survive merge")
	}
	if ms.Get("/c.txt") == nil || ms.Get("/d.txt") == nil {
		t.Fatal("expected both /c.txt and /d.txt to be present")
	}
	f := merged.Meta.Folders["/f-renamed"]
	if f == nil || f.Title != "F-Renamed" || f.LastID != 20 {
		t.Fatalf("expected folder merge to keep newest title and max lastID, got %+v", merged.Meta.Folders)
	}
}
