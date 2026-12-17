package model

import "time"

// PreviewMode identifies which frontend renderer handles a file.
type PreviewMode string

const (
	ModePDF         PreviewMode = "pdf"
	ModeDocx        PreviewMode = "docx"
	ModeOfficePDF   PreviewMode = "office_pdf"
	ModeExcel       PreviewMode = "excel"
	ModeImage       PreviewMode = "image"
	ModeTIFF        PreviewMode = "tiff"
	ModePSD         PreviewMode = "psd"
	ModeHEIC        PreviewMode = "heic"
	ModeSVG         PreviewMode = "svg"
	ModeHTML        PreviewMode = "html"
	ModeCode        PreviewMode = "code"
	ModeMarkdown    PreviewMode = "markdown"
	ModeArchive     PreviewMode = "archive"
	ModeMedia       PreviewMode = "media"
	ModeOFD         PreviewMode = "ofd"
	ModeEmail       PreviewMode = "email"
	ModeEpub        PreviewMode = "epub"
	Mode3D          PreviewMode = "3d"
	ModeCAD         PreviewMode = "cad"
	ModeMindMap     PreviewMode = "mindmap"
	ModeBPMN        PreviewMode = "bpmn"
	ModeUnsupported PreviewMode = "unsupported"
)

// FileMeta is persisted as lightweight JSON in /data/cache/meta/{id}.json.
type FileMeta struct {
	ID            string      `json:"id"`
	SHA256        string      `json:"sha256"`
	Filename      string      `json:"filename"`
	Size          int64       `json:"size"`
	MIME          string      `json:"mime"`
	Mode          PreviewMode `json:"mode"`
	CanConvertPDF bool        `json:"canConvertPdf"`
	Watermark     string      `json:"watermark,omitempty"`
	Status        string      `json:"status"`
	CreatedAt     time.Time   `json:"createdAt"`
	ExpiresAt     time.Time   `json:"expiresAt"`
}

// UploadResponse is returned by /api/v1/upload and /api/v1/archive/:id/extract.
type UploadResponse struct {
	ID            string      `json:"id"`
	Filename      string      `json:"filename"`
	Size          int64       `json:"size"`
	MIME          string      `json:"mime"`
	Mode          PreviewMode `json:"mode"`
	CanConvertPDF bool        `json:"canConvertPdf"`
	Watermark     string      `json:"watermark,omitempty"`
	PreviewURL    string      `json:"previewUrl"`
}

// UploadCheckRequest checks whether a file matching SHA-256 and size is already cached.
type UploadCheckRequest struct {
	SHA256    string `json:"sha256" binding:"required"`
	Size      int64  `json:"size"`
	Filename  string `json:"filename"`
	Watermark string `json:"watermark"`
}

// UploadCheckResponse reports whether an instant-upload cache hit occurred.
type UploadCheckResponse struct {
	Hit  bool            `json:"hit"`
	File *UploadResponse `json:"file,omitempty"`
}

// ArchiveNode represents a file or directory inside a compressed archive.
type ArchiveNode struct {
	Name     string         `json:"name"`
	Path     string         `json:"path"`
	IsDir    bool           `json:"isDir"`
	Size     int64          `json:"size"`
	Ext      string         `json:"ext,omitempty"`
	Children []*ArchiveNode `json:"children,omitempty"`
}

// ArchiveTreeResponse wraps the root nodes of an archive.
type ArchiveTreeResponse struct {
	Entries []*ArchiveNode `json:"entries"`
}

// ExtractRequest specifies a single entry path to extract from an archive.
type ExtractRequest struct {
	Path string `json:"path" binding:"required"`
}

// PublicConfig exposes non-sensitive UI feature flags to the frontend.
type PublicConfig struct {
	EnableUploadUI  bool  `json:"enableUploadUi"`
	MaxUploadSizeMB int64 `json:"maxUploadSizeMb"`
	EnableDWGPlugin bool  `json:"enableDwgPlugin"`
}
