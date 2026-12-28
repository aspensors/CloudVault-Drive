package cache

import (
	"bytes"
	"os"
	"sync"
	"testing"
)

func TestPreviewCacheConcurrentPut(t *testing.T) {
	dir := t.TempDir()
	c := NewPreviewCache(dir, 10*1024*1024)
	payload := bytes.Repeat([]byte("chunk"), 2048)

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Put("file-key", 0, payload)
		}()
	}
	wg.Wait()

	got := c.Get("file-key", 0)
	if !bytes.Equal(got, payload) {
		t.Fatalf("cached payload mismatch: got %d bytes, want %d", len(got), len(payload))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 cache file with no leftover temp files, got %d", len(entries))
	}
}
