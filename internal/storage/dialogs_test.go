package storage

import (
	"testing"

	"github.com/gotd/td/tg"
)

func TestNextDialogOffset(t *testing.T) {
	// Channel dialog resolves date + InputPeerChannel.
	dlgs := []tg.DialogClass{
		&tg.Dialog{Peer: &tg.PeerChannel{ChannelID: 42}, TopMessage: 99},
	}
	chats := []tg.ChatClass{
		&tg.Channel{ID: 42, AccessHash: 777},
	}
	msgs := []tg.MessageClass{
		&tg.Message{ID: 99, Date: 1700000123},
	}
	date, id, peer, ok := nextDialogOffset(dlgs, nil, chats, msgs)
	if !ok || date != 1700000123 || id != 99 {
		t.Fatalf("unexpected channel offset: ok=%v date=%d id=%d", ok, date, id)
	}
	chPeer, okC := peer.(*tg.InputPeerChannel)
	if !okC || chPeer.ChannelID != 42 || chPeer.AccessHash != 777 {
		t.Fatalf("unexpected peer: %#v", peer)
	}

	// User dialog resolves InputPeerUser.
	userDlgs := []tg.DialogClass{
		&tg.Dialog{Peer: &tg.PeerUser{UserID: 7}, TopMessage: 15},
	}
	users := []tg.UserClass{
		&tg.User{ID: 7, AccessHash: 321},
	}
	userMsgs := []tg.MessageClass{
		&tg.MessageService{ID: 15, Date: 1700000555},
	}
	date, id, peer, ok = nextDialogOffset(userDlgs, users, nil, userMsgs)
	if !ok || date != 1700000555 || id != 15 {
		t.Fatalf("unexpected user offset: ok=%v date=%d id=%d", ok, date, id)
	}
	uPeer, okU := peer.(*tg.InputPeerUser)
	if !okU || uPeer.UserID != 7 || uPeer.AccessHash != 321 {
		t.Fatalf("unexpected user peer: %#v", peer)
	}

	// Missing date stops pagination safely (prevents FLOOD_WAIT loop).
	if _, _, _, ok := nextDialogOffset(dlgs, nil, chats, nil); ok {
		t.Fatal("expected ok=false when top message date is missing")
	}
	// Missing peer stops pagination safely.
	if _, _, _, ok := nextDialogOffset(dlgs, nil, nil, msgs); ok {
		t.Fatal("expected ok=false when peer is missing")
	}
	// Empty slice stops pagination safely.
	if _, _, _, ok := nextDialogOffset(nil, nil, nil, nil); ok {
		t.Fatal("expected ok=false for empty dialogs")
	}
}
