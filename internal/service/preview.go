package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"lite-preview/internal/archive"
	"lite-preview/internal/cache"
	"lite-preview/internal/config"
	"lite-preview/internal/detector"
	"lite-preview/internal/gotenberg"
	"lite-preview/internal/model"
	"lite-preview/internal/ocr"
	"lite-preview/internal/security"
)

var (
	ErrURLFetchDisabled = errors.New("remote URL fetch is disabled")
	ErrNotConvertible   = errors.New("file format does not support PDF conversion")
)

// ConvertRequest carries optional conversion parameters for Office/Visio/PSD -> PDF.
type ConvertRequest struct {
	SinglePage bool
	Password   string
	Watermark  string
}

// PreviewService orchestrates ingestion, detection, caching, singleflight conversion, and archives.
type PreviewService struct {
	cfg        *config.Config
	store      *cache.Store
	detector   *detector.Detector
	gotenberg  *gotenberg.Client
	archiveVFS *archive.VFS
	safeHTTP   *http.Client

	convertGroup singleflight.Group
	convertSem   chan struct{}

	ocrEngine *ocr.Engine
	ocrSem    chan struct{}
	ocrMu     sync.Mutex
	ocrJobs   map[string]*ocrJob
}

// NewPreviewService constructs the core preview orchestration service.
func NewPreviewService(
	cfg *config.Config,
	store *cache.Store,
	det *detector.Detector,
	got *gotenberg.Client,
	vfs *archive.VFS,
) *PreviewService {
	conc := cfg.ConvertConcurrency
	if conc <= 0 {
		conc = 2
	}
	ocrConc := cfg.OCRConcurrency
	if ocrConc <= 0 {
		ocrConc = 1
	}
	return &PreviewService{
		cfg:        cfg,
		store:      store,
		detector:   det,
		gotenberg:  got,
		archiveVFS: vfs,
		safeHTTP:   security.NewSafeHTTPClientWithPolicy(cfg.GotenbergTimeout, urlPolicyFromConfig(cfg)),
		convertSem: make(chan struct{}, conc),
		ocrEngine:  ocr.NewEngine(cfg.EnableOCR, cfg.OCRLangs, cfg.OCRDPI),
		ocrSem:     make(chan struct{}, ocrConc),
		ocrJobs:    make(map[string]*ocrJob),
	}
}

func urlPolicyFromConfig(cfg *config.Config) security.URLPolicy {
	return security.URLPolicy{
		AllowHosts:   cfg.URLAllowHosts,
		AllowPrivate: cfg.URLAllowPrivate,
	}
}

// IngestReader streams an uploaded file to disk, detects its real type, and persists metadata.
func (s *PreviewService) IngestReader(
	ctx context.Context,
	r io.Reader,
	filename string,
	watermark string,
) (*model.FileMeta, error) {
	shaHex, size, err := s.store.SaveRawFromReader(r, s.cfg.MaxUploadBytes())
	if err != nil {
		return nil, err
	}
	return s.UpsertMetaFromRaw(shaHex, size, filename, watermark)
}

// CheckCachedUpload checks whether raw content for sha256Hex + expectedSize is already cached.
// On hit, it refreshes LRU/TTL metadata and returns the deterministic preview session.
func (s *PreviewService) CheckCachedUpload(
	sha256Hex string,
	expectedSize int64,
	filename string,
	watermark string,
) (*model.FileMeta, bool, error) {
	if maxBytes := s.cfg.MaxUploadBytes(); maxBytes > 0 && expectedSize > maxBytes {
		return nil, false, cache.ErrFileTooLarge
	}
	shaHex := strings.ToLower(strings.TrimSpace(sha256Hex))
	actualSize, ok := s.store.HasRaw(shaHex, expectedSize)
	if !ok {
		return nil, false, nil
	}
	meta, err := s.UpsertMetaFromRaw(shaHex, actualSize, filename, watermark)
	if err != nil {
		return nil, false, err
	}
	return meta, true, nil
}

// UpsertMetaFromRaw detects file metadata from an already-cached raw file and persists it
// under a deterministic HMAC-derived preview ID so repeated uploads reuse browser/server caches.
func (s *PreviewService) UpsertMetaFromRaw(
	shaHex string,
	size int64,
	filename string,
	watermark string,
) (*model.FileMeta, error) {
	safeName := security.SanitizeFilename(filename)
	rawPath := s.store.RawPath(shaHex)
	detRes := s.detector.DetectFile(rawPath, safeName)

	wm := strings.TrimSpace(watermark)
	if wm == "" {
		wm = s.cfg.DefaultWatermark
	}

	now := time.Now().UTC()
	meta := &model.FileMeta{
		ID:            s.store.DeriveID(shaHex, safeName, wm),
		SHA256:        shaHex,
		Filename:      safeName,
		Size:          size,
		MIME:          detRes.MIME,
		Mode:          detRes.Mode,
		CanConvertPDF: detRes.CanConvertPDF,
		Watermark:     wm,
		Status:        "ready",
		CreatedAt:     now,
		ExpiresAt:     now.Add(s.cfg.CacheTTL),
	}

	if err := s.store.SaveMeta(meta); err != nil {
		return nil, err
	}
	return meta, nil
}

// IngestURL downloads a remote file using the SSRF-hardened HTTP client and caches it.
func (s *PreviewService) IngestURL(ctx context.Context, rawURL, watermark string) (*model.FileMeta, error) {
	if !s.cfg.EnableURLFetch {
		return nil, ErrURLFetchDisabled
	}
	u, err := security.ValidateURLWithPolicy(rawURL, urlPolicyFromConfig(s.cfg))
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "LitePreview/1.0")

	resp, err := s.safeHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch remote file: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("remote server returned HTTP %d", resp.StatusCode)
	}

	filename := extractFilenameFromResponse(resp, u.Path)
	return s.IngestReader(ctx, resp.Body, filename, watermark)
}

// GetMeta retrieves cached file metadata by ID.
func (s *PreviewService) GetMeta(id string) (*model.FileMeta, error) {
	return s.store.GetMeta(id)
}

// OpenRaw opens the raw cached file and updates its LRU timestamp.
func (s *PreviewService) OpenRaw(id string) (*os.File, *model.FileMeta, error) {
	meta, err := s.store.GetMeta(id)
	if err != nil {
		return nil, nil, err
	}
	rawPath := s.store.RawPath(meta.SHA256)
	f, err := os.Open(rawPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, cache.ErrNotFound
		}
		return nil, nil, err
	}
	s.store.Touch(rawPath)
	return f, meta, nil
}

// GetOrConvertPDF returns the path to a cached converted PDF, converting on demand via
// singleflight + bounded semaphore + Gotenberg 9 streaming client.
func (s *PreviewService) GetOrConvertPDF(
	ctx context.Context,
	id string,
	req ConvertRequest,
) (string, *model.FileMeta, error) {
	meta, err := s.store.GetMeta(id)
	if err != nil {
		return "", nil, err
	}
	if !meta.CanConvertPDF && meta.Mode != model.ModeOfficePDF && meta.Mode != model.ModeDocx && meta.Mode != model.ModeExcel && meta.Mode != model.ModePSD {
		return "", nil, ErrNotConvertible
	}

	wm := strings.TrimSpace(req.Watermark)
	if wm == "" {
		wm = meta.Watermark
	}

	optsHash := computeOptsHash(req.SinglePage, req.Password, wm)
	cacheKey := meta.SHA256 + "_" + optsHash
	convertedPath := s.store.ConvertedPath(cacheKey)

	// Fast path: already converted and cached on disk.
	if _, err := os.Stat(convertedPath); err == nil {
		s.store.Touch(convertedPath)
		return convertedPath, meta, nil
	}

	// Singleflight dedup across concurrent requests for the same content+options.
	v, err, _ := s.convertGroup.Do(cacheKey, func() (any, error) {
		// Re-check inside singleflight in case another caller just finished.
		if _, err := os.Stat(convertedPath); err == nil {
			s.store.Touch(convertedPath)
			return convertedPath, nil
		}

		// Acquire conversion semaphore respecting context cancellation.
		select {
		case s.convertSem <- struct{}{}:
			defer func() { <-s.convertSem }()
		case <-ctx.Done():
			return "", ctx.Err()
		}

		rawPath := s.store.RawPath(meta.SHA256)
		// Strip embedded audio/video and flatten large animated GIFs into a temporary copy
		// so LibreOffice does not OOM decoding multi-frame GIFs or unused MP4 payloads.
		srcPath, cleanupSlim, _ := gotenberg.SlimOOXMLForPreview(rawPath, meta.Filename, s.store.TmpDir(), 1280)
		defer cleanupSlim()

		convertWith := func(opts gotenberg.ConvertOptions) (string, error) {
			f, err := os.Open(srcPath)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return "", cache.ErrNotFound
				}
				return "", err
			}
			defer f.Close()

			var outPath string
			err = s.gotenberg.ConvertToPDF(ctx, f, opts, func(pdfStream io.Reader) error {
				var writeErr error
				outPath, writeErr = s.store.WriteConvertedFromReader(cacheKey, pdfStream)
				return writeErr
			})
			return outPath, err
		}

		baseOpts := gotenberg.ConvertOptions{
			Filename:   meta.Filename,
			SinglePage: req.SinglePage,
			Password:   req.Password,
			Watermark:  wm,
		}
		if meta.Size > 30*1024*1024 {
			baseOpts.DownscaleImagesTo = 1280
		}

		outPath, err := convertWith(baseOpts)
		if err != nil {
			if errors.Is(err, gotenberg.ErrTooManyRequests) {
				select {
				case <-time.After(800 * time.Millisecond):
					return convertWith(baseOpts)
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
			// On 422 (LIBREOFFICE_MAX_MEMORY kill), NEVER retry with identical params.
			// Retry ONCE with an aggressive low-memory downscale profile (800px / 75 DPI / Q65).
			if errors.Is(err, gotenberg.ErrMemoryLimitExceed) {
				slog.Warn("libreoffice hit memory limit, retrying once with low-memory profile",
					"filename", meta.Filename,
					"size", meta.Size,
				)
				lowMemOpts := baseOpts
				lowMemOpts.DownscaleImagesTo = 800
				lowMemOpts.MaxImageResolution = 75
				lowMemOpts.ImageQuality = 65
				select {
				case <-time.After(500 * time.Millisecond):
					return convertWith(lowMemOpts)
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
			return "", err
		}
		return outPath, nil
	})
	if err != nil {
		return "", meta, err
	}
	return v.(string), meta, nil
}

// PrewarmPDF starts an asynchronous, singleflight-deduplicated PDF conversion in the background
// for Office formats that default to PDF rendering (e.g. .doc/.ppt/.pptx), reducing time-to-first-page.
func (s *PreviewService) PrewarmPDF(id string, watermark string) {
	go func() {
		timeout := s.cfg.GotenbergTimeout
		if timeout <= 0 {
			timeout = 180 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		_, _, _ = s.GetOrConvertPDF(ctx, id, ConvertRequest{Watermark: watermark})
	}()
}

// GetArchiveTree returns the virtual directory tree of a cached archive without extracting it.
func (s *PreviewService) GetArchiveTree(ctx context.Context, id string) ([]*model.ArchiveNode, error) {
	meta, err := s.store.GetMeta(id)
	if err != nil {
		return nil, err
	}
	rawPath := s.store.RawPath(meta.SHA256)
	if _, err := os.Stat(rawPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, cache.ErrNotFound
		}
		return nil, err
	}
	s.store.Touch(rawPath)
	return s.archiveVFS.BuildTree(ctx, rawPath)
}

// ExtractArchiveEntry streams a single archive entry into the cache and returns its preview metadata.
func (s *PreviewService) ExtractArchiveEntry(ctx context.Context, id, entryPath string) (*model.FileMeta, error) {
	parentMeta, err := s.store.GetMeta(id)
	if err != nil {
		return nil, err
	}
	rawPath := s.store.RawPath(parentMeta.SHA256)
	if _, err := os.Stat(rawPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, cache.ErrNotFound
		}
		return nil, err
	}

	var childMeta *model.FileMeta
	err = s.archiveVFS.StreamEntry(ctx, rawPath, entryPath, func(filename string, r io.Reader) error {
		var ingestErr error
		childMeta, ingestErr = s.IngestReader(ctx, r, filename, parentMeta.Watermark)
		return ingestErr
	})
	if err != nil {
		return nil, err
	}
	return childMeta, nil
}

// CheckGotenbergHealth verifies the internal Gotenberg process is reachable.
func (s *PreviewService) CheckGotenbergHealth(ctx context.Context) error {
	return s.gotenberg.Health(ctx)
}

func computeOptsHash(singlePage bool, password, watermark string) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "sp=%t|pw=%s|wm=%s", singlePage, password, watermark)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func extractFilenameFromResponse(resp *http.Response, urlPath string) string {
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			if fn := params["filename"]; fn != "" {
				return security.SanitizeFilename(fn)
			}
		}
	}
	base := path.Base(urlPath)
	if base != "" && base != "/" && base != "." {
		return security.SanitizeFilename(base)
	}
	return "remote_file"
}
