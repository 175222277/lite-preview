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

// HighlightOptions configures default client-side search & highlight behavior on preview load.
type HighlightOptions struct {
	Highlight       string `json:"highlight,omitempty"`
	HighlightAll    *bool  `json:"highlightAll,omitempty"`
	CaseSensitive   *bool  `json:"caseSensitive,omitempty"`
	MatchDiacritics *bool  `json:"matchDiacritics,omitempty"`
	WholeWord       *bool  `json:"wholeWord,omitempty"`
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
	Highlight     string      `json:"highlight,omitempty"`
	PreviewURL    string      `json:"previewUrl"`
}

// UploadCheckRequest checks whether a file matching SHA-256 and size is already cached.
type UploadCheckRequest struct {
	SHA256    string `json:"sha256" binding:"required"`
	Size      int64  `json:"size"`
	Filename  string `json:"filename"`
	Watermark string `json:"watermark"`
	HighlightOptions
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
	OCRAvailable    bool  `json:"ocrAvailable"`
}

// OCRWord represents a recognized word/token with normalized [0..1] page coordinates
// and UTF-16/rune-compatible offsets into OCRPageResult.Text (stored as UTF-16 code unit offsets for JS).
type OCRWord struct {
	Text  string  `json:"text"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Start int     `json:"start"`
	End   int     `json:"end"`
}

// OCRPageResult stores OCR text and normalized bounding boxes for a single PDF page.
type OCRPageResult struct {
	PageNum int       `json:"pageNum"`
	Width   int       `json:"width"`
	Height  int       `json:"height"`
	Text    string    `json:"text"`
	Words   []OCRWord `json:"words"`
}

// OCRJobStatus describes the current state and incremental recognized pages for a PDF OCR job.
type OCRJobStatus struct {
	Available      bool            `json:"available"`
	Status         string          `json:"status"`
	TotalPages     int             `json:"totalPages"`
	CompletedPages int             `json:"completedPages"`
	Error          string          `json:"error,omitempty"`
	Pages          []OCRPageResult `json:"pages,omitempty"`
}
