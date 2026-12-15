package security

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"unicode"
)

var ErrUnsafePath = errors.New("unsafe file path")

// SanitizeFilename strips directory prefixes, control characters, and unsafe symbols.
func SanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	base := path.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == "/" || base == ".." {
		return "file"
	}
	var b strings.Builder
	b.Grow(len(base))
	for _, r := range base {
		if r == 0 || unicode.IsControl(r) || r == '/' || r == '\\' {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "file"
	}
	// Limit filename length to prevent filesystem errors
	if len(cleaned) > 200 {
		ext := filepath.Ext(cleaned)
		if len(ext) > 20 {
			ext = ""
		}
		cleaned = cleaned[:200-len(ext)] + ext
	}
	return cleaned
}

// CleanArchiveEntryPath validates and normalizes an archive entry path against ZipSlip.
func CleanArchiveEntryPath(entryPath string) (string, error) {
	if strings.ContainsRune(entryPath, 0) {
		return "", fmt.Errorf("%w: null byte", ErrUnsafePath)
	}
	if strings.Contains(entryPath, "\\") {
		return "", fmt.Errorf("%w: backslash not allowed", ErrUnsafePath)
	}
	trimmed := strings.TrimSpace(entryPath)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty path", ErrUnsafePath)
	}
	if strings.HasPrefix(trimmed, "/") {
		return "", fmt.Errorf("%w: absolute path not allowed", ErrUnsafePath)
	}
	// Reject raw .. segments before cleaning
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == ".." {
			return "", fmt.Errorf("%w: path traversal detected", ErrUnsafePath)
		}
	}
	cleaned := path.Clean(trimmed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: invalid normalized path", ErrUnsafePath)
	}
	return cleaned, nil
}

// ContentDispositionInline constructs an RFC 5987 safe inline Content-Disposition header.
func ContentDispositionInline(filename string) string {
	safe := SanitizeFilename(filename)
	asciiFallback := make([]rune, 0, len(safe))
	for _, r := range safe {
		if r >= 0x20 && r <= 0x7e && r != '"' && r != '\\' && r != ';' {
			asciiFallback = append(asciiFallback, r)
		} else {
			asciiFallback = append(asciiFallback, '_')
		}
	}
	encoded := url.PathEscape(safe)
	return fmt.Sprintf(`inline; filename="%s"; filename*=UTF-8''%s`, string(asciiFallback), encoded)
}
