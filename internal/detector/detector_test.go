package detector

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"lite-preview/internal/model"
)

func createTestZip(t *testing.T, dir, name string, entries map[string]string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for k, v := range entries {
		w, err := zw.Create(k)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDetectorZipSubtypesAndSecurity(t *testing.T) {
	dir := t.TempDir()
	det := New(false)

	// 1. OFD (ZIP with OFD.xml)
	ofdPath := createTestZip(t, dir, "invoice.ofd", map[string]string{
		"OFD.xml": `<ofd:OFD xmlns:ofd="http://www.ofdspec.org/2016"/>`,
	})
	if res := det.DetectFile(ofdPath, "invoice.ofd"); res.Mode != model.ModeOFD {
		t.Fatalf("expected ModeOFD, got %s (mime=%s)", res.Mode, res.MIME)
	}

	// 2. XMind (ZIP with content.json)
	xmindPath := createTestZip(t, dir, "plan.xmind", map[string]string{
		"content.json": `[{"id":"root","title":"Plan"}]`,
	})
	if res := det.DetectFile(xmindPath, "plan.xmind"); res.Mode != model.ModeMindMap {
		t.Fatalf("expected ModeMindMap, got %s", res.Mode)
	}

	// 3. Regular ZIP -> archive
	zipPath := createTestZip(t, dir, "bundle.zip", map[string]string{
		"readme.txt": "hello world",
	})
	if res := det.DetectFile(zipPath, "bundle.zip"); res.Mode != model.ModeArchive {
		t.Fatalf("expected ModeArchive, got %s", res.Mode)
	}

	// 4. Executable ELF binary disguised as .txt -> blocked (unsupported)
	elfHeader := []byte{0x7f, 'E', 'L', 'F', 2, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 0, 0x3e, 0}
	if res := det.DetectBytes(elfHeader, "fake.txt"); res.Mode != model.ModeUnsupported {
		t.Fatalf("expected ELF binary to be blocked as unsupported, got %s (mime=%s)", res.Mode, res.MIME)
	}

	// 5. DWG blocked when plugin disabled, allowed when enabled
	if res := det.DetectBytes([]byte("AC1032"), "floor.dwg"); res.Mode != model.ModeUnsupported {
		t.Fatalf("expected DWG unsupported when plugin disabled, got %s", res.Mode)
	}
	detDWG := New(true)
	if res := detDWG.DetectBytes([]byte("AC1032"), "floor.dwg"); res.Mode != model.ModeCAD {
		t.Fatalf("expected DWG ModeCAD when plugin enabled, got %s", res.Mode)
	}

	// 6. Real ZIP-based DOCX -> ModeDocx (fast native preview) with CanConvertPDF=true
	docxPath := createTestZip(t, dir, "report.docx", map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"></Types>`,
		"word/document.xml":   `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"/>`,
	})
	if res := det.DetectFile(docxPath, "report.docx"); res.Mode != model.ModeDocx || !res.CanConvertPDF {
		t.Fatalf("expected ModeDocx with CanConvertPDF=true, got mode=%s canConvert=%v mime=%s", res.Mode, res.CanConvertPDF, res.MIME)
	}

	// 7. Markdown & HTML & Code & DXF
	if res := det.DetectBytes([]byte("# Title\nHello"), "README.md"); res.Mode != model.ModeMarkdown {
		t.Fatalf("expected ModeMarkdown, got %s", res.Mode)
	}
	if res := det.DetectBytes([]byte("<!DOCTYPE html><html><body><h1>Hi</h1></body></html>"), "page.html"); res.Mode != model.ModeHTML {
		t.Fatalf("expected ModeHTML for .html, got %s", res.Mode)
	}
	if res := det.DetectBytes([]byte("<h1>Fragment</h1>"), "snippet.htm"); res.Mode != model.ModeHTML {
		t.Fatalf("expected ModeHTML for .htm fragment, got %s", res.Mode)
	}
	if res := det.DetectBytes([]byte("<!DOCTYPE html><html><body>Hi</body></html>"), "index"); res.Mode != model.ModeHTML {
		t.Fatalf("expected ModeHTML for extensionless text/html, got %s (mime=%s)", res.Mode, res.MIME)
	}
	if res := det.DetectBytes([]byte("<html>not html mode</html>"), "notes.txt"); res.Mode != model.ModeCode {
		t.Fatalf("expected ModeCode for .txt even with HTML content, got %s", res.Mode)
	}
	if res := det.DetectBytes([]byte("package main\nfunc main(){}"), "main.go"); res.Mode != model.ModeCode {
		t.Fatalf("expected ModeCode, got %s", res.Mode)
	}
	if res := det.DetectBytes([]byte("0\nSECTION\n2\nHEADER\n0\nEOF\n"), "part.dxf"); res.Mode != model.ModeCAD {
		t.Fatalf("expected ModeCAD for DXF, got %s", res.Mode)
	}
}
