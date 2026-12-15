package archive

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"lite-preview/internal/security"
)

func TestVFSBuildTreeAndStreamEntry(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "sample.zip")

	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("docs/hello.txt")
	_, _ = w.Write([]byte("hello from zip"))
	w2, _ := zw.Create("docs/sub/code.go")
	_, _ = w2.Write([]byte("package main"))
	_ = zw.Close()
	_ = f.Close()

	vfs := NewVFS(Limits{MaxEntries: 100, MaxEntryBytes: 1024 * 1024, MaxTotalBytes: 10 * 1024 * 1024})

	tree, err := vfs.BuildTree(context.Background(), zipPath)
	if err != nil {
		t.Fatalf("BuildTree failed: %v", err)
	}
	if len(tree) != 1 || tree[0].Name != "docs" || !tree[0].IsDir {
		t.Fatalf("unexpected root tree: %+v", tree)
	}

	// Stream single entry
	var gotName, gotContent string
	err = vfs.StreamEntry(context.Background(), zipPath, "docs/hello.txt", func(filename string, r io.Reader) error {
		gotName = filename
		b, err := io.ReadAll(r)
		gotContent = string(b)
		return err
	})
	if err != nil {
		t.Fatalf("StreamEntry failed: %v", err)
	}
	if gotName != "hello.txt" || gotContent != "hello from zip" {
		t.Fatalf("unexpected entry: name=%q content=%q", gotName, gotContent)
	}

	// ZipSlip rejection
	err = vfs.StreamEntry(context.Background(), zipPath, "../../etc/passwd", func(filename string, r io.Reader) error {
		return nil
	})
	if !errors.Is(err, security.ErrUnsafePath) {
		t.Fatalf("expected ErrUnsafePath, got %v", err)
	}
}
