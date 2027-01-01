package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/gotd/td/tg"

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
