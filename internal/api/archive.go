package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"lite-preview/internal/archive"
	"lite-preview/internal/cache"
	"lite-preview/internal/model"
	"lite-preview/internal/security"
)

// handleArchiveTree serves GET /api/v1/archive/:id/tree.
func (h *Handler) handleArchiveTree(c *gin.Context) {
	id := c.Param("id")
	entries, err := h.svc.GetArchiveTree(c.Request.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, cache.ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "archive not found or expired"})
		case errors.Is(err, archive.ErrTooManyEntries),
			errors.Is(err, archive.ErrEntryTooLarge),
			errors.Is(err, archive.ErrTotalTooLarge):
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "failed to inspect archive: " + err.Error()})
		}
		return
	}
	if entries == nil {
		entries = []*model.ArchiveNode{}
	}
	c.JSON(http.StatusOK, model.ArchiveTreeResponse{Entries: entries})
}

// handleArchiveExtract serves POST /api/v1/archive/:id/extract.
func (h *Handler) handleArchiveExtract(c *gin.Context) {
	id := c.Param("id")
	var req model.ExtractRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing required field 'path'"})
		return
	}

	meta, err := h.svc.ExtractArchiveEntry(c.Request.Context(), id, req.Path)
	if err != nil {
		switch {
		case errors.Is(err, security.ErrUnsafePath):
			c.JSON(http.StatusBadRequest, gin.H{"error": "unsafe archive entry path rejected"})
		case errors.Is(err, cache.ErrNotFound), errors.Is(err, archive.ErrEntryNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "archive or entry not found"})
		case errors.Is(err, archive.ErrEntryIsDir):
			c.JSON(http.StatusBadRequest, gin.H{"error": "cannot preview a directory entry"})
		case errors.Is(err, cache.ErrFileTooLarge), errors.Is(err, archive.ErrEntryTooLarge):
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "archive entry exceeds maximum allowed size"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to extract archive entry: " + err.Error()})
		}
		return
	}

	c.JSON(http.StatusOK, toUploadResponse(meta, h.cfg.CtxPath))
}
