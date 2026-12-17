package detector

import (
	"archive/zip"
	"path/filepath"
	"strings"

	"github.com/gabriel-vasile/mimetype"

	"lite-preview/internal/model"
)

func init() {
	// Allow mimetype to inspect up to 1MB for formats with deeper signatures (e.g. Office/ZIP).
	mimetype.SetLimit(1024 * 1024)
}

// Result holds the detected real MIME type and unified preview mode.
type Result struct {
	MIME          string
	Mode          model.PreviewMode
	CanConvertPDF bool
}

// Detector inspects file magic bytes, extension, and ZIP sub-types.
type Detector struct {
	EnableDWG bool
}

// New creates a Detector with optional DWG plugin support.
func New(enableDWG bool) *Detector {
	return &Detector{EnableDWG: enableDWG}
}

var blockedExecMIMEs = map[string]bool{
	"application/x-executable":                       true,
	"application/x-mach-binary":                      true,
	"application/x-dosexec":                          true,
	"application/x-elf":                              true,
	"application/x-sharedlib":                        true,
	"application/vnd.microsoft.portable-executable":  true,
	"application/x-msdownload":                       true,
	"application/x-object":                           true,
}

var officePDFExts = map[string]bool{
	".doc": true, ".docx": true, ".dotx": true,
	".ppt": true, ".pptx": true,
	".odt": true, ".odp": true, ".rtf": true,
	".vsd": true, ".vsdx": true,
	".wmf": true, ".emf": true, ".eps": true,
}

var excelExts = map[string]bool{
	".xls": true, ".xlsx": true, ".csv": true, ".ods": true,
}

var regularImageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true,
	".webp": true, ".bmp": true, ".ico": true,
}

var archiveExts = map[string]bool{
	".zip": true, ".tar": true, ".gz": true, ".tgz": true,
	".rar": true, ".7z": true, ".jar": true,
}

var mediaExts = map[string]bool{
	".mp4": true, ".webm": true, ".mp3": true, ".wav": true,
	".ogg": true, ".flv": true, ".ts": true, ".m3u8": true,
}

var model3DExts = map[string]bool{
	".obj": true, ".stl": true, ".gltf": true, ".glb": true,
	".fbx": true, ".3ds": true, ".step": true, ".stp": true,
	".iges": true, ".igs": true, ".ifc": true,
}

var codeExts = map[string]bool{
	".txt": true, ".log": true, ".json": true, ".jsonl": true,
	".xml": true, ".yaml": true, ".yml": true, ".toml": true,
	".ini": true, ".conf": true, ".cfg": true, ".env": true,
	".sql": true, ".go": true, ".java": true, ".kt": true,
	".py": true, ".js": true, ".mjs": true, ".cjs": true,
	".ts": true, ".tsx": true, ".jsx": true, ".vue": true,
	".css": true, ".scss": true, ".less": true,
	".sh": true, ".bash": true, ".zsh": true, ".ps1": true,
	".c": true, ".h": true, ".cpp": true, ".hpp": true, ".cc": true,
	".rs": true, ".rb": true, ".php": true, ".swift": true,
	".dockerfile": true, ".makefile": true, ".gitignore": true,
	".properties": true, ".graphql": true, ".proto": true, ".diff": true, ".patch": true,
}

// DetectFile inspects an on-disk file together with its original filename.
func (d *Detector) DetectFile(filePath, filename string) Result {
	mtype, err := mimetype.DetectFile(filePath)
	mimeStr := "application/octet-stream"
	if err == nil && mtype != nil {
		mimeStr = normalizeMIME(mtype.String())
	}
	return d.classify(filePath, filename, mimeStr, mtype)
}

// DetectBytes inspects in-memory header bytes together with its original filename.
func (d *Detector) DetectBytes(header []byte, filename string) Result {
	mtype := mimetype.Detect(header)
	mimeStr := "application/octet-stream"
	if mtype != nil {
		mimeStr = normalizeMIME(mtype.String())
	}
	return d.classify("", filename, mimeStr, mtype)
}

func (d *Detector) classify(filePath, filename, mimeStr string, mtype *mimetype.MIME) Result {
	ext := extractExt(filename)

	// 1. Security block: executable binaries
	if blockedExecMIMEs[mimeStr] {
		return Result{MIME: mimeStr, Mode: model.ModeUnsupported}
	}

	// 2. Explicit non-supported v1 formats (DICOM, Flash, legacy video)
	if ext == ".dcm" || ext == ".swf" || ext == ".rmvb" || ext == ".wmv" || ext == ".avi" {
		return Result{MIME: mimeStr, Mode: model.ModeUnsupported}
	}

	// 3. Direct MIME matches for Office & EPUB & PDF
	switch mimeStr {
	case "application/pdf":
		return Result{MIME: mimeStr, Mode: model.ModePDF}
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.template":
		return Result{MIME: mimeStr, Mode: model.ModeDocx, CanConvertPDF: true}
	case "application/vnd.openxmlformats-officedocument.presentationml.presentation",
		"application/vnd.oasis.opendocument.text",
		"application/vnd.oasis.opendocument.presentation",
		"application/msword",
		"application/vnd.ms-powerpoint",
		"text/rtf", "application/rtf",
		"application/vnd.visio",
		"application/vnd.ms-visio.drawing.main+xml",
		"image/wmf", "image/emf", "application/postscript":
		return Result{MIME: mimeStr, Mode: model.ModeOfficePDF, CanConvertPDF: true}
	case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"application/vnd.ms-excel",
		"application/vnd.oasis.opendocument.spreadsheet":
		return Result{MIME: mimeStr, Mode: model.ModeExcel, CanConvertPDF: true}
	case "application/epub+zip":
		return Result{MIME: mimeStr, Mode: model.ModeEpub}
	case "image/svg+xml":
		return Result{MIME: mimeStr, Mode: model.ModeSVG}
	case "image/tiff":
		return Result{MIME: mimeStr, Mode: model.ModeTIFF}
	case "image/vnd.adobe.photoshop", "application/x-photoshop":
		return Result{MIME: mimeStr, Mode: model.ModePSD, CanConvertPDF: true}
	case "image/heic", "image/heif", "image/heic-sequence", "image/heif-sequence":
		return Result{MIME: mimeStr, Mode: model.ModeHEIC}
	case "image/vnd.dwg", "application/acad", "application/x-acad":
		if d.EnableDWG {
			return Result{MIME: mimeStr, Mode: model.ModeCAD}
		}
		return Result{MIME: mimeStr, Mode: model.ModeUnsupported}
	case "image/vnd.dxf", "application/dxf":
		return Result{MIME: mimeStr, Mode: model.ModeCAD}
	}

	// 4. ZIP container sub-type inspection
	if isZipMIME(mimeStr, mtype) {
		return d.classifyZip(filePath, ext, mimeStr)
	}

	// 5. Regular raster images
	if strings.HasPrefix(mimeStr, "image/") && !strings.Contains(mimeStr, "svg") {
		if ext == ".tif" || ext == ".tiff" {
			return Result{MIME: mimeStr, Mode: model.ModeTIFF}
		}
		if ext == ".psd" {
			return Result{MIME: mimeStr, Mode: model.ModePSD, CanConvertPDF: true}
		}
		if ext == ".heic" || ext == ".heif" {
			return Result{MIME: mimeStr, Mode: model.ModeHEIC}
		}
		return Result{MIME: mimeStr, Mode: model.ModeImage}
	}

	// 6. Extension-based routing for formats whose MIME is generic or specialized
	switch {
	case ext == ".pdf":
		return Result{MIME: mimeStr, Mode: model.ModePDF}
	case officePDFExts[ext]:
		return Result{MIME: mimeStr, Mode: model.ModeOfficePDF, CanConvertPDF: true}
	case excelExts[ext]:
		return Result{MIME: mimeStr, Mode: model.ModeExcel, CanConvertPDF: true}
	case ext == ".svg":
		return Result{MIME: "image/svg+xml", Mode: model.ModeSVG}
	case ext == ".html" || ext == ".htm" || (ext == "" && mimeStr == "text/html"):
		return Result{MIME: "text/html; charset=utf-8", Mode: model.ModeHTML}
	case ext == ".tif" || ext == ".tiff":
		return Result{MIME: mimeStr, Mode: model.ModeTIFF}
	case ext == ".psd":
		return Result{MIME: mimeStr, Mode: model.ModePSD, CanConvertPDF: true}
	case ext == ".heic" || ext == ".heif":
		return Result{MIME: mimeStr, Mode: model.ModeHEIC}
	case regularImageExts[ext]:
		return Result{MIME: mimeStr, Mode: model.ModeImage}
	case ext == ".ofd":
		return Result{MIME: mimeStr, Mode: model.ModeOFD}
	case ext == ".xmind":
		return Result{MIME: mimeStr, Mode: model.ModeMindMap}
	case ext == ".bpmn":
		return Result{MIME: mimeStr, Mode: model.ModeBPMN}
	case ext == ".eml" || ext == ".msg" || mimeStr == "message/rfc822" || mimeStr == "application/vnd.ms-outlook":
		return Result{MIME: mimeStr, Mode: model.ModeEmail}
	case ext == ".epub":
		return Result{MIME: mimeStr, Mode: model.ModeEpub}
	case model3DExts[ext]:
		return Result{MIME: mimeStr, Mode: model.Mode3D}
	case ext == ".dxf":
		return Result{MIME: mimeStr, Mode: model.ModeCAD}
	case ext == ".dwg":
		if d.EnableDWG {
			return Result{MIME: mimeStr, Mode: model.ModeCAD}
		}
		return Result{MIME: mimeStr, Mode: model.ModeUnsupported}
	case archiveExts[ext] || strings.HasSuffix(strings.ToLower(filename), ".tar.gz") ||
		mimeStr == "application/x-tar" || mimeStr == "application/gzip" ||
		mimeStr == "application/x-rar-compressed" || mimeStr == "application/vnd.rar" ||
		mimeStr == "application/x-7z-compressed":
		return Result{MIME: mimeStr, Mode: model.ModeArchive}
	case mediaExts[ext] || strings.HasPrefix(mimeStr, "video/") || strings.HasPrefix(mimeStr, "audio/"):
		return Result{MIME: mimeStr, Mode: model.ModeMedia}
	case ext == ".md" || ext == ".markdown":
		return Result{MIME: mimeStr, Mode: model.ModeMarkdown}
	case codeExts[ext]:
		return Result{MIME: mimeStr, Mode: model.ModeCode}
	}

	// 7. Plain text fallback (mimetype distinguishes text/* from binary)
	if isTextMIME(mimeStr, mtype) {
		return Result{MIME: mimeStr, Mode: model.ModeCode}
	}

	return Result{MIME: mimeStr, Mode: model.ModeUnsupported}
}

func (d *Detector) classifyZip(filePath, ext, mimeStr string) Result {
	switch ext {
	case ".ofd":
		if filePath == "" || zipContainsAny(filePath, "ofd.xml") {
			return Result{MIME: "application/ofd", Mode: model.ModeOFD}
		}
	case ".xmind":
		if filePath == "" || zipContainsAny(filePath, "content.json", "content.xml") {
			return Result{MIME: "application/vnd.xmind.workbook", Mode: model.ModeMindMap}
		}
	case ".vsdx":
		return Result{MIME: "application/vnd.ms-visio.drawing.main+xml", Mode: model.ModeOfficePDF, CanConvertPDF: true}
	case ".docx", ".dotx":
		return Result{MIME: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", Mode: model.ModeDocx, CanConvertPDF: true}
	case ".pptx", ".odt", ".odp":
		return Result{MIME: mimeStr, Mode: model.ModeOfficePDF, CanConvertPDF: true}
	case ".xlsx", ".ods":
		return Result{MIME: mimeStr, Mode: model.ModeExcel, CanConvertPDF: true}
	case ".epub":
		return Result{MIME: "application/epub+zip", Mode: model.ModeEpub}
	}
	return Result{MIME: mimeStr, Mode: model.ModeArchive}
}

func zipContainsAny(filePath string, targets ...string) bool {
	r, err := zip.OpenReader(filePath)
	if err != nil {
		return false
	}
	defer r.Close()
	for _, f := range r.File {
		name := strings.ToLower(strings.TrimPrefix(f.Name, "./"))
		for _, t := range targets {
			if name == t {
				return true
			}
		}
	}
	return false
}

func isZipMIME(mimeStr string, mtype *mimetype.MIME) bool {
	if mimeStr == "application/zip" || mimeStr == "application/java-archive" {
		return true
	}
	if mtype != nil {
		for p := mtype; p != nil; p = p.Parent() {
			if normalizeMIME(p.String()) == "application/zip" {
				return true
			}
		}
	}
	return false
}

func isTextMIME(mimeStr string, mtype *mimetype.MIME) bool {
	if strings.HasPrefix(mimeStr, "text/") || mimeStr == "application/json" || mimeStr == "application/xml" || mimeStr == "application/javascript" {
		return true
	}
	if mtype != nil {
		for p := mtype; p != nil; p = p.Parent() {
			if strings.HasPrefix(normalizeMIME(p.String()), "text/") {
				return true
			}
		}
	}
	return false
}

func normalizeMIME(s string) string {
	if idx := strings.Index(s, ";"); idx >= 0 {
		s = s[:idx]
	}
	return strings.ToLower(strings.TrimSpace(s))
}

func extractExt(filename string) string {
	lower := strings.ToLower(strings.TrimSpace(filename))
	if lower == "dockerfile" || strings.HasSuffix(lower, "/dockerfile") {
		return ".dockerfile"
	}
	if lower == "makefile" || strings.HasSuffix(lower, "/makefile") {
		return ".makefile"
	}
	return strings.ToLower(filepath.Ext(lower))
}
