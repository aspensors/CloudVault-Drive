package index

import (
	"testing"

	"cloudvault/internal/config"
	"cloudvault/internal/crypto"
)

func TestReconcilePhotoPartSize(t *testing.T) {
	s := NewStore("")
	if _, err := s.Mkdir("/Photos"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mkdir("/Docs"); err != nil {
		t.Fatal(err)
	}
	chat := &config.ChatRef{Type: "channel", ID: "99", Hash: "123"}
	photo := PartRef{Chat: chat, MsgID: 501, Size: 548898, Thumb: "w"}
	if _, err := s.PutFile("/Photos/a.jpg", photo.Size, []PartRef{photo}, 1000); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutFile("/Photos/a-copy.jpg", photo.Size, []PartRef{photo}, 1000); err != nil {
		t.Fatal(err)
	}
	doc := PartRef{Chat: chat, MsgID: 502, Size: 548898}
	if _, err := s.PutFile("/Docs/b.bin", doc.Size, []PartRef{doc}, 1000); err != nil {
		t.Fatal(err)
	}
	enc := PartRef{Chat: chat, MsgID: 503, Size: 548898, Thumb: "w", Crypto: &crypto.PartCrypto{PlainSize: 548898}}
	if _, err := s.PutFile("/Photos/c.jpg", enc.Size, []PartRef{enc}, 1000); err != nil {
		t.Fatal(err)
	}

	// Larger or equal size must be ignored.
	if n := s.ReconcilePhotoPartSize(photo, 600000); n != 0 {
		t.Fatalf("expected 0 updates for larger size, got %d", n)
	}
	// Non-photo (empty Thumb) must be ignored.
	if n := s.ReconcilePhotoPartSize(doc, 1000); n != 0 {
		t.Fatalf("expected 0 updates for doc without Thumb, got %d", n)
	}
	// Encrypted photo must be ignored.
	if n := s.ReconcilePhotoPartSize(enc, 1000); n != 0 {
		t.Fatalf("expected 0 updates for encrypted photo, got %d", n)
	}
	// Confirmed smaller size reconciles both unencrypted references without deleting either.
	if n := s.ReconcilePhotoPartSize(photo, 64561); n != 2 {
		t.Fatalf("expected 2 updates for matching unencrypted photos, got %d", n)
	}
	for _, p := range []string{"/Photos/a.jpg", "/Photos/a-copy.jpg"} {
		nd := s.Get(p)
		if nd == nil || nd.Size != 64561 || nd.Parts[0].Size != 64561 {
			t.Fatalf("unexpected node after reconcile for %s: %+v", p, nd)
		}
	}
	if s.Get("/Docs/b.bin").Size != 548898 || s.Get("/Photos/c.jpg").Size != 548898 {
		t.Fatal("unrelated files must remain untouched")
	}
}
