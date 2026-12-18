package ocr

import (
	"context"
	"fmt"
	"testing"
	"unicode/utf16"
)

type fakeRunner struct {
	bins  map[string]bool
	pages int
	tsv   string
}

func (f *fakeRunner) LookPath(file string) (string, error) {
	if f.bins[file] {
		return "/usr/bin/" + file, nil
	}
	return "", fmt.Errorf("not found: %s", file)
}

func (f *fakeRunner) Run(_ context.Context, name string, _ ...string) ([]byte, error) {
	switch name {
	case "pdfinfo":
		return []byte(fmt.Sprintf("Title: Demo\nPages:          %d\n", f.pages)), nil
	case "pdftoppm":
		return nil, nil
	case "tesseract":
		return []byte(f.tsv), nil
	default:
		return nil, fmt.Errorf("unexpected command %s", name)
	}
}

func TestParseTesseractTSV_CJKAndLatin(t *testing.T) {
	tsv := "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext\n" +
		"1\t1\t0\t0\t0\t0\t0\t0\t1000\t2000\t-1\t\n" +
		"5\t1\t1\t1\t1\t1\t100\t200\t60\t30\t95\t人工\n" +
		"5\t1\t1\t1\t1\t2\t162\t200\t60\t30\t95\t智能\n" +
		"5\t1\t1\t1\t2\t1\t100\t260\t80\t30\t96\tHello\n" +
		"5\t1\t1\t1\t2\t2\t190\t260\t90\t30\t94\tWorld\n"

	res := ParseTesseractTSV(tsv, 1, 0, 0)
	if res.Width != 1000 || res.Height != 2000 {
		t.Fatalf("expected 1000x2000 from level 1 row, got %dx%d", res.Width, res.Height)
	}
	wantText := "人工智能\nHello World"
	if res.Text != wantText {
		t.Fatalf("expected text %q, got %q", wantText, res.Text)
	}
	if len(res.Words) != 4 {
		t.Fatalf("expected 4 words, got %d", len(res.Words))
	}
	// Verify UTF-16 offsets align with res.Text
	u16 := utf16.Encode([]rune(res.Text))
	got0 := string(utf16.Decode(u16[res.Words[0].Start:res.Words[0].End]))
	if got0 != "人工" {
		t.Fatalf("unexpected slice for word 0: %q %+v", got0, res.Words[0])
	}
	got2 := string(utf16.Decode(u16[res.Words[2].Start:res.Words[2].End]))
	if got2 != "Hello" || res.Words[2].Start != 5 || res.Words[2].End != 10 {
		t.Fatalf("unexpected UTF-16 offset for Hello: %q %+v", got2, res.Words[2])
	}
	if res.Words[1].X != 0.162 || res.Words[1].Y != 0.1 {
		t.Fatalf("unexpected normalized coords: %+v", res.Words[1])
	}
}

func TestEngineAvailabilityAndPageCount(t *testing.T) {
	missing := NewEngineWithRunner(true, "chi_sim+eng", 150, &fakeRunner{
		bins: map[string]bool{"pdftoppm": true},
	})
	if missing.Available() {
		t.Fatalf("expected engine unavailable when tesseract/pdfinfo missing")
	}

	okEngine := NewEngineWithRunner(true, "", 0, &fakeRunner{
		bins:  map[string]bool{"pdftoppm": true, "pdfinfo": true, "tesseract": true},
		pages: 12,
	})
	if !okEngine.Available() {
		t.Fatalf("expected engine available when all binaries present")
	}
	n, err := okEngine.PageCount(context.Background(), "/tmp/fake.pdf")
	if err != nil || n != 12 {
		t.Fatalf("expected 12 pages, got %d err=%v", n, err)
	}
}
