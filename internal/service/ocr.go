package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"sync"
	"time"

	"lite-preview/internal/cache"
	"lite-preview/internal/model"
	"lite-preview/internal/ocr"
)

var (
	ErrOCRNotPDF      = errors.New("ocr is only supported for PDF files")
	ErrOCRUnavailable = errors.New("ocr engine is not available")
)

type ocrJob struct {
	mu             sync.Mutex
	status         string
	totalPages     int
	completedPages int
	errMsg         string
	pages          []model.OCRPageResult
}

func (j *ocrJob) snapshot(sincePage int) *model.OCRJobStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	var outPages []model.OCRPageResult
	for _, p := range j.pages {
		if p.PageNum > sincePage {
			outPages = append(outPages, p)
		}
	}
	return &model.OCRJobStatus{
		Available:      true,
		Status:         j.status,
		TotalPages:     j.totalPages,
		CompletedPages: j.completedPages,
		Error:          j.errMsg,
		Pages:          outPages,
	}
}

// SetOCREngine overrides the OCR engine (primarily used by unit tests).
func (s *PreviewService) SetOCREngine(engine *ocr.Engine) {
	s.ocrMu.Lock()
	defer s.ocrMu.Unlock()
	s.ocrEngine = engine
}

// OCRAvailable reports whether backend OCR is enabled and binaries exist.
func (s *PreviewService) OCRAvailable() bool {
	s.ocrMu.Lock()
	eng := s.ocrEngine
	s.ocrMu.Unlock()
	return eng != nil && eng.Available()
}

// GetOCRStatus returns the current OCR job state or cached OCR pages for a PDF file.
func (s *PreviewService) GetOCRStatus(id string, sincePage int) (*model.OCRJobStatus, error) {
	meta, err := s.store.GetMeta(id)
	if err != nil {
		return nil, err
	}
	if meta.Mode != model.ModePDF {
		return nil, ErrOCRNotPDF
	}
	if !s.OCRAvailable() {
		return &model.OCRJobStatus{
			Available: false,
			Status:    "unavailable",
		}, nil
	}

	s.ocrMu.Lock()
	job := s.ocrJobs[meta.SHA256]
	s.ocrMu.Unlock()
	if job != nil {
		return job.snapshot(sincePage), nil
	}

	if cached, ok := s.loadCachedOCR(meta.SHA256, sincePage); ok {
		return cached, nil
	}

	return &model.OCRJobStatus{
		Available: true,
		Status:    "idle",
	}, nil
}

// StartOCR triggers (or attaches to) an asynchronous per-page OCR job keyed by SHA-256.
func (s *PreviewService) StartOCR(id string) (*model.OCRJobStatus, error) {
	meta, err := s.store.GetMeta(id)
	if err != nil {
		return nil, err
	}
	if meta.Mode != model.ModePDF {
		return nil, ErrOCRNotPDF
	}
	if !s.OCRAvailable() {
		return &model.OCRJobStatus{
			Available: false,
			Status:    "unavailable",
		}, nil
	}

	rawPath := s.store.RawPath(meta.SHA256)
	if _, statErr := os.Stat(rawPath); statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return nil, cache.ErrNotFound
		}
		return nil, statErr
	}
	s.store.Touch(rawPath)

	// Fast path: already completed and cached on disk.
	if cached, ok := s.loadCachedOCR(meta.SHA256, 0); ok {
		return cached, nil
	}

	s.ocrMu.Lock()
	if existing := s.ocrJobs[meta.SHA256]; existing != nil {
		existing.mu.Lock()
		isTerminalErr := existing.status == "error"
		existing.mu.Unlock()
		if !isTerminalErr {
			s.ocrMu.Unlock()
			return existing.snapshot(0), nil
		}
	}
	job := &ocrJob{
		status: "running",
	}
	s.ocrJobs[meta.SHA256] = job
	eng := s.ocrEngine
	s.ocrMu.Unlock()

	go s.runOCRJob(meta.SHA256, rawPath, eng, job)
	return job.snapshot(0), nil
}

func (s *PreviewService) runOCRJob(sha256Hex, pdfPath string, eng *ocr.Engine, job *ocrJob) {
	// Acquire bounded OCR concurrency slot to protect container RAM.
	s.ocrSem <- struct{}{}
	defer func() { <-s.ocrSem }()

	timeout := s.cfg.GotenbergTimeout
	if timeout < 5*time.Minute {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	total, err := eng.PageCount(ctx, pdfPath)
	if err != nil {
		job.mu.Lock()
		job.status = "error"
		job.errMsg = err.Error()
		job.mu.Unlock()
		slog.Warn("ocr page count failed", "sha256", sha256Hex, "err", err)
		return
	}

	maxPages := s.cfg.OCRMaxPages
	if maxPages <= 0 {
		maxPages = 200
	}
	if total > maxPages {
		total = maxPages
	}

	job.mu.Lock()
	job.totalPages = total
	job.pages = make([]model.OCRPageResult, 0, total)
	job.mu.Unlock()

	for p := 1; p <= total; p++ {
		if ctx.Err() != nil {
			job.mu.Lock()
			job.status = "error"
			job.errMsg = "OCR 处理超时"
			job.mu.Unlock()
			return
		}
		pageRes, recErr := eng.RecognizePage(ctx, pdfPath, p, s.store.TmpDir())
		if recErr != nil {
			job.mu.Lock()
			job.status = "error"
			job.errMsg = recErr.Error()
			job.mu.Unlock()
			slog.Warn("ocr page recognition failed", "sha256", sha256Hex, "page", p, "err", recErr)
			return
		}
		job.mu.Lock()
		job.pages = append(job.pages, pageRes)
		job.completedPages = p
		job.mu.Unlock()
	}

	finalSnap := job.snapshot(0)
	finalSnap.Status = "done"
	if data, mErr := json.Marshal(finalSnap); mErr == nil {
		if saveErr := s.store.SaveOCRResult(sha256Hex, data); saveErr != nil {
			slog.Warn("failed to persist ocr cache", "sha256", sha256Hex, "err", saveErr)
		}
	}

	job.mu.Lock()
	job.status = "done"
	job.mu.Unlock()

	// Release in-memory job entry once persisted on disk.
	s.ocrMu.Lock()
	if s.ocrJobs[sha256Hex] == job {
		delete(s.ocrJobs, sha256Hex)
	}
	s.ocrMu.Unlock()
}

func (s *PreviewService) loadCachedOCR(sha256Hex string, sincePage int) (*model.OCRJobStatus, bool) {
	data, err := s.store.LoadOCRResult(sha256Hex)
	if err != nil {
		return nil, false
	}
	var cached model.OCRJobStatus
	if err := json.Unmarshal(data, &cached); err != nil || cached.Status != "done" {
		return nil, false
	}
	cached.Available = true
	if sincePage > 0 {
		filtered := make([]model.OCRPageResult, 0, len(cached.Pages))
		for _, p := range cached.Pages {
			if p.PageNum > sincePage {
				filtered = append(filtered, p)
			}
		}
		cached.Pages = filtered
	}
	return &cached, true
}
