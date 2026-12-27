package index

import (
	"testing"
)

func TestUpdateMetaQuietDoesNotBumpRevOrCallback(t *testing.T) {
	s := NewStore("")
	called := 0
	s.SetOnChange(func() { called++ })
	beforeRev := s.Rev()

	s.UpdateMetaQuiet(func(m *Meta) {
		m.Sync = &SyncMeta{Last: 12345}
	})
	if s.Rev() != beforeRev {
		t.Fatalf("UpdateMetaQuiet bumped rev: before=%d after=%d", beforeRev, s.Rev())
	}
	if called != 0 {
		t.Fatalf("UpdateMetaQuiet fired onChange %d times", called)
	}
	if s.Meta().Sync == nil || s.Meta().Sync.Last != 12345 {
		t.Fatalf("UpdateMetaQuiet did not apply mutation: %+v", s.Meta().Sync)
	}
}

func TestMergeMetaUnionsSavedSorted(t *testing.T) {
	local := Snapshot{Meta: Meta{Sync: &SyncMeta{SavedSorted: map[string]int{"10": 100, "11": -1}}}}
	remote := Snapshot{Meta: Meta{Sync: &SyncMeta{SavedSorted: map[string]int{"11": 201, "12": 202}}}}

	merged, _ := MergeSnapshots(nil, local, remote)
	got := merged.Meta.Sync.SavedSorted
	if got["10"] != 100 || got["11"] != 201 || got["12"] != 202 {
		t.Fatalf("unexpected merged SavedSorted: %+v", got)
	}
}
