package gotenberg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var (
	ErrBadRequest         = errors.New("document is corrupted, unsupported, or invalid")
	ErrPasswordRequired   = errors.New("document is password protected or password is incorrect")
	ErrPayloadTooLarge    = errors.New("document exceeds Gotenberg body size limit")
	ErrMemoryLimitExceed  = errors.New("document is too complex and exceeded LibreOffice memory limit")
	ErrTooManyRequests    = errors.New("conversion queue is busy, please retry later")
	ErrServiceUnavailable = errors.New("conversion engine timed out or is restarting")
)

// ConvertOptions controls Gotenberg 9 LibreOffice conversion behavior.
type ConvertOptions struct {
	Filename           string
	SinglePage         bool
	Password           string
	Watermark          string
	DownscaleImagesTo  int // 0 = Gotenberg env default; >0 = send downscaleImagesTo
	MaxImageResolution int // 0 = default 150; valid Gotenberg values: 75, 150, 300, 600, 1200
	ImageQuality       int // 0 = default 80 (1-100)
}

// Client is a lightweight streaming HTTP client tailored for Gotenberg 9.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient initializes a Gotenberg 9 client targeting loopback (e.g. http://127.0.0.1:3000).
func NewClient(baseURL string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

// Health checks GET /health on the internal Gotenberg instance.
func (c *Client) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("gotenberg health returned status %d", resp.StatusCode)
	}
	return nil
}

// ConvertToPDF streams src into POST /forms/libreoffice/convert via io.Pipe + multipart.Writer
// and invokes consumePDF with the resulting PDF response stream without buffering in memory.
func (c *Client) ConvertToPDF(
	ctx context.Context,
	src io.Reader,
	opts ConvertOptions,
	consumePDF func(r io.Reader) error,
) error {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	contentType := mw.FormDataContentType()

	// Stream multipart fields and file payload in a child goroutine (zero-copy).
	go func() {
		var writeErr error
		defer func() {
			if closeErr := mw.Close(); closeErr != nil && writeErr == nil {
				writeErr = closeErr
			}
			_ = pw.CloseWithError(writeErr)
		}()

		// Gotenberg 9 LibreOffice export optimizations for fast online preview:
		// - nativeBookmarks: preserve Word/PPT headings as PDF outline bookmarks
		// - nativeLosslessImageCompression=false + nativeQuality + nativeMaxImageResolution:
		//   dramatically speeds up image-heavy docs and shrinks PDF payload 3-5x
		// - updateIndexes=false: avoid slow TOC/index recomputation during export
		quality := opts.ImageQuality
		if quality <= 0 || quality > 100 {
			quality = 80
		}
		maxRes := opts.MaxImageResolution
		if maxRes <= 0 {
			maxRes = 150
		}
		previewFields := [][2]string{
			{"nativeBookmarks", "true"},
			{"nativeLosslessImageCompression", "false"},
			{"nativeQuality", strconv.Itoa(quality)},
			{"nativeReduceImageResolution", "true"},
			{"nativeMaxImageResolution", strconv.Itoa(maxRes)},
			{"updateIndexes", "false"},
		}
		for _, kv := range previewFields {
			if writeErr = mw.WriteField(kv[0], kv[1]); writeErr != nil {
				return
			}
		}

		if opts.DownscaleImagesTo > 0 {
			if writeErr = mw.WriteField("downscaleImagesTo", strconv.Itoa(opts.DownscaleImagesTo)); writeErr != nil {
				return
			}
		}

		if opts.SinglePage {
			if writeErr = mw.WriteField("singlePage", "true"); writeErr != nil {
				return
			}
		}
		if opts.Password != "" {
			if writeErr = mw.WriteField("password", opts.Password); writeErr != nil {
				return
			}
		}
		if opts.Watermark != "" {
			stagesPayload, err := buildWatermarkStages(opts.Watermark)
			if err != nil {
				writeErr = err
				return
			}
			if writeErr = mw.WriteField("stages", stagesPayload); writeErr != nil {
				return
			}
		}

		filename := opts.Filename
		if filename == "" {
			filename = "document"
		}
		part, err := mw.CreateFormFile("files", filename)
		if err != nil {
			writeErr = err
			return
		}
		if _, err := io.Copy(part, src); err != nil {
			writeErr = err
			return
		}
	}()

	endpoint := c.baseURL + "/forms/libreoffice/convert"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, pr)
	if err != nil {
		_ = pr.Close()
		return fmt.Errorf("build gotenberg request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		_ = pr.Close()
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%w: %v", ErrServiceUnavailable, err)
		}
		return fmt.Errorf("call gotenberg: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodySnippet, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return mapStatusError(resp.StatusCode, string(bodySnippet))
	}

	return consumePDF(resp.Body)
}

type stampStage struct {
	Op       string  `json:"op"`
	Text     string  `json:"text"`
	Position string  `json:"position"`
	FontSize int     `json:"fontSize"`
	Color    string  `json:"color"`
	Opacity  float64 `json:"opacity"`
	Rotation int     `json:"rotation"`
}

func buildWatermarkStages(text string) (string, error) {
	stages := []stampStage{
		{
			Op:       "stamp-text",
			Text:     text,
			Position: "center",
			FontSize: 48,
			Color:    "#999999",
			Opacity:  0.2,
			Rotation: 45,
		},
	}
	b, err := json.Marshal(stages)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func mapStatusError(status int, body string) error {
	lower := strings.ToLower(body)
	switch status {
	case http.StatusBadRequest:
		if strings.Contains(lower, "password") || strings.Contains(lower, "encrypted") {
			return fmt.Errorf("%w: %s", ErrPasswordRequired, strings.TrimSpace(body))
		}
		return fmt.Errorf("%w: %s", ErrBadRequest, strings.TrimSpace(body))
	case http.StatusRequestEntityTooLarge:
		return ErrPayloadTooLarge
	case http.StatusUnprocessableEntity:
		// Triggered by LIBREOFFICE_MAX_MEMORY kill — caller must NOT retry.
		return ErrMemoryLimitExceed
	case http.StatusTooManyRequests:
		return ErrTooManyRequests
	case http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return ErrServiceUnavailable
	default:
		return fmt.Errorf("gotenberg returned HTTP %d: %s", status, strings.TrimSpace(body))
	}
}
