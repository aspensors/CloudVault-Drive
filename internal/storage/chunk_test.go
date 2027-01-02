package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"cloudvault/internal/cache"
	"cloudvault/internal/config"
	"cloudvault/internal/crypto"
	"cloudvault/internal/index"
)

func TestAlignedChunkLimit(t *testing.T) {
	cases := []struct {
		offset, rem int64
		want        int
	}{
		{0, readChunkSize, readChunkSize},
		{512 * 1024, 512 * 1024, 512 * 1024},
		{384 * 1024, 640 * 1024, 128 * 1024},
		{4096, 1000, 4096},
		{123, 4096, 0},
		{0, 0, 0},
	}
	for _, tc := range cases {
		if got := alignedChunkLimit(tc.offset, tc.rem); got != tc.want {
			t.Fatalf("alignedChunkLimit(%d, %d) = %d, want %d", tc.offset, tc.rem, got, tc.want)
		}
	}
}

func TestIsCompleteChunk(t *testing.T) {
	if !isCompleteChunk(0, readChunkSize, 5*readChunkSize) {
		t.Fatal("full 1 MiB chunk must be complete")
	}
	if isCompleteChunk(0, 512*1024, 5*readChunkSize) {
		t.Fatal("short mid-file chunk must NOT be treated as complete")
	}
	if !isCompleteChunk(0, 75278, 75278) {
		t.Fatal("short tail chunk reaching wireSize must be complete")
	}
	if !isCompleteChunk(readChunkSize, 20000, readChunkSize+20000) {
		t.Fatal("final offset chunk reaching wireSize must be complete")
	}
}

func TestReadRawRangeShortReadAndExactEOF(t *testing.T) {
	// Case 1: PhotoSizeProgressive inflated size (150000) vs real unaligned JPEG bytes (148200).
	actual := bytes.Repeat([]byte{0xAB}, 148200)
	part := index.PartRef{MsgID: 101, Size: 150000, Thumb: "y"}
	var got []byte
	err := readRawRangeWith(context.Background(), part, 0, part.Size-1,
		func(_ context.Context, _ index.PartRef, off int64) ([]byte, error) {
			if off == 0 {
				return actual, nil
			}
			return nil, nil
		},
		func(chunk []byte) error {
			got = append(got, chunk...)
			return nil
		},
	)
	var sre *ShortReadError
	if !errors.As(err, &sre) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected ShortReadError wrapping io.ErrUnexpectedEOF, got %v", err)
	}
	if !sre.EOF || sre.ConfirmedSize != 148200 || sre.Got != 148200 || sre.Expected != 150000 {
		t.Fatalf("unexpected ShortReadError details: %+v", sre)
	}
	if len(got) != 148200 {
		t.Fatalf("expected 148200 bytes delivered, got %d", len(got))
	}

	// Case 2: exact 1 MiB chunk followed by 0-byte EOF at offset 1 MiB.
	part2 := index.PartRef{MsgID: 102, Size: readChunkSize + 5000, Thumb: "w"}
	err2 := readRawRangeWith(context.Background(), part2, 0, part2.Size-1,
		func(_ context.Context, _ index.PartRef, off int64) ([]byte, error) {
			if off == 0 {
				return make([]byte, readChunkSize), nil
			}
			return nil, nil
		},
		func([]byte) error { return nil },
	)
	var sre2 *ShortReadError
	if !errors.As(err2, &sre2) || !sre2.EOF || sre2.ConfirmedSize != readChunkSize {
		t.Fatalf("expected exact-boundary ConfirmedSize=%d, got err=%v sre=%+v", readChunkSize, err2, sre2)
	}

	// Case 3: start past EOF at offset 1 MiB without observing chunk 0 leaves ConfirmedSize=0.
	err3 := readRawRangeWith(context.Background(), part2, readChunkSize, part2.Size-1,
		func(_ context.Context, _ index.PartRef, _ int64) ([]byte, error) {
			return nil, nil
		},
		func([]byte) error { return nil },
	)
	var sre3 *ShortReadError
	if !errors.As(err3, &sre3) || sre3.ConfirmedSize != 0 {
		t.Fatalf("expected ConfirmedSize=0 when chunk 0 was not observed, got err=%v sre=%+v", err3, sre3)
	}

	// Case 4: complete range matching actual size returns nil.
	part3 := index.PartRef{MsgID: 103, Size: 148200, Thumb: "y"}
	if okErr := readRawRangeWith(context.Background(), part3, 0, part3.Size-1,
		func(_ context.Context, _ index.PartRef, _ int64) ([]byte, error) { return actual, nil },
		func([]byte) error { return nil },
	); okErr != nil {
		t.Fatalf("expected nil for exact range, got %v", okErr)
	}
}

func TestLargestPhotoSizeProgressive(t *testing.T) {
	ph := &tg.Photo{
		Sizes: []tg.PhotoSizeClass{
			&tg.PhotoSize{Type: "m", Size: 12000},
			&tg.PhotoSizeProgressive{Type: "y", Sizes: []int{5000, 148200, 42000}},
		},
	}
	typ, sz := largestPhotoSize(ph)
	if typ != "y" || sz != 148200 {
		t.Fatalf("expected (y, 148200), got (%q, %d)", typ, sz)
	}
}

type stubInvoker struct{ id int }

func (stubInvoker) Invoke(context.Context, bin.Encoder, bin.Decoder) error { return nil }

func TestDCInvokerSingleFlightAndCallerCancel(t *testing.T) {
	var logs []string
	var logMu sync.Mutex
	tc := NewTelegramClient(1, "0123456789abcdef0123456789abcdef", "", nil, func(s string) {
		logMu.Lock()
		logs = append(logs, s)
		logMu.Unlock()
	})
	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	tc.runCtx = runCtx

	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	tc.dcCreateFn = func(ctx context.Context, dcID int) (tg.Invoker, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-release:
			return stubInvoker{}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	ctxA, cancelA := context.WithCancel(context.Background())
	errChA := make(chan error, 1)
	go func() {
		_, err := tc.dcInvoker(ctxA, 4)
		errChA <- err
	}()

	<-started

	// dcMu must NOT be held while client.DC is blocked on the network.
	locked := make(chan struct{})
	go func() {
		tc.dcMu.Lock()
		tc.dcMu.Unlock()
		close(locked)
	}()
	select {
	case <-locked:
	case <-time.After(time.Second):
		t.Fatal("dcMu was held during dcCreateFn network call")
	}

	// Second concurrent caller must share the same single-flight dial.
	errChB := make(chan error, 1)
	go func() {
		_, err := tc.dcInvoker(context.Background(), 4)
		errChB <- err
	}()
	time.Sleep(20 * time.Millisecond)

	// Cancelling caller A must return immediately WITHOUT cancelling caller B's DC connect.
	cancelA()
	select {
	case err := <-errChA:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected caller A context.Canceled, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("caller A did not abort promptly after cancel")
	}

	close(release)
	select {
	case err := <-errChB:
		if err != nil {
			t.Fatalf("expected caller B to succeed, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("caller B did not finish")
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 dcCreateFn call (single-flight), got %d", got)
	}

	// Errors must be logged and must NOT leave a broken entry cached.
	tc.dcCreateFn = func(context.Context, int) (tg.Invoker, error) {
		return nil, errors.New("boom dc5")
	}
	if _, err := tc.dcInvoker(context.Background(), 5); err == nil {
		t.Fatal("expected error for dc5")
	}
	tc.dcMu.Lock()
	_, cached := tc.dcClients[5]
	tc.dcMu.Unlock()
	if cached {
		t.Fatal("failed DC invoker must not be cached")
	}
	logMu.Lock()
	logged := len(logs) > 0
	logMu.Unlock()
	if !logged {
		t.Fatal("expected DC connect error to be logged")
	}

	// Eviction removes only the matching broken invoker.
	good := stubInvoker{id: 1}
	other := stubInvoker{id: 2}
	tc.dcMu.Lock()
	tc.dcClients[4] = good
	tc.dcMu.Unlock()
	tc.evictDCInvoker(4, other)
	tc.dcMu.Lock()
	if tc.dcClients[4] == nil {
		tc.dcMu.Unlock()
		t.Fatal("evictDCInvoker must not remove a different invoker instance")
	}
	tc.dcMu.Unlock()
	tc.evictDCInvoker(4, good)
	tc.dcMu.Lock()
	if _, ok := tc.dcClients[4]; ok {
		tc.dcMu.Unlock()
		t.Fatal("evictDCInvoker should remove matching invoker")
	}
	tc.dcMu.Unlock()
}

func TestFetchChunkSingleFlight(t *testing.T) {
	part := index.PartRef{Chat: &config.ChatRef{Type: "channel", ID: "1"}, MsgID: 42, Size: 50000, Thumb: "w"}
	tc := NewTelegramClient(1, "0123456789abcdef0123456789abcdef", "", nil, nil)

	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	want := []byte{0xFF, 0xD8, 0x01, 0x02, 0xFF, 0xD9}
	tc.chunkFetchFn = func(ctx context.Context, _ index.PartRef, _ int64, _ bool) ([]byte, error) {
		n := calls.Add(1)
		if n == 1 {
			close(started)
		}
		select {
		case <-release:
			return want, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		b, err := tc.fetchCachedChunkMode(context.Background(), part, 0, true)
		if err == nil && !bytes.Equal(b, want) {
			err = errors.New("unexpected prefetch bytes")
		}
		errs <- err
	}()
	<-started
	go func() {
		defer wg.Done()
		b, err := tc.fetchCachedChunkMode(context.Background(), part, 0, false)
		if err == nil && !bytes.Equal(b, want) {
			err = errors.New("unexpected foreground bytes")
		}
		errs <- err
	}()
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 shared fetch between prefetch and foreground, got %d", got)
	}

	// Leader cancellation must let a live waiter retry once as the new leader.
	calls.Store(0)
	started2 := make(chan struct{})
	tc.chunkFetchFn = func(ctx context.Context, _ index.PartRef, _ int64, _ bool) ([]byte, error) {
		n := calls.Add(1)
		if n == 1 {
			close(started2)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return want, nil
	}
	ctxLeader, cancelLeader := context.WithCancel(context.Background())
	leaderErr := make(chan error, 1)
	go func() {
		_, err := tc.fetchCachedChunkMode(ctxLeader, part, 0, true)
		leaderErr <- err
	}()
	<-started2
	waiterRes := make(chan []byte, 1)
	waiterErr := make(chan error, 1)
	go func() {
		b, err := tc.fetchCachedChunkMode(context.Background(), part, 0, false)
		waiterRes <- b
		waiterErr <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancelLeader()
	if err := <-leaderErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected leader context.Canceled, got %v", err)
	}
	if err := <-waiterErr; err != nil {
		t.Fatalf("expected waiter retry to succeed, got %v", err)
	}
	if got := <-waiterRes; !bytes.Equal(got, want) {
		t.Fatalf("unexpected waiter bytes: %x", got)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected 2 calls (canceled leader + retried waiter), got %d", got)
	}
}

func TestFloodWaitFailFast(t *testing.T) {
	if floodWaitAction(6*time.Second, 0, false) {
		t.Fatal("foreground FLOOD_WAIT > 5s must fail fast")
	}
	if !floodWaitAction(5*time.Second, 0, false) {
		t.Fatal("foreground FLOOD_WAIT == 5s with 0 waited should sleep")
	}
	if floodWaitAction(4*time.Second, 12*time.Second, false) {
		t.Fatal("cumulative foreground FLOOD_WAIT > 15s must fail fast")
	}
	if floodWaitAction(6*time.Second, 0, true) {
		t.Fatal("prefetch FLOOD_WAIT > 5s must fail fast")
	}
	if floodWaitAction(4*time.Second, 12*time.Second, true) {
		t.Fatal("cumulative prefetch FLOOD_WAIT > 15s must fail fast")
	}
}

func TestIsCompleteJPEGAndPrefetchReconcile(t *testing.T) {
	valid := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0xFF, 0xD9}
	if !isCompleteJPEG(valid) {
		t.Fatal("expected valid JPEG to pass")
	}
	if isCompleteJPEG([]byte{0xFF, 0xD8, 0x00, 0x01}) {
		t.Fatal("truncated JPEG must fail")
	}
	if isCompleteJPEG([]byte{0x89, 0x50, 0xFF, 0xD9}) {
		t.Fatal("non-JPEG header must fail")
	}

	photo := index.PartRef{MsgID: 77, Size: 500000, Thumb: "w"}
	if !isConfirmedShortJPEG(photo, 0, valid, photo.Size) {
		t.Fatal("expected confirmed short JPEG to match")
	}
	if isConfirmedShortJPEG(photo, readChunkSize, valid, photo.Size) {
		t.Fatal("offset > 0 must not match short JPEG")
	}
	if isConfirmedShortJPEG(index.PartRef{MsgID: 78, Size: 500000}, 0, valid, 500000) {
		t.Fatal("non-photo document (empty Thumb) must not match")
	}
	enc := photo
	enc.Crypto = &crypto.PartCrypto{PlainSize: 500000}
	if isConfirmedShortJPEG(enc, 0, valid, 500000) {
		t.Fatal("encrypted part must not match")
	}

	dir := t.TempDir()
	pc := cache.NewPreviewCache(dir, 1024*1024)
	tc := NewTelegramClient(1, "0123456789abcdef0123456789abcdef", "", pc, nil)
	var reconciledSize int64
	var reconciledMsg int
	tc.SetOnPhotoSizeReconcile(func(p index.PartRef, sz int64) {
		reconciledMsg = p.MsgID
		reconciledSize = sz
	})
	tc.handlePrefetchResult(prefetchTask{part: photo, offset: 0}, valid)
	if reconciledMsg != 77 || reconciledSize != int64(len(valid)) {
		t.Fatalf("expected reconcile (77, %d), got (%d, %d)", len(valid), reconciledMsg, reconciledSize)
	}
	if got := pc.Get(tc.previewKey(photo), 0); !bytes.Equal(got, valid) {
		t.Fatalf("expected preview cache to store confirmed short JPEG, got %d bytes", len(got))
	}
}

func TestExtractForwardedIDsMatchesRandomID(t *testing.T) {
	rnd := []int64{1001, 1002, 1003}
	// Deliberately scrambled UpdateNewChannelMessage order; UpdateMessageID maps each RandomID to its true msgID.
	upd := &tg.Updates{
		Updates: []tg.UpdateClass{
			&tg.UpdateMessageID{ID: 30, RandomID: 1003},
			&tg.UpdateMessageID{ID: 10, RandomID: 1001},
			&tg.UpdateMessageID{ID: 20, RandomID: 1002},
			&tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 30}},
			&tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 20}},
			&tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 10}},
		},
	}
	got := extractForwardedIDs(upd, rnd)
	want := []int{10, 20, 30}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("extractForwardedIDs[%d] = %d, want %d (full=%v)", i, got[i], want[i], got)
		}
	}

	// Partial UpdateMessageID batch must NEVER fall back to scrambled positional matching.
	partial := &tg.Updates{
		Updates: []tg.UpdateClass{
			&tg.UpdateMessageID{ID: 30, RandomID: 1003},
			&tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 30}},
			&tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 20}},
			&tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 10}},
		},
	}
	gotPartial := extractForwardedIDs(partial, rnd)
	if gotPartial[0] != 0 || gotPartial[1] != 0 || gotPartial[2] != 30 {
		t.Fatalf("unexpected partial mapping: %v", gotPartial)
	}

	// Multi-item batch with zero UpdateMessageID entries must NOT use positional seq fallback.
	noMsgID := &tg.Updates{
		Updates: []tg.UpdateClass{
			&tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 30}},
			&tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 20}},
			&tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 10}},
		},
	}
	gotNone := extractForwardedIDs(noMsgID, rnd)
	if gotNone[0] != 0 || gotNone[1] != 0 || gotNone[2] != 0 {
		t.Fatalf("multi-item batch without UpdateMessageID must return zeros, got %v", gotNone)
	}
}
