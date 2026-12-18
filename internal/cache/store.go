package cache

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"lite-preview/internal/model"
)

var (
	ErrNotFound     = errors.New("cache entry not found")
	ErrFileTooLarge = errors.New("file exceeds maximum allowed size")
)

// Store manages local disk caching for raw files, converted PDFs, and metadata JSON.
type Store struct {
	baseDir      string
	rawDir       string
	convertedDir string
	metaDir      string
	ocrDir       string
	tmpDir       string
	idKey        []byte
	ttl          time.Duration
	maxBytes     int64
}

// NewStore creates and initializes the local cache directory hierarchy.
func NewStore(baseDir string, ttl time.Duration, maxBytes int64) (*Store, error) {
	s := &Store{
		baseDir:      baseDir,
		rawDir:       filepath.Join(baseDir, "raw"),
		convertedDir: filepath.Join(baseDir, "converted"),
		metaDir:      filepath.Join(baseDir, "meta"),
		ocrDir:       filepath.Join(baseDir, "ocr"),
		tmpDir:       filepath.Join(baseDir, "tmp"),
		ttl:          ttl,
		maxBytes:     maxBytes,
	}
	for _, dir := range []string{s.rawDir, s.convertedDir, s.metaDir, s.ocrDir, s.tmpDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create cache dir %s: %w", dir, err)
		}
	}
	key, err := loadOrCreateIDKey(filepath.Join(baseDir, ".id_key"))
	if err != nil {
		return nil, fmt.Errorf("init cache id key: %w", err)
	}
	s.idKey = key
	return s, nil
}

// SaveRawFromReader streams r to a temp file while hashing SHA-256 and enforcing maxBytes.
// It atomically renames the file to raw/{sha256}, deduplicating identical content.
func (s *Store) SaveRawFromReader(r io.Reader, maxBytes int64) (sha256Hex string, size int64, err error) {
	tmpName := randomHex(16)
	tmpPath := filepath.Join(s.tmpDir, tmpName)

	f, err := os.Create(tmpPath)
	if err != nil {
		return "", 0, fmt.Errorf("create temp file: %w", err)
	}

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	limited := io.LimitReader(r, maxBytes+1)
	tee := io.TeeReader(limited, hasher)

	written, copyErr := io.Copy(f, tee)
	closeErr := f.Close()
	if copyErr != nil {
		return "", 0, fmt.Errorf("stream to temp file: %w", copyErr)
	}
	if closeErr != nil {
		return "", 0, fmt.Errorf("close temp file: %w", closeErr)
	}
	if maxBytes > 0 && written > maxBytes {
		return "", 0, ErrFileTooLarge
	}

	sum := hex.EncodeToString(hasher.Sum(nil))
	dstPath := s.RawPath(sum)

	// Content deduplication: if already cached, touch it and discard temp file.
	if _, statErr := os.Stat(dstPath); statErr == nil {
		s.Touch(dstPath)
		return sum, written, nil
	}

	if err := os.Rename(tmpPath, dstPath); err != nil {
		// Handle concurrent writer race cleanly
		if _, statErr := os.Stat(dstPath); statErr == nil {
			s.Touch(dstPath)
			return sum, written, nil
		}
		return "", 0, fmt.Errorf("atomic rename raw file: %w", err)
	}
	cleanup = false
	return sum, written, nil
}

// WriteConvertedFromReader atomically persists a converted PDF stream to converted/{key}.pdf.
func (s *Store) WriteConvertedFromReader(key string, r io.Reader) (string, error) {
	dstPath := s.ConvertedPath(key)
	tmpPath := filepath.Join(s.tmpDir, "conv_"+randomHex(12)+".pdf")

	f, err := os.Create(tmpPath)
	if err != nil {
		return "", fmt.Errorf("create temp pdf: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("write temp pdf: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("close temp pdf: %w", err)
	}

	if err := os.Rename(tmpPath, dstPath); err != nil {
		return "", fmt.Errorf("atomic rename converted pdf: %w", err)
	}
	cleanup = false
	return dstPath, nil
}

// SaveMeta writes FileMeta atomically to meta/{id}.json.
func (s *Store) SaveMeta(meta *model.FileMeta) error {
	if !isSafeID(meta.ID) {
		return fmt.Errorf("invalid meta id: %q", meta.ID)
	}
	data, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("marshal meta: %w", err)
	}
	tmpPath := filepath.Join(s.tmpDir, "meta_"+randomHex(12)+".json")
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return fmt.Errorf("write temp meta: %w", err)
	}
	dstPath := s.MetaPath(meta.ID)
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("atomic rename meta: %w", err)
	}
	return nil
}

// GetMeta loads FileMeta by ID and touches it for LRU tracking.
func (s *Store) GetMeta(id string) (*model.FileMeta, error) {
	if !isSafeID(id) {
		return nil, ErrNotFound
	}
	metaPath := s.MetaPath(id)
	data, err := os.ReadFile(metaPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var meta model.FileMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("unmarshal meta: %w", err)
	}
	if !meta.ExpiresAt.IsZero() && time.Now().After(meta.ExpiresAt) {
		_ = os.Remove(metaPath)
		return nil, ErrNotFound
	}
	s.Touch(metaPath)
	return &meta, nil
}

// RawPath returns the on-disk path for a raw content hash.
func (s *Store) RawPath(sha256Hex string) string {
	return filepath.Join(s.rawDir, sha256Hex)
}

// ConvertedPath returns the on-disk path for a converted PDF key.
func (s *Store) ConvertedPath(key string) string {
	return filepath.Join(s.convertedDir, key+".pdf")
}

// MetaPath returns the on-disk path for a metadata ID.
func (s *Store) MetaPath(id string) string {
	return filepath.Join(s.metaDir, id+".json")
}

// OCRPath returns the on-disk path for a cached OCR JSON payload keyed by SHA-256.
func (s *Store) OCRPath(sha256Hex string) string {
	return filepath.Join(s.ocrDir, sha256Hex+".json")
}

// SaveOCRResult atomically writes serialized OCR page data for a file SHA-256.
func (s *Store) SaveOCRResult(sha256Hex string, data []byte) error {
	sha := strings.ToLower(strings.TrimSpace(sha256Hex))
	if !IsValidSHA256Hex(sha) {
		return fmt.Errorf("invalid sha256 for ocr cache: %q", sha256Hex)
	}
	tmpPath := filepath.Join(s.tmpDir, "ocr_"+randomHex(12)+".json")
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return fmt.Errorf("write temp ocr cache: %w", err)
	}
	dstPath := s.OCRPath(sha)
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("atomic rename ocr cache: %w", err)
	}
	return nil
}

// LoadOCRResult reads cached OCR page data for a file SHA-256 and touches it for LRU tracking.
func (s *Store) LoadOCRResult(sha256Hex string) ([]byte, error) {
	sha := strings.ToLower(strings.TrimSpace(sha256Hex))
	if !IsValidSHA256Hex(sha) {
		return nil, ErrNotFound
	}
	ocrPath := s.OCRPath(sha)
	data, err := os.ReadFile(ocrPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.Touch(ocrPath)
	return data, nil
}

// TmpDir returns the cache temporary directory for transient conversion files.
func (s *Store) TmpDir() string {
	return s.tmpDir
}

// Touch updates the access/modification time of a cached file for LRU tracking.
func (s *Store) Touch(p string) {
	now := time.Now()
	_ = os.Chtimes(p, now, now)
}

// GenerateID creates a URL-safe 16-char hex ID.
func GenerateID() string {
	return randomHex(8)
}

// DeriveID derives a deterministic, unguessable 24-char hex preview ID from
// content hash, sanitized filename, and watermark using the persisted store HMAC key.
func (s *Store) DeriveID(sha256Hex, filename, watermark string) string {
	mac := hmac.New(sha256.New, s.idKey)
	_, _ = fmt.Fprintf(mac, "%s\x00%d:%s\x00%d:%s",
		strings.ToLower(sha256Hex),
		len(filename), filename,
		len(watermark), watermark,
	)
	return hex.EncodeToString(mac.Sum(nil)[:12])
}

// HasRaw checks whether a non-expired raw file matching sha256Hex (and expectedSize when >= 0)
// is cached on disk, refreshing its LRU mtime on hit.
func (s *Store) HasRaw(sha256Hex string, expectedSize int64) (int64, bool) {
	sha := strings.ToLower(strings.TrimSpace(sha256Hex))
	if !IsValidSHA256Hex(sha) {
		return 0, false
	}
	rawPath := s.RawPath(sha)
	info, err := os.Stat(rawPath)
	if err != nil || info.IsDir() {
		return 0, false
	}
	if expectedSize >= 0 && info.Size() != expectedSize {
		return 0, false
	}
	if s.ttl > 0 && time.Since(info.ModTime()) > s.ttl {
		return 0, false
	}
	s.Touch(rawPath)
	return info.Size(), true
}

// IsValidSHA256Hex returns true if s is a 64-char lowercase hex SHA-256 digest.
func IsValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func loadOrCreateIDKey(keyPath string) ([]byte, error) {
	if raw, err := os.ReadFile(keyPath); err == nil {
		if decoded, decErr := hex.DecodeString(strings.TrimSpace(string(raw))); decErr == nil && len(decoded) >= 16 {
			return decoded, nil
		}
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	encoded := []byte(hex.EncodeToString(key))

	f, err := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			if raw, readErr := os.ReadFile(keyPath); readErr == nil {
				if decoded, decErr := hex.DecodeString(strings.TrimSpace(string(raw))); decErr == nil && len(decoded) >= 16 {
					return decoded, nil
				}
			}
			// Existing file was corrupted; overwrite atomically.
			tmp := keyPath + "." + randomHex(6)
			if writeErr := os.WriteFile(tmp, encoded, 0o600); writeErr != nil {
				return nil, writeErr
			}
			if renameErr := os.Rename(tmp, keyPath); renameErr != nil {
				_ = os.Remove(tmp)
				return nil, renameErr
			}
			return key, nil
		}
		return nil, err
	}
	_, writeErr := f.Write(encoded)
	closeErr := f.Close()
	if writeErr != nil {
		_ = os.Remove(keyPath)
		return nil, writeErr
	}
	if closeErr != nil {
		_ = os.Remove(keyPath)
		return nil, closeErr
	}
	return key, nil
}

// StartEvictor runs periodic TTL and LRU disk eviction until ctx is canceled.
func (s *Store) StartEvictor(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 10 * time.Minute
	}
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := s.EvictOnce(); err != nil {
					slog.Warn("cache eviction error", "err", err)
				}
			}
		}
	}()
}

type cachedFile struct {
	path    string
	size    int64
	modTime time.Time
}

// EvictOnce performs two-phase eviction:
//  1. Remove files older than TTL (and stale tmp files > 1h).
//  2. If total disk usage exceeds maxBytes, evict oldest ModTime files down to 80%.
func (s *Store) EvictOnce() error {
	now := time.Now()

	// Clean stale temp files older than 1 hour
	if entries, err := os.ReadDir(s.tmpDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			if now.Sub(info.ModTime()) > time.Hour {
				_ = os.Remove(filepath.Join(s.tmpDir, e.Name()))
			}
		}
	}

	var remaining []cachedFile
	var totalSize int64

	for _, dir := range []string{s.rawDir, s.convertedDir, s.metaDir, s.ocrDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			fullPath := filepath.Join(dir, e.Name())
			info, err := e.Info()
			if err != nil {
				continue
			}
			if s.ttl > 0 && now.Sub(info.ModTime()) > s.ttl {
				_ = os.Remove(fullPath)
				continue
			}
			remaining = append(remaining, cachedFile{
				path:    fullPath,
				size:    info.Size(),
				modTime: info.ModTime(),
			})
			totalSize += info.Size()
		}
	}

	if s.maxBytes <= 0 || totalSize <= s.maxBytes {
		return nil
	}

	target := int64(float64(s.maxBytes) * 0.8)
	sort.Slice(remaining, func(i, j int) bool {
		return remaining[i].modTime.Before(remaining[j].modTime)
	})

	for _, f := range remaining {
		if totalSize <= target {
			break
		}
		if err := os.Remove(f.path); err == nil {
			totalSize -= f.size
		}
	}
	return nil
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return hex.EncodeToString(b)
}

func isSafeID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return !strings.Contains(id, "..")
}
