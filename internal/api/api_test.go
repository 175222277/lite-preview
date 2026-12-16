package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"lite-preview/internal/archive"
	"lite-preview/internal/cache"
	"lite-preview/internal/config"
	"lite-preview/internal/detector"
	"lite-preview/internal/gotenberg"
	"lite-preview/internal/model"
	"lite-preview/internal/service"
)

func TestFullAPIFlowRangeSingleflightArchiveAndSSRF(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var gotenbergCalls atomic.Int32
	mockGotenberg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.URL.Path == "/forms/libreoffice/convert" {
			gotenbergCalls.Add(1)
			time.Sleep(60 * time.Millisecond) // allow concurrent callers to coalesce in singleflight
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF-1.7 converted content 0123456789"))
			return
		}
		http.NotFound(w, r)
	}))
	defer mockGotenberg.Close()

	cfg := &config.Config{
		Port:                 "8080",
		GotenbergURL:         mockGotenberg.URL,
		GotenbergTimeout:     5 * time.Second,
		CacheDir:             t.TempDir(),
		CacheTTL:             time.Hour,
		CacheMaxSizeMB:       100,
		MaxUploadSizeMB:      10,
		ConvertConcurrency:   2,
		MaxArchiveEntries:    100,
		MaxArchiveEntryMB:    10,
		MaxArchiveTotalMB:    50,
		EnableURLFetch:       true,
		EnableUploadUI:       true,
	}

	store, err := cache.NewStore(cfg.CacheDir, cfg.CacheTTL, cfg.CacheMaxBytes())
	if err != nil {
		t.Fatal(err)
	}
	det := detector.New(false)
	got := gotenberg.NewClient(cfg.GotenbergURL, cfg.GotenbergTimeout)
	vfs := archive.NewVFS(archive.Limits{MaxEntries: 100, MaxEntryBytes: 10 << 20, MaxTotalBytes: 50 << 20})
	svc := service.NewPreviewService(cfg, store, det, got, vfs)
	router := NewRouter(cfg, svc)

	// 1. /healthz -> 200
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected /healthz 200, got %d", w.Code)
	}

	// 2. Upload a .docx file and verify 10 concurrent /pdf calls trigger ONLY 1 Gotenberg call
	uploadFile := func(filename string, content []byte) model.UploadResponse {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, _ := mw.CreateFormFile("file", filename)
		_, _ = part.Write(content)
		_ = mw.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/v1/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("upload %s failed: status=%d body=%s", filename, rec.Code, rec.Body.String())
		}
		var resp model.UploadResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}

	docxResp := uploadFile("spec.docx", []byte("fake docx content for singleflight test"))
	if docxResp.Mode != model.ModeOfficePDF {
		t.Fatalf("expected office_pdf, got %s", docxResp.Mode)
	}

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/file/"+docxResp.ID+"/pdf", nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("concurrent pdf fetch failed: %d %s", rec.Code, rec.Body.String())
			}
		}()
	}
	wg.Wait()

	if calls := gotenbergCalls.Load(); calls != 1 {
		t.Fatalf("expected singleflight to coalesce 10 concurrent requests into 1 Gotenberg call, got %d", calls)
	}

	// 3. Range request (206 Partial Content) on converted PDF
	rangeReq := httptest.NewRequest(http.MethodGet, "/api/v1/file/"+docxResp.ID+"/pdf", nil)
	rangeReq.Header.Set("Range", "bytes=0-7")
	rangeRec := httptest.NewRecorder()
	router.ServeHTTP(rangeRec, rangeReq)
	if rangeRec.Code != http.StatusPartialContent || rangeRec.Body.String() != "%PDF-1.7" {
		t.Fatalf("expected 206 Partial Content '%%PDF-1.7', got %d %q", rangeRec.Code, rangeRec.Body.String())
	}

	// 4. Archive upload -> tree -> extract single entry
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	zf, _ := zw.Create("nested/hello.md")
	_, _ = io.WriteString(zf, "# Hello Archive")
	_ = zw.Close()

	zipResp := uploadFile("bundle.zip", zipBuf.Bytes())
	if zipResp.Mode != model.ModeArchive {
		t.Fatalf("expected archive mode, got %s", zipResp.Mode)
	}

	treeRec := httptest.NewRecorder()
	router.ServeHTTP(treeRec, httptest.NewRequest(http.MethodGet, "/api/v1/archive/"+zipResp.ID+"/tree", nil))
	if treeRec.Code != http.StatusOK {
		t.Fatalf("archive tree failed: %d %s", treeRec.Code, treeRec.Body.String())
	}

	extBody := bytes.NewBufferString(`{"path":"nested/hello.md"}`)
	extReq := httptest.NewRequest(http.MethodPost, "/api/v1/archive/"+zipResp.ID+"/extract", extBody)
	extReq.Header.Set("Content-Type", "application/json")
	extRec := httptest.NewRecorder()
	router.ServeHTTP(extRec, extReq)
	if extRec.Code != http.StatusOK {
		t.Fatalf("archive extract failed: %d %s", extRec.Code, extRec.Body.String())
	}
	var extracted model.UploadResponse
	_ = json.Unmarshal(extRec.Body.Bytes(), &extracted)
	if extracted.Mode != model.ModeMarkdown || extracted.Filename != "hello.md" {
		t.Fatalf("unexpected extracted entry: %+v", extracted)
	}

	// 5. SSRF block on /onlinePreview
	ssrfRec := httptest.NewRecorder()
	router.ServeHTTP(ssrfRec, httptest.NewRequest(http.MethodGet, "/onlinePreview?url=http://169.254.169.254/latest/meta-data/", nil))
	if ssrfRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for SSRF cloud metadata URL, got %d", ssrfRec.Code)
	}
}

func TestCtxPathRouting(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockGotenberg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer mockGotenberg.Close()

	cfg := &config.Config{
		Port:               "8080",
		CtxPath:            "/lite-preview",
		GotenbergURL:       mockGotenberg.URL,
		GotenbergTimeout:   5 * time.Second,
		CacheDir:           t.TempDir(),
		CacheTTL:           time.Hour,
		CacheMaxSizeMB:     100,
		MaxUploadSizeMB:    10,
		ConvertConcurrency: 2,
		MaxArchiveEntries:  100,
		MaxArchiveEntryMB:  10,
		MaxArchiveTotalMB:  50,
		EnableUploadUI:     true,
	}

	store, err := cache.NewStore(cfg.CacheDir, cfg.CacheTTL, cfg.CacheMaxBytes())
	if err != nil {
		t.Fatal(err)
	}
	det := detector.New(false)
	got := gotenberg.NewClient(cfg.GotenbergURL, cfg.GotenbergTimeout)
	vfs := archive.NewVFS(archive.Limits{MaxEntries: 100, MaxEntryBytes: 10 << 20, MaxTotalBytes: 50 << 20})
	svc := service.NewPreviewService(cfg, store, det, got, vfs)
	router := NewRouter(cfg, svc)

	// Root /healthz still works for K8s probes
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected /healthz 200, got %d", w.Code)
	}

	// Prefixed API endpoint works
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/lite-preview/api/v1/config", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected /lite-preview/api/v1/config 200, got %d", w.Code)
	}

	// Upload returns prefixed previewUrl
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "note.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("hello ctxpath"))
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/lite-preview/api/v1/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected upload 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp model.UploadResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	expectedPrefix := "/lite-preview/view/"
	if len(resp.PreviewURL) <= len(expectedPrefix) || resp.PreviewURL[:len(expectedPrefix)] != expectedPrefix {
		t.Fatalf("expected previewUrl starting with %q, got %q", expectedPrefix, resp.PreviewURL)
	}
}
