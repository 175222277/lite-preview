package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lite-preview/internal/archive"
	"lite-preview/internal/cache"
	"lite-preview/internal/config"
	"lite-preview/internal/detector"
	"lite-preview/internal/gotenberg"
)

func TestGetOrConvertPDFRetriesOnceOn422WithLowMemoryProfile(t *testing.T) {
	var attempts atomic.Int32
	var secondDownscale, secondMaxRes, secondQuality string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		_ = r.ParseMultipartForm(4 << 20)
		if n == 1 {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte("libreoffice exceeded max memory"))
			return
		}
		secondDownscale = r.FormValue("downscaleImagesTo")
		secondMaxRes = r.FormValue("nativeMaxImageResolution")
		secondQuality = r.FormValue("nativeQuality")
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.7 fallback ok"))
	}))
	defer srv.Close()

	cfg := &config.Config{
		GotenbergURL:       srv.URL,
		GotenbergTimeout:   5 * time.Second,
		CacheTTL:           time.Hour,
		MaxUploadSizeMB:    10,
		ConvertConcurrency: 2,
	}
	store, err := cache.NewStore(t.TempDir(), time.Hour, 50*1024*1024)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	svc := NewPreviewService(
		cfg,
		store,
		detector.New(false),
		gotenberg.NewClient(srv.URL, 5*time.Second),
		archive.NewVFS(archive.Limits{
			MaxEntries:    100,
			MaxEntryBytes: 10 * 1024 * 1024,
			MaxTotalBytes: 50 * 1024 * 1024,
		}),
	)

	meta, err := svc.IngestReader(context.Background(), strings.NewReader("fake ppt"), "heavy.ppt", "")
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}

	pdfPath, _, err := svc.GetOrConvertPDF(context.Background(), meta.ID, ConvertRequest{})
	if err != nil {
		t.Fatalf("expected low-memory retry to succeed, got err: %v", err)
	}
	if pdfPath == "" {
		t.Fatalf("expected non-empty pdf path")
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts.Load())
	}
	if secondDownscale != "800" || secondMaxRes != "75" || secondQuality != "65" {
		t.Fatalf("unexpected low-memory retry params: downscale=%q maxRes=%q quality=%q",
			secondDownscale, secondMaxRes, secondQuality)
	}
}

func TestGetOrConvertPDFStopsAfterSingle422Retry(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte("still too heavy"))
	}))
	defer srv.Close()

	cfg := &config.Config{
		GotenbergURL:       srv.URL,
		GotenbergTimeout:   5 * time.Second,
		CacheTTL:           time.Hour,
		MaxUploadSizeMB:    10,
		ConvertConcurrency: 2,
	}
	store, err := cache.NewStore(t.TempDir(), time.Hour, 50*1024*1024)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	svc := NewPreviewService(
		cfg,
		store,
		detector.New(false),
		gotenberg.NewClient(srv.URL, 5*time.Second),
		archive.NewVFS(archive.Limits{
			MaxEntries:    100,
			MaxEntryBytes: 10 * 1024 * 1024,
			MaxTotalBytes: 50 * 1024 * 1024,
		}),
	)

	meta, err := svc.IngestReader(context.Background(), strings.NewReader("impossible ppt"), "extreme.ppt", "")
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}

	_, _, err = svc.GetOrConvertPDF(context.Background(), meta.ID, ConvertRequest{})
	if !errors.Is(err, gotenberg.ErrMemoryLimitExceed) {
		t.Fatalf("expected ErrMemoryLimitExceed, got %v", err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected exactly 2 attempts (initial + 1 low-memory retry), got %d", attempts.Load())
	}
}
