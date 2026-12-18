package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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
	"lite-preview/internal/ocr"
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

	// Embedded PDF.js CMap assets must resolve under CtxPath when web bundle is built
	if sub, subErr := distFS(); subErr == nil {
		if f, openErr := sub.Open("pdfjs/cmaps/GBK-EUC-H.bcmap"); openErr == nil {
			_ = f.Close()
			w = httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/lite-preview/pdfjs/cmaps/GBK-EUC-H.bcmap", nil))
			if w.Code != http.StatusOK || w.Body.Len() == 0 {
				t.Fatalf("expected /lite-preview/pdfjs/cmaps/GBK-EUC-H.bcmap 200 non-empty, got %d (len=%d)", w.Code, w.Body.Len())
			}
		}
	}
}

func TestDeterministicUploadIDAndUploadCheck(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockGotenberg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer mockGotenberg.Close()

	cfg := &config.Config{
		Port:               "8080",
		GotenbergURL:       mockGotenberg.URL,
		GotenbergTimeout:   5 * time.Second,
		CacheDir:           t.TempDir(),
		CacheTTL:           time.Hour,
		CacheMaxSizeMB:     100,
		MaxUploadSizeMB:    1,
		ConvertConcurrency: 2,
		MaxArchiveEntries:  100,
		MaxArchiveEntryMB:  1,
		MaxArchiveTotalMB:  10,
		APISecret:          "test-secret-key",
		EnableUploadUI:     true,
	}

	store, err := cache.NewStore(cfg.CacheDir, cfg.CacheTTL, cfg.CacheMaxBytes())
	if err != nil {
		t.Fatal(err)
	}
	det := detector.New(false)
	got := gotenberg.NewClient(cfg.GotenbergURL, cfg.GotenbergTimeout)
	vfs := archive.NewVFS(archive.Limits{MaxEntries: 100, MaxEntryBytes: 1 << 20, MaxTotalBytes: 10 << 20})
	svc := service.NewPreviewService(cfg, store, det, got, vfs)
	router := NewRouter(cfg, svc)

	// Build a minimal valid .docx ZIP payload so detector classifies it as ModeDocx
	var docxBuf bytes.Buffer
	zw := zip.NewWriter(&docxBuf)
	f1, _ := zw.Create("[Content_Types].xml")
	_, _ = io.WriteString(f1, `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"></Types>`)
	f2, _ := zw.Create("word/document.xml")
	_, _ = io.WriteString(f2, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Hello</w:t></w:r></w:p></w:body></w:document>`)
	_ = zw.Close()

	payload := docxBuf.Bytes()
	sumBytes := sha256.Sum256(payload)
	sumHex := hex.EncodeToString(sumBytes[:])

	doCheck := func(body any, apiKey string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/upload/check", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if apiKey != "" {
			req.Header.Set("X-API-Key", apiKey)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1. Auth required on /upload/check
	unauthRec := doCheck(model.UploadCheckRequest{SHA256: sumHex, Size: int64(len(payload)), Filename: "demo.docx"}, "")
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without api key, got %d", unauthRec.Code)
	}

	// 2. Miss before first upload
	missRec := doCheck(model.UploadCheckRequest{SHA256: sumHex, Size: int64(len(payload)), Filename: "demo.docx"}, cfg.APISecret)
	if missRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on miss, got %d: %s", missRec.Code, missRec.Body.String())
	}
	var missResp model.UploadCheckResponse
	_ = json.Unmarshal(missRec.Body.Bytes(), &missResp)
	if missResp.Hit || missResp.File != nil {
		t.Fatalf("expected miss before upload, got %+v", missResp)
	}

	// 3. First upload -> returns ModeDocx
	uploadDoc := func(filename, watermark string, wmAfterFile bool) model.UploadResponse {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		if watermark != "" && !wmAfterFile {
			_ = mw.WriteField("watermark", watermark)
		}
		part, _ := mw.CreateFormFile("file", filename)
		_, _ = part.Write(payload)
		if watermark != "" && wmAfterFile {
			_ = mw.WriteField("watermark", watermark)
		}
		_ = mw.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/v1/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("X-API-Key", cfg.APISecret)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("upload failed: %d %s", rec.Code, rec.Body.String())
		}
		var resp model.UploadResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return resp
	}

	first := uploadDoc("demo.docx", "", false)
	if first.Mode != model.ModeDocx {
		t.Fatalf("expected docx mode, got %s", first.Mode)
	}

	// 4. Re-upload identical file -> must return identical ID (browser HTTP cache hit)
	second := uploadDoc("demo.docx", "", false)
	if second.ID != first.ID {
		t.Fatalf("expected identical ID on re-upload, got %s vs %s", second.ID, first.ID)
	}

	// 5. /upload/check hit -> returns identical ID without uploading file
	hitRec := doCheck(model.UploadCheckRequest{SHA256: sumHex, Size: int64(len(payload)), Filename: "demo.docx"}, cfg.APISecret)
	if hitRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on check hit, got %d: %s", hitRec.Code, hitRec.Body.String())
	}
	var hitResp model.UploadCheckResponse
	_ = json.Unmarshal(hitRec.Body.Bytes(), &hitResp)
	if !hitResp.Hit || hitResp.File == nil || hitResp.File.ID != first.ID {
		t.Fatalf("expected hit with id=%s, got %+v", first.ID, hitResp)
	}

	// 6. /upload/check with renamed file -> still hits raw cache, returns distinct session ID with new filename
	renamedRec := doCheck(model.UploadCheckRequest{SHA256: sumHex, Size: int64(len(payload)), Filename: "final.docx"}, cfg.APISecret)
	var renamedResp model.UploadCheckResponse
	_ = json.Unmarshal(renamedRec.Body.Bytes(), &renamedResp)
	if !renamedResp.Hit || renamedResp.File == nil || renamedResp.File.ID == first.ID || renamedResp.File.Filename != "final.docx" {
		t.Fatalf("expected hit with distinct ID and filename=final.docx, got %+v", renamedResp)
	}
	metaRec := httptest.NewRecorder()
	router.ServeHTTP(metaRec, httptest.NewRequest(http.MethodGet, "/api/v1/preview/"+renamedResp.File.ID+"/meta", nil))
	if metaRec.Code != http.StatusOK {
		t.Fatalf("expected 200 loading renamed meta, got %d", metaRec.Code)
	}

	// 7. Validation errors & size guard on /upload/check
	badShaRec := doCheck(model.UploadCheckRequest{SHA256: "not-a-sha256", Size: 10, Filename: "demo.docx"}, cfg.APISecret)
	if badShaRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid sha256, got %d", badShaRec.Code)
	}
	tooBigRec := doCheck(model.UploadCheckRequest{SHA256: sumHex, Size: 5 * 1024 * 1024, Filename: "demo.docx"}, cfg.APISecret)
	if tooBigRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on oversized check, got %d", tooBigRec.Code)
	}
	wrongSizeRec := doCheck(model.UploadCheckRequest{SHA256: sumHex, Size: int64(len(payload)) + 1, Filename: "demo.docx"}, cfg.APISecret)
	var wrongSizeResp model.UploadCheckResponse
	_ = json.Unmarshal(wrongSizeRec.Body.Bytes(), &wrongSizeResp)
	if wrongSizeResp.Hit {
		t.Fatalf("expected miss on size mismatch, got %+v", wrongSizeResp)
	}

	// 8. Watermark arriving after file part in multipart upload persists cleanly to disk
	wmAfter := uploadDoc("demo.docx", "INTERNAL", true)
	if wmAfter.ID == first.ID || wmAfter.Watermark != "INTERNAL" {
		t.Fatalf("expected watermark-scoped ID and watermark=INTERNAL, got %+v", wmAfter)
	}
	wmMetaRec := httptest.NewRecorder()
	router.ServeHTTP(wmMetaRec, httptest.NewRequest(http.MethodGet, "/api/v1/preview/"+wmAfter.ID+"/meta", nil))
	if wmMetaRec.Code != http.StatusOK {
		t.Fatalf("expected persisted meta for watermark-after-file upload, got %d", wmMetaRec.Code)
	}
	var persistedMeta model.FileMeta
	_ = json.Unmarshal(wmMetaRec.Body.Bytes(), &persistedMeta)
	if persistedMeta.Watermark != "INTERNAL" {
		t.Fatalf("expected persisted watermark INTERNAL, got %q", persistedMeta.Watermark)
	}
}

func TestOnlinePreviewAllowlistedIP(t *testing.T) {
	gin.SetMode(gin.TestMode)

	fileServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.7 test filebox"))
	}))
	defer fileServer.Close()

	cfg := &config.Config{
		Port:               "8080",
		CtxPath:            "/lite-preview",
		GotenbergURL:       "http://127.0.0.1:3000",
		GotenbergTimeout:   5 * time.Second,
		CacheDir:           t.TempDir(),
		CacheTTL:           time.Hour,
		CacheMaxSizeMB:     100,
		MaxUploadSizeMB:    10,
		ConvertConcurrency: 2,
		MaxArchiveEntries:  100,
		MaxArchiveEntryMB:  10,
		MaxArchiveTotalMB:  50,
		EnableURLFetch:     true,
		URLAllowHosts:      []string{"127.0.0.1"},
		EnableUploadUI:     true,
	}

	store, err := cache.NewStore(cfg.CacheDir, cfg.CacheTTL, cfg.CacheMaxBytes())
	if err != nil {
		t.Fatal(err)
	}
	svc := service.NewPreviewService(
		cfg,
		store,
		detector.New(false),
		gotenberg.NewClient(cfg.GotenbergURL, cfg.GotenbergTimeout),
		archive.NewVFS(archive.Limits{MaxEntries: 100, MaxEntryBytes: 10 << 20, MaxTotalBytes: 50 << 20}),
	)
	router := NewRouter(cfg, svc)

	encodedURL := base64.StdEncoding.EncodeToString([]byte(fileServer.URL + "/filebox/files/914831.pdf"))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lite-preview/onlinePreview?url="+encodedURL, nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect for allowlisted IP, got %d: %s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/lite-preview/view/") {
		t.Fatalf("expected redirect to /lite-preview/view/..., got %q", loc)
	}

	// Highlight query params are forwarded on /onlinePreview redirect without changing cache ID
	recHL := httptest.NewRecorder()
	router.ServeHTTP(recHL, httptest.NewRequest(http.MethodGet, "/lite-preview/onlinePreview?url="+encodedURL+"&highlight="+url.QueryEscape("合同")+"&caseSensitive=true&wholeWord=true", nil))
	if recHL.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d", recHL.Code)
	}
	parsedLoc, err := url.Parse(recHL.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if parsedLoc.Path != loc {
		t.Fatalf("expected same view path %q regardless of highlight, got %q", loc, parsedLoc.Path)
	}
	if parsedLoc.Query().Get("highlight") != "合同" || parsedLoc.Query().Get("caseSensitive") != "true" || parsedLoc.Query().Get("wholeWord") != "true" {
		t.Fatalf("unexpected highlight query on redirect: %q", parsedLoc.RawQuery)
	}
}

type mockOCRRunner struct{}

func (mockOCRRunner) LookPath(file string) (string, error) {
	return "/usr/bin/" + file, nil
}

func (mockOCRRunner) Run(_ context.Context, name string, _ ...string) ([]byte, error) {
	switch name {
	case "pdfinfo":
		return []byte("Pages: 2\n"), nil
	case "pdftoppm":
		return nil, nil
	case "tesseract":
		return []byte("level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
			"1\t1\t0\t0\t0\t0\t0\t0\t1000\t1000\t-1\t\n" +
			"5\t1\t1\t1\t1\t1\t50\t60\t120\t30\t95\t扫描\n" +
			"5\t1\t1\t1\t1\t2\t175\t60\t120\t30\t95\t合同\n"), nil
	default:
		return nil, nil
	}
}

func TestHighlightUploadAndOCRFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cfg := &config.Config{
		Port:               "8080",
		GotenbergURL:       "http://127.0.0.1:3000",
		GotenbergTimeout:   5 * time.Second,
		CacheDir:           t.TempDir(),
		CacheTTL:           time.Hour,
		CacheMaxSizeMB:     100,
		MaxUploadSizeMB:    10,
		ConvertConcurrency: 1,
		EnableOCR:          true,
		OCRConcurrency:     1,
		OCRMaxPages:        10,
	}

	store, err := cache.NewStore(cfg.CacheDir, cfg.CacheTTL, cfg.CacheMaxBytes())
	if err != nil {
		t.Fatal(err)
	}
	svc := service.NewPreviewService(
		cfg,
		store,
		detector.New(false),
		gotenberg.NewClient(cfg.GotenbergURL, cfg.GotenbergTimeout),
		archive.NewVFS(archive.Limits{MaxEntries: 100, MaxEntryBytes: 1 << 20, MaxTotalBytes: 10 << 20}),
	)
	svc.SetOCREngine(ocr.NewEngineWithRunner(true, "chi_sim+eng", 150, mockOCRRunner{}))
	router := NewRouter(cfg, svc)

	// 1. /api/v1/config reports ocrAvailable: true
	cfgRec := httptest.NewRecorder()
	router.ServeHTTP(cfgRec, httptest.NewRequest(http.MethodGet, "/api/v1/config", nil))
	var pubCfg model.PublicConfig
	_ = json.Unmarshal(cfgRec.Body.Bytes(), &pubCfg)
	if !pubCfg.OCRAvailable {
		t.Fatalf("expected ocrAvailable=true in public config")
	}

	// 2. Upload PDF with highlight after file part
	pdfPayload := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, _ := mw.CreateFormFile("file", "scan.pdf")
	_, _ = part.Write(pdfPayload)
	_ = mw.WriteField("highlight", "扫描合同")
	_ = mw.WriteField("matchDiacritics", "true")
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/upload", &body)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	router.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("upload failed: %d %s", upRec.Code, upRec.Body.String())
	}
	var upResp model.UploadResponse
	_ = json.Unmarshal(upRec.Body.Bytes(), &upResp)
	if upResp.Highlight != "扫描合同" {
		t.Fatalf("expected Highlight='扫描合同', got %q", upResp.Highlight)
	}
	u, _ := url.Parse(upResp.PreviewURL)
	if u.Query().Get("highlight") != "扫描合同" || u.Query().Get("matchDiacritics") != "true" {
		t.Fatalf("unexpected previewUrl query: %q", upResp.PreviewURL)
	}

	// 3. /upload/check preserves highlight query in previewUrl
	sum := sha256.Sum256(pdfPayload)
	chkBody, _ := json.Marshal(model.UploadCheckRequest{
		SHA256:   hex.EncodeToString(sum[:]),
		Size:     int64(len(pdfPayload)),
		Filename: "scan.pdf",
		HighlightOptions: model.HighlightOptions{
			Highlight: "关键词",
		},
	})
	chkReq := httptest.NewRequest(http.MethodPost, "/api/v1/upload/check", bytes.NewReader(chkBody))
	chkReq.Header.Set("Content-Type", "application/json")
	chkRec := httptest.NewRecorder()
	router.ServeHTTP(chkRec, chkReq)
	var chkResp model.UploadCheckResponse
	_ = json.Unmarshal(chkRec.Body.Bytes(), &chkResp)
	if !chkResp.Hit || chkResp.File == nil || !strings.Contains(chkResp.File.PreviewURL, "highlight=") {
		t.Fatalf("expected upload check previewUrl with highlight, got %+v", chkResp)
	}

	// 4. Trigger async OCR and poll until done
	startRec := httptest.NewRecorder()
	router.ServeHTTP(startRec, httptest.NewRequest(http.MethodPost, "/api/v1/file/"+upResp.ID+"/ocr", nil))
	if startRec.Code != http.StatusAccepted && startRec.Code != http.StatusOK {
		t.Fatalf("expected 202/200 starting OCR, got %d %s", startRec.Code, startRec.Body.String())
	}

	var status model.OCRJobStatus
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		getRec := httptest.NewRecorder()
		router.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/v1/file/"+upResp.ID+"/ocr", nil))
		if getRec.Code != http.StatusOK {
			t.Fatalf("unexpected get OCR status: %d", getRec.Code)
		}
		_ = json.Unmarshal(getRec.Body.Bytes(), &status)
		if status.Status == "done" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if status.Status != "done" || status.CompletedPages != 2 || len(status.Pages) != 2 {
		t.Fatalf("expected done OCR with 2 pages, got %+v", status)
	}
	if status.Pages[0].Text != "扫描合同" {
		t.Fatalf("expected CJK joined text '扫描合同', got %q", status.Pages[0].Text)
	}

	// sincePage=1 returns only page 2
	incRec := httptest.NewRecorder()
	router.ServeHTTP(incRec, httptest.NewRequest(http.MethodGet, "/api/v1/file/"+upResp.ID+"/ocr?sincePage=1", nil))
	var incStatus model.OCRJobStatus
	_ = json.Unmarshal(incRec.Body.Bytes(), &incStatus)
	if len(incStatus.Pages) != 1 || incStatus.Pages[0].PageNum != 2 {
		t.Fatalf("expected only page 2 with sincePage=1, got %+v", incStatus.Pages)
	}
}
