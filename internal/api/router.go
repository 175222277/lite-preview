package api

import (
	"bytes"
	"context"
	"html"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"lite-preview/internal/config"
	"lite-preview/internal/model"
	"lite-preview/internal/security"
	"lite-preview/internal/service"
)

// Handler holds API dependencies.
type Handler struct {
	cfg *config.Config
	svc *service.PreviewService
}

// NewRouter creates the configured Gin engine serving both REST APIs and the embedded Vue SPA.
func NewRouter(cfg *config.Config, svc *service.PreviewService) *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(securityHeadersMiddleware(cfg.CORSAllowOrigin))

	h := &Handler{cfg: cfg, svc: svc}
	authMW := security.AuthMiddleware(cfg.APISecret)

	// Health check (checks Go + internal Gotenberg)
	r.GET("/healthz", h.handleHealthz)

	base := r.Group(cfg.CtxPath)
	if cfg.CtxPath != "" {
		base.GET("/healthz", h.handleHealthz)
	}

	// kkFileView compatible URL entry
	base.GET("/onlinePreview", authMW, h.handleOnlinePreview)

	v1 := base.Group("/api/v1")
	{
		v1.GET("/config", h.handlePublicConfig)
		v1.POST("/upload/check", authMW, h.handleUploadCheck)
		v1.POST("/upload", authMW, h.handleUpload)
		v1.GET("/preview/:id/meta", h.handleGetMeta)
		v1.GET("/file/:id/raw", h.handleServeRaw)
		v1.GET("/file/:id/pdf", h.handleServePDF)
		v1.GET("/file/:id/ocr", h.handleGetOCR)
		v1.POST("/file/:id/ocr", h.handleStartOCR)
		v1.GET("/archive/:id/tree", h.handleArchiveTree)
		v1.POST("/archive/:id/extract", h.handleArchiveExtract)
	}

	// Serve embedded Vue 3 SPA with History API fallback
	mountSPA(r, cfg.CtxPath)

	return r
}

func (h *Handler) handlePublicConfig(c *gin.Context) {
	c.JSON(http.StatusOK, model.PublicConfig{
		EnableUploadUI:  h.cfg.EnableUploadUI,
		MaxUploadSizeMB: h.cfg.MaxUploadSizeMB,
		EnableDWGPlugin: h.cfg.EnableDWGPlugin,
		OCRAvailable:    h.svc.OCRAvailable(),
	})
}

func (h *Handler) handleHealthz(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()

	if err := h.svc.CheckGotenbergHealth(ctx); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"status":    "degraded",
			"gotenberg": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})
}

func securityHeadersMiddleware(corsOrigin string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "no-referrer")
		if corsOrigin != "" {
			c.Header("Access-Control-Allow-Origin", corsOrigin)
			c.Header("Access-Control-Allow-Headers", "Content-Type, X-API-Key, X-Timestamp, X-Signature, Range")
			c.Header("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			c.Header("Access-Control-Expose-Headers", "Accept-Ranges, Content-Length, Content-Range, Content-Disposition")
			if c.Request.Method == http.MethodOptions {
				c.AbortWithStatus(http.StatusNoContent)
				return
			}
		}
		c.Next()
	}
}

func mountSPA(r *gin.Engine, ctxPath string) {
	sub, err := distFS()
	if err != nil {
		return
	}
	fileServer := http.FileServer(http.FS(sub))

	r.NoRoute(func(c *gin.Context) {
		reqPath := c.Request.URL.Path
		if ctxPath != "" {
			if reqPath != ctxPath && !strings.HasPrefix(reqPath, ctxPath+"/") {
				c.Status(http.StatusNotFound)
				return
			}
			reqPath = strings.TrimPrefix(reqPath, ctxPath)
			if reqPath == "" {
				reqPath = "/"
			}
		}

		if strings.HasPrefix(reqPath, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"error": "api endpoint not found"})
			return
		}

		clean := strings.TrimPrefix(path.Clean(reqPath), "/")
		if clean != "" && clean != "." {
			if f, err := sub.Open(clean); err == nil {
				info, statErr := f.Stat()
				_ = f.Close()
				if statErr == nil && !info.IsDir() {
					// Hashed Vite assets can be cached aggressively
					if strings.HasPrefix(clean, "assets/") {
						c.Header("Cache-Control", "public, max-age=31536000, immutable")
					}
					req := c.Request.Clone(c.Request.Context())
					u := *c.Request.URL
					u.Path = "/" + clean
					req.URL = &u
					fileServer.ServeHTTP(c.Writer, req)
					return
				}
			}
		}

		// History API fallback: serve index.html
		idx, err := sub.Open("index.html")
		if err != nil {
			c.String(http.StatusNotFound, "Frontend bundle not built. Run `make build-web`.")
			return
		}
		defer idx.Close()
		data, err := io.ReadAll(idx)
		if err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		inject := `<base href="` + html.EscapeString(ctxPath+"/") + `"><script>window.__CTX_PATH__=` + strconv.Quote(ctxPath) + `;</script>`
		if bytes.Contains(data, []byte("<head>")) {
			data = bytes.Replace(data, []byte("<head>"), []byte("<head>"+inject), 1)
		} else {
			data = bytes.Replace(data, []byte("</head>"), []byte(inject+"</head>"), 1)
		}
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "text/html; charset=utf-8", data)
	})
}

var _ fs.FS // keep import explicit
