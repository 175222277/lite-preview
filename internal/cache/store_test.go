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

func TestStoreDeriveIDPersistenceAndHasRaw(t *testing.T) {
	dir := t.TempDir()
	store1, err := NewStore(dir, time.Hour, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}

	sum, size, err := store1.SaveRawFromReader(strings.NewReader("deterministic cache payload"), 1024)
	if err != nil {
		t.Fatal(err)
	}

	id1 := store1.DeriveID(sum, "report.docx", "")
	id2 := store1.DeriveID(sum, "report.docx", "")
	if id1 != id2 {
		t.Fatalf("expected deterministic ID, got %s vs %s", id1, id2)
	}
	if id1 == sum[:len(id1)] {
		t.Fatalf("derived ID must be HMAC-protected, not a raw sha256 prefix")
	}
	if idOtherName := store1.DeriveID(sum, "renamed.docx", ""); idOtherName == id1 {
		t.Fatalf("expected different filename to produce distinct ID")
	}
	if idOtherWM := store1.DeriveID(sum, "report.docx", "CONFIDENTIAL"); idOtherWM == id1 {
		t.Fatalf("expected different watermark to produce distinct ID")
	}

	// Eviction must not remove the persisted .id_key
	if err := store1.EvictOnce(); err != nil {
		t.Fatal(err)
	}

	// Reopening store against same directory should produce identical IDs
	store2, err := NewStore(dir, time.Hour, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	if reopenedID := store2.DeriveID(sum, "report.docx", ""); reopenedID != id1 {
		t.Fatalf("expected persisted HMAC key across restarts: got %s want %s", reopenedID, id1)
	}

	// HasRaw validation
	if gotSize, ok := store2.HasRaw(sum, size); !ok || gotSize != size {
		t.Fatalf("expected HasRaw hit with size %d, got ok=%v size=%d", size, ok, gotSize)
	}
	if _, ok := store2.HasRaw(sum, size+1); ok {
		t.Fatalf("expected HasRaw miss on size mismatch")
	}
	if _, ok := store2.HasRaw("../evil", size); ok {
		t.Fatalf("expected HasRaw reject invalid sha256")
	}

	// Expired raw file should not hit HasRaw
	expired := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(store2.RawPath(sum), expired, expired)
	if _, ok := store2.HasRaw(sum, size); ok {
		t.Fatalf("expected HasRaw miss for expired raw file")
	}
}
