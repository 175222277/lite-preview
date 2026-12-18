package security

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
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

func TestValidateURLWithPolicyAndSafeClient(t *testing.T) {
	// 1. Default policy blocks RFC1918 private IPs even with wildcard "*"
	if _, err := ValidateURLWithPolicy("http://10.1.100.98/filebox/files/914831.pdf", URLPolicy{}); !errors.Is(err, ErrBlockedIP) {
		t.Fatalf("expected ErrBlockedIP for private IP with empty policy, got %v", err)
	}
	if _, err := ValidateURLWithPolicy("http://10.1.100.98/filebox/files/914831.pdf", URLPolicy{AllowHosts: []string{"*"}}); !errors.Is(err, ErrBlockedIP) {
		t.Fatalf("expected ErrBlockedIP for private IP with wildcard allowHosts, got %v", err)
	}

	// 2. Explicit IP or CIDR in AllowHosts allows matching private IPs while still blocking others
	exactPolicy := URLPolicy{AllowHosts: []string{"10.1.100.98"}}
	if _, err := ValidateURLWithPolicy("http://10.1.100.98/filebox/files/914831.pdf", exactPolicy); err != nil {
		t.Fatalf("expected explicit IP allowlist to allow 10.1.100.98, got %v", err)
	}
	if _, err := ValidateURLWithPolicy("http://10.1.100.99/filebox/files/914831.pdf", exactPolicy); !errors.Is(err, ErrBlockedIP) {
		t.Fatalf("expected non-allowlisted private IP 10.1.100.99 to be blocked, got %v", err)
	}

	cidrPolicy := URLPolicy{AllowHosts: []string{"10.1.0.0/16"}}
	if _, err := ValidateURLWithPolicy("http://10.1.100.98/filebox/files/914831.pdf", cidrPolicy); err != nil {
		t.Fatalf("expected CIDR allowlist to allow 10.1.100.98, got %v", err)
	}
	if _, err := ValidateURLWithPolicy("http://10.2.0.1/a.pdf", cidrPolicy); !errors.Is(err, ErrBlockedIP) {
		t.Fatalf("expected 10.2.0.1 outside CIDR to be blocked, got %v", err)
	}

	// 3. AllowPrivate allows RFC1918 and CGNAT while still blocking loopback and cloud metadata
	privatePolicy := URLPolicy{AllowPrivate: true}
	for _, u := range []string{
		"http://10.1.100.98/filebox/files/914831.pdf",
		"http://172.16.0.5/a.pdf",
		"http://192.168.1.10/a.pdf",
		"http://100.64.0.1/a.pdf",
		"http://[fc00::1]/a.pdf",
	} {
		if _, err := ValidateURLWithPolicy(u, privatePolicy); err != nil {
			t.Fatalf("expected AllowPrivate to allow %s, got %v", u, err)
		}
	}
	for _, u := range []string{
		"http://127.0.0.1:8080/a.pdf",
		"http://[::1]:8080/a.pdf",
		"http://169.254.169.254/latest/meta-data/",
		"http://0.0.0.0/a.pdf",
	} {
		if _, err := ValidateURLWithPolicy(u, privatePolicy); !errors.Is(err, ErrBlockedIP) {
			t.Fatalf("expected AllowPrivate to still block %s, got %v", u, err)
		}
	}

	// 4. Dialer.Control enforces URLPolicy on real HTTP connections & redirects
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect-meta" {
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	blockedClient := NewSafeHTTPClientWithPolicy(3*time.Second, URLPolicy{AllowPrivate: true})
	if _, err := blockedClient.Get(srv.URL + "/ok"); err == nil || !strings.Contains(err.Error(), ErrBlockedIP.Error()) {
		t.Fatalf("expected loopback dial to be blocked even with AllowPrivate, got %v", err)
	}

	allowedClient := NewSafeHTTPClientWithPolicy(3*time.Second, URLPolicy{AllowHosts: []string{"127.0.0.1"}})
	resp, err := allowedClient.Get(srv.URL + "/ok")
	if err != nil {
		t.Fatalf("expected explicit 127.0.0.1 allowlist to succeed, got %v", err)
	}
	resp.Body.Close()

	if _, err := allowedClient.Get(srv.URL + "/redirect-meta"); err == nil || !strings.Contains(err.Error(), ErrBlockedIP.Error()) {
		t.Fatalf("expected redirect to cloud metadata to be blocked, got %v", err)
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
