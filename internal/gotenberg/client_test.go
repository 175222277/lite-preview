package gotenberg

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestConvertToPDFStreamingAndErrorMapping(t *testing.T) {
	var gotSinglePage, gotPassword, gotStages, gotFilename string
	var gotBookmarks, gotLossless, gotQuality, gotReduceRes, gotMaxRes, gotUpdateIdx, gotDownscale string
	statusToReturn := http.StatusOK

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.URL.Path != "/forms/libreoffice/convert" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotSinglePage = r.FormValue("singlePage")
		gotPassword = r.FormValue("password")
		gotStages = r.FormValue("stages")
		gotBookmarks = r.FormValue("nativeBookmarks")
		gotLossless = r.FormValue("nativeLosslessImageCompression")
		gotQuality = r.FormValue("nativeQuality")
		gotReduceRes = r.FormValue("nativeReduceImageResolution")
		gotMaxRes = r.FormValue("nativeMaxImageResolution")
		gotUpdateIdx = r.FormValue("updateIndexes")
		gotDownscale = r.FormValue("downscaleImagesTo")
		_, hdr, err := r.FormFile("files")
		if err == nil && hdr != nil {
			gotFilename = hdr.Filename
		}

		if statusToReturn != http.StatusOK {
			w.WriteHeader(statusToReturn)
			_, _ = w.Write([]byte("mock error"))
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.7 mock pdf"))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, 5*time.Second)

	if err := client.Health(context.Background()); err != nil {
		t.Fatalf("health check failed: %v", err)
	}

	var out bytes.Buffer
	err := client.ConvertToPDF(context.Background(), strings.NewReader("mock docx"), ConvertOptions{
		Filename:   "report.docx",
		SinglePage: true,
		Password:   "secret",
		Watermark:  "内部资料",
	}, func(r io.Reader) error {
		_, err := io.Copy(&out, r)
		return err
	})
	if err != nil {
		t.Fatalf("ConvertToPDF failed: %v", err)
	}
	if out.String() != "%PDF-1.7 mock pdf" {
		t.Fatalf("unexpected pdf output: %q", out.String())
	}
	if gotSinglePage != "true" || gotPassword != "secret" || gotFilename != "report.docx" || !strings.Contains(gotStages, "stamp-text") {
		t.Fatalf("unexpected multipart fields: singlePage=%q password=%q filename=%q stages=%q", gotSinglePage, gotPassword, gotFilename, gotStages)
	}
	if gotBookmarks != "true" || gotLossless != "false" || gotQuality != "80" || gotReduceRes != "true" || gotMaxRes != "150" || gotUpdateIdx != "false" || gotDownscale != "" {
		t.Fatalf("unexpected preview optimization fields: bookmarks=%q lossless=%q quality=%q reduceRes=%q maxRes=%q updateIdx=%q downscale=%q",
			gotBookmarks, gotLossless, gotQuality, gotReduceRes, gotMaxRes, gotUpdateIdx, gotDownscale)
	}

	// Verify custom low-memory downscale options are forwarded
	out.Reset()
	err = client.ConvertToPDF(context.Background(), strings.NewReader("heavy pptx"), ConvertOptions{
		Filename:           "deck.pptx",
		DownscaleImagesTo:  800,
		MaxImageResolution: 75,
		ImageQuality:       65,
	}, func(r io.Reader) error {
		_, err := io.Copy(&out, r)
		return err
	})
	if err != nil {
		t.Fatalf("ConvertToPDF low-memory failed: %v", err)
	}
	if gotDownscale != "800" || gotMaxRes != "75" || gotQuality != "65" {
		t.Fatalf("unexpected low-memory fields: downscale=%q maxRes=%q quality=%q", gotDownscale, gotMaxRes, gotQuality)
	}

	// Verify 422 maps to ErrMemoryLimitExceed
	statusToReturn = http.StatusUnprocessableEntity
	err = client.ConvertToPDF(context.Background(), strings.NewReader("heavy"), ConvertOptions{Filename: "big.pptx"}, func(r io.Reader) error { return nil })
	if !errors.Is(err, ErrMemoryLimitExceed) {
		t.Fatalf("expected ErrMemoryLimitExceed on 422, got %v", err)
	}

	// Verify 429 maps to ErrTooManyRequests
	statusToReturn = http.StatusTooManyRequests
	err = client.ConvertToPDF(context.Background(), strings.NewReader("busy"), ConvertOptions{Filename: "a.docx"}, func(r io.Reader) error { return nil })
	if !errors.Is(err, ErrTooManyRequests) {
		t.Fatalf("expected ErrTooManyRequests on 429, got %v", err)
	}
}
