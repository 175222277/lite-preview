package archive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mholt/archives"

	"lite-preview/internal/model"
	"lite-preview/internal/security"
)

var (
	ErrTooManyEntries = errors.New("archive exceeds maximum entry count")
	ErrEntryTooLarge  = errors.New("archive entry exceeds maximum uncompressed size")
	ErrTotalTooLarge  = errors.New("archive exceeds maximum total uncompressed size")
	ErrEntryNotFound  = errors.New("archive entry not found")
	ErrEntryIsDir     = errors.New("archive entry is a directory")
)

// Limits enforces anti-zip-bomb boundaries when traversing or extracting archives.
type Limits struct {
	MaxEntries    int
	MaxEntryBytes int64
	MaxTotalBytes int64
}

// VFS provides zero-disk-extraction archive tree browsing and single-entry streaming.
type VFS struct {
	limits Limits
}

// NewVFS creates a new archive VFS helper.
func NewVFS(limits Limits) *VFS {
	if limits.MaxEntries <= 0 {
		limits.MaxEntries = 2000
	}
	if limits.MaxEntryBytes <= 0 {
		limits.MaxEntryBytes = 50 * 1024 * 1024
	}
	if limits.MaxTotalBytes <= 0 {
		limits.MaxTotalBytes = 500 * 1024 * 1024
	}
	return &VFS{limits: limits}
}

// BuildTree opens the archive as a virtual io/fs.FS and builds a nested directory tree.
func (v *VFS) BuildTree(ctx context.Context, archivePath string) ([]*model.ArchiveNode, error) {
	fsys, err := archives.FileSystem(ctx, archivePath, nil)
	if err != nil {
		return nil, fmt.Errorf("open archive filesystem: %w", err)
	}

	root := &model.ArchiveNode{Name: "", Path: "", IsDir: true}
	dirMap := map[string]*model.ArchiveNode{"": root}

	var count int
	var totalBytes int64

	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == "." || p == "" {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		cleanPath, cleanErr := security.CleanArchiveEntryPath(p)
		if cleanErr != nil {
			// Skip unsafe entries silently rather than exposing traversal paths.
			return nil
		}

		count++
		if count > v.limits.MaxEntries {
			return ErrTooManyEntries
		}

		var size int64
		if !d.IsDir() {
			info, err := d.Info()
			if err == nil {
				size = info.Size()
				if size > v.limits.MaxEntryBytes {
					return fmt.Errorf("%w: %s (%d bytes)", ErrEntryTooLarge, cleanPath, size)
				}
				totalBytes += size
				if totalBytes > v.limits.MaxTotalBytes {
					return ErrTotalTooLarge
				}
			}
		}

		ensurePath(dirMap, cleanPath, d.IsDir(), size)
		return nil
	})
	if err != nil {
		return nil, err
	}

	sortTree(root)
	return root.Children, nil
}

// StreamEntry opens a single validated entry inside the archive and passes a bounded io.Reader to fn.
func (v *VFS) StreamEntry(
	ctx context.Context,
	archivePath string,
	entryPath string,
	fn func(filename string, r io.Reader) error,
) error {
	cleanPath, err := security.CleanArchiveEntryPath(entryPath)
	if err != nil {
		return err
	}

	fsys, err := archives.FileSystem(ctx, archivePath, nil)
	if err != nil {
		return fmt.Errorf("open archive filesystem: %w", err)
	}

	f, err := fsys.Open(cleanPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrEntryNotFound
		}
		return fmt.Errorf("open archive entry %s: %w", cleanPath, err)
	}
	defer f.Close()

	if info, err := f.Stat(); err == nil && info.IsDir() {
		return ErrEntryIsDir
	}

	// Enforce hard uncompressed byte cap even if archive headers lied about entry size.
	bounded := io.LimitReader(f, v.limits.MaxEntryBytes+1)
	filename := security.SanitizeFilename(path.Base(cleanPath))
	return fn(filename, bounded)
}

func ensurePath(dirMap map[string]*model.ArchiveNode, cleanPath string, isDir bool, size int64) {
	parts := strings.Split(cleanPath, "/")
	parentKey := ""
	for i, part := range parts {
		currKey := part
		if parentKey != "" {
			currKey = parentKey + "/" + part
		}
		isLast := i == len(parts)-1
		nodeIsDir := !isLast || isDir

		if existing, ok := dirMap[currKey]; ok {
			if isLast && !isDir {
				existing.Size = size
				existing.IsDir = false
				existing.Ext = strings.ToLower(filepath.Ext(part))
			}
			parentKey = currKey
			continue
		}

		node := &model.ArchiveNode{
			Name:  part,
			Path:  currKey,
			IsDir: nodeIsDir,
		}
		if !nodeIsDir {
			node.Size = size
			node.Ext = strings.ToLower(filepath.Ext(part))
		}
		parent := dirMap[parentKey]
		parent.Children = append(parent.Children, node)
		dirMap[currKey] = node
		parentKey = currKey
	}
}

func sortTree(node *model.ArchiveNode) {
	if len(node.Children) == 0 {
		return
	}
	sort.Slice(node.Children, func(i, j int) bool {
		a, b := node.Children[i], node.Children[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	for _, c := range node.Children {
		sortTree(c)
	}
}
