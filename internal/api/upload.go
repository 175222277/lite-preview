package api

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"lite-preview/internal/cache"
	"lite-preview/internal/model"
	"lite-preview/internal/security"
	"lite-preview/internal/service"
)

// handleUpload handles POST /api/v1/upload via streaming multipart.Reader (no full-file buffering in RAM).
func (h *Handler) handleUpload(c *gin.Context) {
	// Hard-limit total request body (file + small multipart overhead)
	maxBody := h.cfg.MaxUploadBytes() + 2*1024*1024
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBody)

	ct := c.GetHeader("Content-Type")
	mediaType, params, err := mime.ParseMediaType(ct)
	if err != nil || !strings.HasPrefix(mediaType, "multipart/") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Content-Type must be multipart/form-data"})
		return
	}

	mr := multipart.NewReader(c.Request.Body, params["boundary"])

	var (
		watermark = strings.TrimSpace(c.Query("watermark"))
		meta      *model.FileMeta
		fileFound bool
	)

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": fmt.Sprintf("file exceeds maximum size of %dMB", h.cfg.MaxUploadSizeMB)})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read multipart stream: " + err.Error()})
			return
		}

		formName := part.FormName()
		if formName == "watermark" {
			b, _ := io.ReadAll(io.LimitReader(part, 1024))
			_ = part.Close()
			if s := strings.TrimSpace(string(b)); s != "" {
				watermark = s
			}
			continue
		}

		if formName == "file" && !fileFound {
			fileFound = true
			filename := part.FileName()
			if filename == "" {
				filename = "uploaded_file"
			}
			meta, err = h.svc.IngestReader(c.Request.Context(), part, filename, watermark)
			_ = part.Close()
			if err != nil {
				if errors.Is(err, cache.ErrFileTooLarge) {
					c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": fmt.Sprintf("file exceeds maximum size of %dMB", h.cfg.MaxUploadSizeMB)})
					return
				}
				var maxBytesErr *http.MaxBytesError
				if errors.As(err, &maxBytesErr) {
					c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": fmt.Sprintf("file exceeds maximum size of %dMB", h.cfg.MaxUploadSizeMB)})
					return
				}
				c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process uploaded file"})
				return
			}
			continue
		}
		_ = part.Close()
	}

	if !fileFound || meta == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing required multipart field 'file'"})
		return
	}

	// If watermark arrived after file part, derive the watermark-scoped ID and persist meta cleanly.
	if watermark != "" && meta.Watermark != watermark {
		updated, err := h.svc.UpsertMetaFromRaw(meta.SHA256, meta.Size, meta.Filename, watermark)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update preview metadata"})
			return
		}
		meta = updated
	}

	// Pre-warm Gotenberg conversion asynchronously for office_pdf files (.doc/.ppt/.pptx)
	// so conversion overlaps with frontend route navigation and PDF.js chunk loading.
	if meta.Mode == model.ModeOfficePDF {
		h.svc.PrewarmPDF(meta.ID, meta.Watermark)
	}

	c.JSON(http.StatusOK, toUploadResponse(meta, h.cfg.CtxPath))
}

// handleUploadCheck handles POST /api/v1/upload/check for instant-upload deduplication.
func (h *Handler) handleUploadCheck(c *gin.Context) {
	var req model.UploadCheckRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid upload check payload"})
		return
	}

	sha := strings.ToLower(strings.TrimSpace(req.SHA256))
	if !cache.IsValidSHA256Hex(sha) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "sha256 must be a 64-character hex digest"})
		return
	}
	if req.Size < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "size must be non-negative"})
		return
	}

	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "uploaded_file"
	}

	meta, hit, err := h.svc.CheckCachedUpload(sha, req.Size, filename, req.Watermark)
	if err != nil {
		if errors.Is(err, cache.ErrFileTooLarge) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": fmt.Sprintf("file exceeds maximum size of %dMB", h.cfg.MaxUploadSizeMB)})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to check upload cache"})
		return
	}

	if !hit || meta == nil {
		c.JSON(http.StatusOK, model.UploadCheckResponse{Hit: false})
		return
	}

	if meta.Mode == model.ModeOfficePDF {
		h.svc.PrewarmPDF(meta.ID, meta.Watermark)
	}

	resp := toUploadResponse(meta, h.cfg.CtxPath)
	c.JSON(http.StatusOK, model.UploadCheckResponse{
		Hit:  true,
		File: &resp,
	})
}

// handleOnlinePreview implements kkFileView-compatible GET /onlinePreview?url=<base64_or_raw>.
func (h *Handler) handleOnlinePreview(c *gin.Context) {
	rawParam := strings.TrimSpace(c.Query("url"))
	if rawParam == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing required query parameter 'url'"})
		return
	}

	targetURL := decodeURLParam(rawParam)
	watermark := strings.TrimSpace(c.Query("watermark"))

	meta, err := h.svc.IngestURL(c.Request.Context(), targetURL, watermark)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrURLFetchDisabled):
			c.JSON(http.StatusForbidden, gin.H{"error": "remote URL preview is disabled on this server"})
		case errors.Is(err, security.ErrBlockedIP), errors.Is(err, security.ErrBlockedHost):
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
		case errors.Is(err, security.ErrInvalidURL):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, cache.ErrFileTooLarge):
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": fmt.Sprintf("remote file exceeds maximum size of %dMB", h.cfg.MaxUploadSizeMB)})
		default:
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		}
		return
	}

	c.Redirect(http.StatusFound, h.cfg.CtxPath+"/view/"+meta.ID)
}

func decodeURLParam(v string) string {
	lower := strings.ToLower(v)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return v
	}
	// Try standard and URL-safe Base64 encodings (with or without padding)
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.URLEncoding,
		base64.RawStdEncoding,
		base64.RawURLEncoding,
	} {
		if decoded, err := enc.DecodeString(v); err == nil {
			s := strings.TrimSpace(string(decoded))
			sl := strings.ToLower(s)
			if strings.HasPrefix(sl, "http://") || strings.HasPrefix(sl, "https://") {
				return s
			}
		}
	}
	return v
}

func toUploadResponse(meta *model.FileMeta, ctxPath string) model.UploadResponse {
	return model.UploadResponse{
		ID:            meta.ID,
		Filename:      meta.Filename,
		Size:          meta.Size,
		MIME:          meta.MIME,
		Mode:          meta.Mode,
		CanConvertPDF: meta.CanConvertPDF,
		Watermark:     meta.Watermark,
		PreviewURL:    ctxPath + "/view/" + meta.ID,
	}
}
