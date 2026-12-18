package ocr

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"lite-preview/internal/model"
)

var pagesLineRegex = regexp.MustCompile(`(?m)^Pages:\s*(\d+)\s*$`)

// Runner executes external CLI tools; injectable for deterministic unit tests.
type Runner interface {
	LookPath(file string) (string, error)
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type execRunner struct{}

func (execRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

func (execRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s failed: %s", name, msg)
	}
	return stdout.Bytes(), nil
}

// Engine runs per-page PDF rasterization (pdftoppm) and OCR (tesseract TSV) without CGO.
type Engine struct {
	enabled   bool
	langs     string
	dpi       int
	available bool
	runner    Runner
}

// NewEngine checks CLI tool availability and constructs an OCR engine.
func NewEngine(enabled bool, langs string, dpi int) *Engine {
	return NewEngineWithRunner(enabled, langs, dpi, execRunner{})
}

// NewEngineWithRunner constructs an OCR engine using a custom Runner.
func NewEngineWithRunner(enabled bool, langs string, dpi int, runner Runner) *Engine {
	if strings.TrimSpace(langs) == "" {
		langs = "chi_sim+eng"
	}
	if dpi <= 0 {
		dpi = 150
	}
	avail := false
	if enabled && runner != nil {
		if _, err1 := runner.LookPath("pdftoppm"); err1 == nil {
			if _, err2 := runner.LookPath("pdfinfo"); err2 == nil {
				if _, err3 := runner.LookPath("tesseract"); err3 == nil {
					avail = true
				}
			}
		}
	}
	return &Engine{
		enabled:   enabled,
		langs:     langs,
		dpi:       dpi,
		available: avail,
		runner:    runner,
	}
}

// Available reports whether OCR is enabled and all required binaries are present.
func (e *Engine) Available() bool {
	return e != nil && e.available
}

// PageCount queries total PDF page count via pdfinfo.
func (e *Engine) PageCount(ctx context.Context, pdfPath string) (int, error) {
	if !e.Available() {
		return 0, fmt.Errorf("ocr engine unavailable")
	}
	out, err := e.runner.Run(ctx, "pdfinfo", pdfPath)
	if err != nil {
		return 0, err
	}
	m := pagesLineRegex.FindSubmatch(out)
	if len(m) < 2 {
		return 0, fmt.Errorf("unable to parse page count from pdfinfo")
	}
	n, err := strconv.Atoi(string(m[1]))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid page count: %q", string(m[1]))
	}
	return n, nil
}

// RecognizePage renders a single PDF page to a temporary PNG and extracts TSV OCR boxes.
func (e *Engine) RecognizePage(ctx context.Context, pdfPath string, pageNum int, tmpDir string) (model.OCRPageResult, error) {
	if !e.Available() {
		return model.OCRPageResult{}, fmt.Errorf("ocr engine unavailable")
	}
	prefix := filepath.Join(tmpDir, fmt.Sprintf("ocr_%d_%s", pageNum, randomSuffix()))
	pngPath := prefix + ".png"
	defer func() {
		_ = os.Remove(pngPath)
	}()

	pageStr := strconv.Itoa(pageNum)
	dpiStr := strconv.Itoa(e.dpi)
	if _, err := e.runner.Run(ctx, "pdftoppm", "-png", "-r", dpiStr, "-f", pageStr, "-l", pageStr, "-singlefile", pdfPath, prefix); err != nil {
		return model.OCRPageResult{}, err
	}

	imgW, imgH := readPNGDimensions(pngPath)

	tsvBytes, err := e.runner.Run(ctx, "tesseract", pngPath, "stdout", "-l", e.langs, "--psm", "3", "tsv")
	if err != nil {
		return model.OCRPageResult{}, err
	}
	return ParseTesseractTSV(string(tsvBytes), pageNum, imgW, imgH), nil
}

type tsvToken struct {
	block int
	par   int
	line  int
	left  int
	top   int
	w     int
	h     int
	text  string
}

// ParseTesseractTSV converts Tesseract TSV output into page text and normalized [0..1] word boxes.
// Offsets (Start, End) are UTF-16 code unit indices so JavaScript string slicing aligns directly.
func ParseTesseractTSV(tsv string, pageNum, fallbackWidth, fallbackHeight int) model.OCRPageResult {
	res := model.OCRPageResult{
		PageNum: pageNum,
		Width:   fallbackWidth,
		Height:  fallbackHeight,
		Words:   []model.OCRWord{},
	}

	var tokens []tsvToken
	lines := strings.Split(tsv, "\n")
	for i, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		if line == "" {
			continue
		}
		cols := strings.Split(line, "\t")
		if i == 0 && cols[0] == "level" {
			continue
		}
		if len(cols) < 12 {
			continue
		}
		level, err := strconv.Atoi(cols[0])
		if err != nil {
			continue
		}
		left, errL := strconv.Atoi(cols[6])
		top, errT := strconv.Atoi(cols[7])
		w, errW := strconv.Atoi(cols[8])
		h, errH := strconv.Atoi(cols[9])
		if errL != nil || errT != nil || errW != nil || errH != nil {
			continue
		}

		// Level 1 carries the full image dimensions in columns width/height.
		if level == 1 {
			if w > 0 && res.Width <= 0 {
				res.Width = w
			}
			if h > 0 && res.Height <= 0 {
				res.Height = h
			}
			continue
		}
		if level != 5 {
			continue
		}

		text := strings.TrimSpace(cols[11])
		if text == "" || w <= 0 || h <= 0 {
			continue
		}
		block, _ := strconv.Atoi(cols[2])
		par, _ := strconv.Atoi(cols[3])
		lineNo, _ := strconv.Atoi(cols[4])

		tokens = append(tokens, tsvToken{
			block: block,
			par:   par,
			line:  lineNo,
			left:  left,
			top:   top,
			w:     w,
			h:     h,
			text:  text,
		})
	}

	if res.Width <= 0 {
		res.Width = 1
	}
	if res.Height <= 0 {
		res.Height = 1
	}
	if len(tokens) == 0 {
		return res
	}

	var sb strings.Builder
	utf16Len := 0
	var prev *tsvToken

	for idx := range tokens {
		tok := &tokens[idx]
		if prev != nil {
			sameLine := prev.block == tok.block && prev.par == tok.par && prev.line == tok.line
			if !sameLine {
				sb.WriteByte('\n')
				utf16Len++
			} else if shouldInsertSpace(prev, tok) {
				sb.WriteByte(' ')
				utf16Len++
			}
		}

		tokUTF16Len := utf16Count(tok.text)
		start := utf16Len
		end := start + tokUTF16Len
		sb.WriteString(tok.text)
		utf16Len = end

		res.Words = append(res.Words, model.OCRWord{
			Text:  tok.text,
			X:     clamp01(float64(tok.left) / float64(res.Width)),
			Y:     clamp01(float64(tok.top) / float64(res.Height)),
			W:     clamp01(float64(tok.w) / float64(res.Width)),
			H:     clamp01(float64(tok.h) / float64(res.Height)),
			Start: start,
			End:   end,
		})
		prev = tok
	}

	res.Text = sb.String()
	return res
}

func shouldInsertSpace(prev, curr *tsvToken) bool {
	if prev == nil || curr == nil {
		return false
	}
	// If both adjoining runes are CJK / Han characters and the horizontal gap is normal,
	// omit the artificial space Tesseract often emits between segmented Chinese words.
	lastPrev := lastRune(prev.text)
	firstCurr := firstRune(curr.text)
	if isCJK(lastPrev) && isCJK(firstCurr) {
		gap := curr.left - (prev.left + prev.w)
		avgH := float64(prev.h+curr.h) / 2.0
		if avgH > 0 && float64(gap) < avgH*0.9 {
			return false
		}
	}
	return true
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		(r >= 0x3040 && r <= 0x30ff) || // Hiragana & Katakana
		(r >= 0xac00 && r <= 0xd7af) || // Hangul
		(r >= 0x3000 && r <= 0x303f) || // CJK Symbols & Punctuation
		(r >= 0xff00 && r <= 0xffef) // Fullwidth forms
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func lastRune(s string) rune {
	var last rune
	for _, r := range s {
		last = r
	}
	return last
}

func utf16Count(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func readPNGDimensions(pngPath string) (int, int) {
	f, err := os.Open(pngPath)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func randomSuffix() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
