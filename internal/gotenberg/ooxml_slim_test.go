package gotenberg

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func buildAnimatedGIF(t *testing.T, width, height, frames int) []byte {
	t.Helper()
	pal := color.Palette{
		color.RGBA{R: 255, G: 0, B: 0, A: 255},
		color.RGBA{R: 0, G: 255, B: 0, A: 255},
		color.RGBA{R: 0, G: 0, B: 255, A: 255},
		color.RGBA{R: 255, G: 255, B: 255, A: 255},
	}
	anim := &gif.GIF{}
	for f := 0; f < frames; f++ {
		img := image.NewPaletted(image.Rect(0, 0, width, height), pal)
		// Fill with varied non-trivial pattern so LZW doesn't collapse to a few bytes.
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				img.SetColorIndex(x, y, uint8((x*7+y*13+f*31+((x*y)>>4))%4))
			}
		}
		anim.Image = append(anim.Image, img)
		anim.Delay = append(anim.Delay, 10)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, anim); err != nil {
		t.Fatalf("encode animated gif: %v", err)
	}
	return buf.Bytes()
}

func TestSlimOOXMLForPreview(t *testing.T) {
	tmp := t.TempDir()
	rawPath := filepath.Join(tmp, "sample.pptx")

	animGIF := buildAnimatedGIF(t, 400, 300, 12)
	if len(animGIF) <= gifFlattenThresholdBytes {
		t.Fatalf("test setup error: expected animated gif > %d bytes, got %d", gifFlattenThresholdBytes, len(animGIF))
	}
	fakeVideo := bytes.Repeat([]byte("MP4VIDEO"), 32*1024) // 256 KB
	fakeSlide := []byte("<p:sld>hello</p:sld>")
	fakePoster := []byte("\x89PNG\r\n\x1a\nposterdata")

	f, err := os.Create(rawPath)
	if err != nil {
		t.Fatalf("create sample pptx: %v", err)
	}
	zw := zip.NewWriter(f)
	writeEntry := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	writeEntry("ppt/slides/slide1.xml", fakeSlide)
	writeEntry("ppt/media/media1.mp4", fakeVideo)
	writeEntry("ppt/media/anim.GIF", animGIF)
	writeEntry("ppt/media/poster.png", fakePoster)
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	_ = f.Close()

	slimPath, cleanup, slimmed := SlimOOXMLForPreview(rawPath, "sample.pptx", tmp, 200)
	defer cleanup()

	if !slimmed {
		t.Fatalf("expected slimmed=true")
	}
	if slimPath == rawPath {
		t.Fatalf("expected new temp file path, got rawPath")
	}

	zr, err := zip.OpenReader(slimPath)
	if err != nil {
		t.Fatalf("open slimmed zip: %v", err)
	}
	defer zr.Close()

	entries := map[string][]byte{}
	for _, zf := range zr.File {
		rc, err := zf.Open()
		if err != nil {
			t.Fatalf("open entry %s: %v", zf.Name, err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read entry %s: %v", zf.Name, err)
		}
		entries[zf.Name] = data
	}

	if !bytes.Equal(entries["ppt/slides/slide1.xml"], fakeSlide) {
		t.Fatalf("slide XML modified unexpectedly")
	}
	if !bytes.Equal(entries["ppt/media/poster.png"], fakePoster) {
		t.Fatalf("poster PNG modified unexpectedly")
	}
	if len(entries["ppt/media/media1.mp4"]) != 0 {
		t.Fatalf("expected stripped video to be 0 bytes, got %d", len(entries["ppt/media/media1.mp4"]))
	}

	gifData := entries["ppt/media/anim.GIF"]
	decoded, err := gif.DecodeAll(bytes.NewReader(gifData))
	if err != nil {
		t.Fatalf("decode flattened gif: %v", err)
	}
	if len(decoded.Image) != 1 {
		t.Fatalf("expected 1 static frame, got %d", len(decoded.Image))
	}
	bounds := decoded.Image[0].Bounds()
	if bounds.Dx() > 200 || bounds.Dy() > 200 {
		t.Fatalf("expected downscaled gif <=200px, got %dx%d", bounds.Dx(), bounds.Dy())
	}
	if len(gifData) >= len(animGIF) {
		t.Fatalf("expected flattened gif (%d) smaller than animated gif (%d)", len(gifData), len(animGIF))
	}
}

func TestSlimOOXMLSkipsCleanOrNonZipFiles(t *testing.T) {
	tmp := t.TempDir()

	// Non-ZIP (e.g. encrypted OOXML) should pass through untouched.
	encPath := filepath.Join(tmp, "encrypted.pptx")
	_ = os.WriteFile(encPath, []byte("not a zip file"), 0o644)
	out, cleanup, slimmed := SlimOOXMLForPreview(encPath, "encrypted.pptx", tmp, 1280)
	defer cleanup()
	if slimmed || out != encPath {
		t.Fatalf("expected encrypted pptx to pass through untouched")
	}

	// Clean PPTX without videos or large GIFs should pass through untouched.
	cleanPath := filepath.Join(tmp, "clean.pptx")
	f, _ := os.Create(cleanPath)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("ppt/slides/slide1.xml")
	_, _ = w.Write([]byte("<p:sld/>"))
	_ = zw.Close()
	_ = f.Close()

	out2, cleanup2, slimmed2 := SlimOOXMLForPreview(cleanPath, "clean.pptx", tmp, 1280)
	defer cleanup2()
	if slimmed2 || out2 != cleanPath {
		t.Fatalf("expected clean pptx to pass through untouched")
	}
}

func TestSlimRealLargePPTXIfPresent(t *testing.T) {
	realPath := filepath.Join("..", "..", "test-docs", "AI智能体时代-V3.2.2-精简-20260618.pptx")
	origInfo, err := os.Stat(realPath)
	if err != nil {
		t.Skip("real large PPTX fixture not present")
	}

	tmp := t.TempDir()
	start := time.Now()
	slimPath, cleanup, slimmed := SlimOOXMLForPreview(realPath, filepath.Base(realPath), tmp, 1280)
	defer cleanup()
	elapsed := time.Since(start)

	if !slimmed {
		t.Fatalf("expected real large PPTX to be slimmed")
	}
	slimInfo, err := os.Stat(slimPath)
	if err != nil {
		t.Fatalf("stat slimmed pptx: %v", err)
	}
	t.Logf("Real PPTX slimmed in %v: %.2f MB -> %.2f MB",
		elapsed,
		float64(origInfo.Size())/(1024*1024),
		float64(slimInfo.Size())/(1024*1024),
	)
	if slimInfo.Size() >= origInfo.Size()/2 {
		t.Fatalf("expected >50%% size reduction, got %.2f MB -> %.2f MB",
			float64(origInfo.Size())/(1024*1024),
			float64(slimInfo.Size())/(1024*1024),
		)
	}

	// Verify the slimmed archive is a valid ZIP and all GIFs inside are now single-frame.
	zr, err := zip.OpenReader(slimPath)
	if err != nil {
		t.Fatalf("open slimmed real pptx: %v", err)
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if filepath.Ext(zf.Name) == ".GIF" || filepath.Ext(zf.Name) == ".gif" {
			rc, err := zf.Open()
			if err != nil {
				t.Fatalf("open gif %s: %v", zf.Name, err)
			}
			g, err := gif.DecodeAll(rc)
			_ = rc.Close()
			if err != nil {
				t.Fatalf("decode flattened gif %s: %v", zf.Name, err)
			}
			if len(g.Image) != 1 {
				t.Fatalf("expected %s to have 1 frame, got %d", zf.Name, len(g.Image))
			}
			t.Logf("  %s: %d KB, %dx%d, 1 frame", zf.Name, zf.UncompressedSize64/1024, g.Image[0].Bounds().Dx(), g.Image[0].Bounds().Dy())
		}
	}
}
