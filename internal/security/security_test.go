package security

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"127.255.255.254",
		"::1",
		"10.0.0.1",
		"172.16.0.5",
		"192.168.1.10",
		"169.254.169.254", // cloud metadata
		"0.0.0.0",
		"::",
		"fc00::1",
		"fe80::1",
		"100.64.0.1",
		"::ffff:127.0.0.1",
	}
	for _, s := range blocked {
		ip := net.ParseIP(s)
		if !IsBlockedIP(ip) {
			t.Errorf("expected IP %s to be blocked", s)
		}
	}

	allowed := []string{
		"8.8.8.8",
		"1.1.1.1",
		"93.184.216.34",
		"2606:2800:220:1:248:1893:25c8:1946",
	}
	for _, s := range allowed {
		ip := net.ParseIP(s)
		if IsBlockedIP(ip) {
			t.Errorf("expected public IP %s to be allowed", s)
		}
	}
}

func TestValidateURL(t *testing.T) {
	if _, err := ValidateURL("http://127.0.0.1:8080/a.pdf", nil); err == nil {
		t.Fatal("expected loopback URL to be rejected")
	}
	if _, err := ValidateURL("http://169.254.169.254/latest/meta-data/", nil); err == nil {
		t.Fatal("expected cloud metadata URL to be rejected")
	}
	if _, err := ValidateURL("file:///etc/passwd", nil); err == nil {
		t.Fatal("expected file:// scheme to be rejected")
	}
	if _, err := ValidateURL("https://docs.example.com/a.pdf", []string{"*.example.com"}); err != nil {
		t.Fatalf("expected wildcard subdomain to be allowed: %v", err)
	}
	if _, err := ValidateURL("https://evil.com/a.pdf", []string{"*.example.com"}); err == nil {
		t.Fatal("expected non-whitelisted host to be rejected")
	}
}

func TestCleanArchiveEntryPath(t *testing.T) {
	bad := []string{
		"../../etc/passwd",
		"/etc/passwd",
		"docs/../../secret.txt",
		`docs\a.txt`,
		"",
		"..",
		"a\x00b.txt",
	}
	for _, p := range bad {
		if _, err := CleanArchiveEntryPath(p); err == nil {
			t.Errorf("expected path %q to be rejected", p)
		}
	}

	got, err := CleanArchiveEntryPath("docs/sub/report.docx")
	if err != nil || got != "docs/sub/report.docx" {
		t.Fatalf("unexpected result: %q, err=%v", got, err)
	}
}

func TestAuthMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := "top-secret-key"

	r := gin.New()
	r.POST("/api/v1/upload", AuthMiddleware(secret), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	// 1. No credentials -> 401
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/upload", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}

	// 2. Valid X-API-Key -> 200
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/upload", nil)
	req.Header.Set("X-API-Key", secret)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 with X-API-Key, got %d", w.Code)
	}

	// 3. Valid HMAC -> 200
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	sig := SignHMAC(secret, ts, http.MethodPost, "/api/v1/upload")
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/upload", nil)
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Signature", sig)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 with HMAC, got %d", w.Code)
	}
}
