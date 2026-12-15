package cache

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestStoreDedupAndSizeLimit(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, time.Hour, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}

	sum1, size1, err := store.SaveRawFromReader(strings.NewReader("hello litepreview"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	sum2, size2, err := store.SaveRawFromReader(strings.NewReader("hello litepreview"), 1024)
	if err != nil {
		t.Fatal(err)
	}
	if sum1 != sum2 || size1 != size2 {
		t.Fatalf("expected identical dedup hash/size, got %s vs %s", sum1, sum2)
	}

	// Exceed size limit
	_, _, err = store.SaveRawFromReader(bytes.NewReader(make([]byte, 200)), 100)
	if !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("expected ErrFileTooLarge, got %v", err)
	}
}

func TestStoreEvictionLRUAndTTL(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir, time.Hour, 100) // max 100 bytes
	if err != nil {
		t.Fatal(err)
	}

	sumOld, _, err := store.SaveRawFromReader(bytes.NewReader(bytes.Repeat([]byte("a"), 60)), 1024)
	if err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-30 * time.Minute)
	_ = os.Chtimes(store.RawPath(sumOld), oldTime, oldTime)

	sumNew, _, err := store.SaveRawFromReader(bytes.NewReader(bytes.Repeat([]byte("b"), 60)), 1024)
	if err != nil {
		t.Fatal(err)
	}

	// Total = 120 > 100 => LRU should evict sumOld down to <= 80 bytes
	if err := store.EvictOnce(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.RawPath(sumOld)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected oldest file to be evicted by LRU")
	}
	if _, err := os.Stat(store.RawPath(sumNew)); err != nil {
		t.Fatalf("expected newest file to remain: %v", err)
	}
}
