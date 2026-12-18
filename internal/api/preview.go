package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"lite-preview/internal/cache"
	"lite-preview/internal/gotenberg"
	"lite-preview/internal/security"
	"lite-preview/internal/service"
)

// handleGetMeta serves GET /api/v1/preview/:id/meta.
func (h *Handler) handleGetMeta(c *gin.Context) {
	id := c.Param("id")
	meta, err := h.svc.GetMeta(id)
	if err != nil {
		if errors.Is(err, cache.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "preview session not found or expired"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load preview metadata"})
		return
	}
	c.JSON(http.StatusOK, meta)
}

// handleServeRaw serves GET /api/v1/file/:id/raw using http.ServeContent (full Range support).
func (h *Handler) handleServeRaw(c *gin.Context) {
	id := c.Param("id")
	f, meta, err := h.svc.OpenRaw(id)
	if err != nil {
		if errors.Is(err, cache.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "file not found or expired"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to open file"})
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to stat file"})
		return
	}

	if meta.MIME != "" {
		c.Header("Content-Type", meta.MIME)
	}
	if c.Query("download") == "1" {
		c.Header("Content-Disposition", strings.Replace(security.ContentDispositionInline(meta.Filename), "inline;", "attachment;", 1))
	} else {
		c.Header("Content-Disposition", security.ContentDispositionInline(meta.Filename))
	}
	c.Header("Accept-Ranges", "bytes")
	c.Header("Cache-Control", "private, max-age=86400, immutable")
	c.Header("X-Accel-Buffering", "no")
	c.Header("ETag", `"`+meta.SHA256+`"`)

	http.ServeContent(c.Writer, c.Request, meta.Filename, info.ModTime(), f)
}

// handleServePDF serves GET /api/v1/file/:id/pdf, converting via Gotenberg 9 on demand
// and streaming the resulting PDF with http.ServeContent (full Range support for PDF.js).
func (h *Handler) handleServePDF(c *gin.Context) {
	id := c.Param("id")
	singlePage, _ := strconv.ParseBool(c.Query("singlePage"))
	password := c.Query("password")
	watermark := strings.TrimSpace(c.Query("watermark"))

	pdfPath, meta, err := h.svc.GetOrConvertPDF(c.Request.Context(), id, service.ConvertRequest{
		SinglePage: singlePage,
		Password:   password,
		Watermark:  watermark,
	})
	if err != nil {
		mapConvertError(c, err)
		return
	}

	f, err := os.Open(pdfPath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to open converted PDF"})
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to stat converted PDF"})
		return
	}

	pdfName := strings.TrimSuffix(meta.Filename, filepath.Ext(meta.Filename)) + ".pdf"
	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", security.ContentDispositionInline(pdfName))
	c.Header("Accept-Ranges", "bytes")
	c.Header("Cache-Control", "private, max-age=86400, immutable")
	c.Header("X-Accel-Buffering", "no")
	c.Header("ETag", `"`+filepath.Base(pdfPath)+`"`)

	http.ServeContent(c.Writer, c.Request, pdfName, info.ModTime(), f)
}

// handleGetOCR serves GET /api/v1/file/:id/ocr to inspect OCR progress and incremental pages.
func (h *Handler) handleGetOCR(c *gin.Context) {
	id := c.Param("id")
	sincePage, _ := strconv.Atoi(c.Query("sincePage"))
	if sincePage < 0 {
		sincePage = 0
	}

	status, err := h.svc.GetOCRStatus(id, sincePage)
	if err != nil {
		mapOCRError(c, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

// handleStartOCR serves POST /api/v1/file/:id/ocr to start or reuse an async OCR job.
func (h *Handler) handleStartOCR(c *gin.Context) {
	id := c.Param("id")
	status, err := h.svc.StartOCR(id)
	if err != nil {
		mapOCRError(c, err)
		return
	}
	code := http.StatusAccepted
	if status.Status == "done" || status.Status == "unavailable" {
		code = http.StatusOK
	}
	c.JSON(code, status)
}

func mapOCRError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, cache.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "file not found or expired"})
	case errors.Is(err, service.ErrOCRNotPDF):
		c.JSON(http.StatusBadRequest, gin.H{"error": "OCR is only supported for PDF files"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to process OCR request"})
	}
}

func mapConvertError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, cache.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "file not found or expired"})
	case errors.Is(err, service.ErrNotConvertible):
		c.JSON(http.StatusBadRequest, gin.H{"error": "this file type does not support PDF conversion"})
	case errors.Is(err, gotenberg.ErrPasswordRequired):
		c.JSON(http.StatusLocked, gin.H{
			"code":  "PASSWORD_REQUIRED",
			"error": "文档已加密或密码错误，请输入正确密码",
		})
	case errors.Is(err, gotenberg.ErrBadRequest):
		c.JSON(http.StatusBadRequest, gin.H{
			"code":  "BAD_DOCUMENT",
			"error": "文档损坏或格式不受支持，无法转换",
		})
	case errors.Is(err, gotenberg.ErrPayloadTooLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{
			"code":  "PAYLOAD_TOO_LARGE",
			"error": "文档体积超出转换服务限制",
		})
	case errors.Is(err, gotenberg.ErrMemoryLimitExceed):
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"code":  "MEMORY_LIMIT_EXCEEDED",
			"error": "文档过于复杂超出内存限制，请下载原文件查看",
		})
	case errors.Is(err, gotenberg.ErrTooManyRequests):
		c.JSON(http.StatusTooManyRequests, gin.H{
			"code":  "QUEUE_BUSY",
			"error": "转换服务繁忙，请稍后重试",
		})
	case errors.Is(err, gotenberg.ErrServiceUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":  "ENGINE_UNAVAILABLE",
			"error": "转换超时或引擎正在重启，请稍后重试",
		})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "文档转换失败: " + err.Error(),
		})
	}
}
