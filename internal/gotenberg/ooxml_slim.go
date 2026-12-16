package gotenberg

import (
	"archive/zip"
	"bytes"
	"image"
	"image/gif"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const gifFlattenThresholdBytes = 128 * 1024 // 128 KB

var ooxmlExts = map[string]bool{
	".pptx": true,
	".ppsx": true,
	".potx": true,
	".docx": true,
	".dotx": true,
	".xlsx": true,
}

var avMediaExts = map[string]bool{
	".mp4": true, ".mov": true, ".avi": true, ".wmv": true,
	".m4v": true, ".webm": true, ".mkv": true, ".flv": true,
	".mpg": true, ".mpeg": true, ".3gp": true,
	".mp3": true, ".wav": true, ".m4a": true, ".wma": true,
	".ogg": true, ".aac": true, ".flac": true,
}

// SlimOOXMLForPreview creates a temporary slimmed copy of an OOXML archive (.pptx/.docx/.xlsx)
// optimized for LibreOffice PDF export without modifying the original raw file:
//  1. Replaces embedded audio/video streams in */media/* with 0-byte entries (PDF export is
//     static and renders the slide's poster image instead).
//  2. Flattens large/animated GIFs (>128 KB) in */media/* to their first frame (and optionally
//     downscales to maxGifDim). Gotenberg's downscaleImagesTo skips GIFs, whereas LibreOffice
//     decodes every animation frame into uncompressed RGBA RAM.
//
// All untouched ZIP entries are copied raw (no decompression/recompression). If no optimization
// applies or any error occurs, it returns rawPath unchanged with a no-op cleanup.
func SlimOOXMLForPreview(rawPath, filename, tmpDir string, maxGifDim int) (string, func(), bool) {
	noop := func() {}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	if !ooxmlExts[ext] {
		return rawPath, noop, false
	}

	zr, err := zip.OpenReader(rawPath)
	if err != nil {
		// Encrypted OOXML (OLE2 CFB) or non-ZIP: pass through untouched.
		return rawPath, noop, false
	}
	defer zr.Close()

	// Fast central-directory scan (zero decompression) to decide if slimming is worthwhile.
	var needsSlim bool
	for _, f := range zr.File {
		if isStripMediaEntry(f) || isLargeGIFEntry(f) {
			needsSlim = true
			break
		}
	}
	if !needsSlim {
		return rawPath, noop, false
	}

	if tmpDir == "" {
		tmpDir = os.TempDir()
	}
	tmpFile, err := os.CreateTemp(tmpDir, "ooxml-slim-*"+ext)
	if err != nil {
		slog.Warn("ooxml slim create temp failed", "err", err)
		return rawPath, noop, false
	}
	tmpPath := tmpFile.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }

	zw := zip.NewWriter(tmpFile)
	var (
		strippedAV  int
		flattenedGF int
		savedBytes  int64
	)

	for _, f := range zr.File {
		switch {
		case isStripMediaEntry(f):
			hdr := f.FileHeader
			hdr.Method = zip.Store
			hdr.CompressedSize64 = 0
			hdr.UncompressedSize64 = 0
			if _, err := zw.CreateHeader(&hdr); err != nil {
				_ = zw.Close()
				_ = tmpFile.Close()
				cleanup()
				return rawPath, noop, false
			}
			strippedAV++
			savedBytes += int64(f.CompressedSize64)

		case isLargeGIFEntry(f):
			data, ok := flattenGIFFirstFrame(f, maxGifDim)
			if !ok {
				if err := zw.Copy(f); err != nil {
					_ = zw.Close()
					_ = tmpFile.Close()
					cleanup()
					return rawPath, noop, false
				}
				continue
			}
			hdr := f.FileHeader
			hdr.Method = zip.Store
			hdr.CompressedSize64 = 0
			hdr.UncompressedSize64 = 0
			w, err := zw.CreateHeader(&hdr)
			if err != nil {
				_ = zw.Close()
				_ = tmpFile.Close()
				cleanup()
				return rawPath, noop, false
			}
			if _, err := w.Write(data); err != nil {
				_ = zw.Close()
				_ = tmpFile.Close()
				cleanup()
				return rawPath, noop, false
			}
			flattenedGF++
			if diff := int64(f.CompressedSize64) - int64(len(data)); diff > 0 {
				savedBytes += diff
			}

		default:
			if err := zw.Copy(f); err != nil {
				_ = zw.Close()
				_ = tmpFile.Close()
				cleanup()
				return rawPath, noop, false
			}
		}
	}

	if err := zw.Close(); err != nil {
		_ = tmpFile.Close()
		cleanup()
		return rawPath, noop, false
	}
	if err := tmpFile.Close(); err != nil {
		cleanup()
		return rawPath, noop, false
	}

	slog.Info("slimmed OOXML for PDF preview",
		"filename", filename,
		"strippedAV", strippedAV,
		"flattenedGIFs", flattenedGF,
		"savedMB", float64(savedBytes)/(1024*1024),
	)
	return tmpPath, cleanup, true
}

func isMediaPath(zipName string) bool {
	lower := strings.ToLower(strings.TrimPrefix(zipName, "./"))
	return strings.Contains(lower, "/media/") || strings.HasPrefix(lower, "media/")
}

func isStripMediaEntry(f *zip.File) bool {
	if f.FileInfo().IsDir() || f.UncompressedSize64 == 0 {
		return false
	}
	if !isMediaPath(f.Name) {
		return false
	}
	return avMediaExts[strings.ToLower(path.Ext(f.Name))]
}

func isLargeGIFEntry(f *zip.File) bool {
	if f.FileInfo().IsDir() || f.UncompressedSize64 <= gifFlattenThresholdBytes {
		return false
	}
	if !isMediaPath(f.Name) {
		return false
	}
	return strings.ToLower(path.Ext(f.Name)) == ".gif"
}

func flattenGIFFirstFrame(f *zip.File, maxDim int) ([]byte, bool) {
	rc, err := f.Open()
	if err != nil {
		return nil, false
	}
	defer rc.Close()

	// gif.Decode reads ONLY the first frame (unlike gif.DecodeAll), keeping memory low.
	img, err := gif.Decode(rc)
	if err != nil || img == nil {
		return nil, false
	}
	// Drain remaining stream cleanly is unnecessary; rc.Close() handles it.
	if maxDim > 0 {
		img = downscaleImageIfNeeded(img, maxDim)
	}

	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		return nil, false
	}
	// Only replace if the flattened GIF is actually smaller than original.
	if uint64(buf.Len()) >= f.UncompressedSize64 {
		return nil, false
	}
	return buf.Bytes(), true
}

func downscaleImageIfNeeded(src image.Image, maxDim int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || (sw <= maxDim && sh <= maxDim) {
		return src
	}

	var dw, dh int
	if sw >= sh {
		dw = maxDim
		dh = max(1, (sh*maxDim+sw/2)/sw)
	} else {
		dh = maxDim
		dw = max(1, (sw*maxDim+sh/2)/sh)
	}

	// Fast path for paletted GIF frames: preserve exact palette (including transparency index)
	// and skip expensive color quantization during gif.Encode.
	if pal, ok := src.(*image.Paletted); ok {
		dst := image.NewPaletted(image.Rect(0, 0, dw, dh), pal.Palette)
		for y := 0; y < dh; y++ {
			sy := b.Min.Y + (y*sh)/dh
			srcRow := (sy - pal.Rect.Min.Y) * pal.Stride
			dstRow := y * dst.Stride
			for x := 0; x < dw; x++ {
				sx := b.Min.X + (x*sw)/dw
				dst.Pix[dstRow+x] = pal.Pix[srcRow+(sx-pal.Rect.Min.X)]
			}
		}
		return dst
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := b.Min.Y + (y*sh)/dh
		for x := 0; x < dw; x++ {
			sx := b.Min.X + (x*sw)/dw
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}
