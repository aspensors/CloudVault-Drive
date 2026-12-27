package storage

import "testing"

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
