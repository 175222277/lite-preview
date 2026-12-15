package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

var (
	ErrInvalidURL   = errors.New("invalid or unsupported URL")
	ErrBlockedHost  = errors.New("target host is not in allowlist")
	ErrBlockedIP    = errors.New("access to private or reserved IP address is blocked")
	ErrTooManyHops  = errors.New("too many redirects")
)

var cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")

// IsBlockedIP returns true if the IP is loopback, private, link-local,
// cloud-metadata, unspecified, multicast, or CGNAT.
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsValid() {
		return true
	}
	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr.IsInterfaceLocalMulticast() {
		return true
	}
	if addr.Is4() && cgnatPrefix.Contains(addr) {
		return true
	}
	return false
}

// HostAllowed checks whether hostname matches at least one entry in allowHosts.
// When allowHosts is empty, any public hostname is allowed (IP checks still apply).
// Entries starting with "*." match subdomains (e.g. "*.example.com").
func HostAllowed(hostname string, allowHosts []string) bool {
	if len(allowHosts) == 0 {
		return true
	}
	host := strings.ToLower(strings.TrimSpace(hostname))
	if host == "" {
		return false
	}
	for _, pattern := range allowHosts {
		p := strings.ToLower(strings.TrimSpace(pattern))
		if p == "" {
			continue
		}
		if p == "*" {
			return true
		}
		if strings.HasPrefix(p, "*.") {
			suffix := p[1:] // ".example.com"
			if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
				return true
			}
			continue
		}
		if host == p {
			return true
		}
	}
	return false
}

// ValidateURL parses and validates the scheme, host, and allowlist.
func ValidateURL(rawURL string, allowHosts []string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil {
		return nil, ErrInvalidURL
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: scheme must be http or https", ErrInvalidURL)
	}
	hostname := u.Hostname()
	if hostname == "" {
		return nil, fmt.Errorf("%w: empty hostname", ErrInvalidURL)
	}
	if ip := net.ParseIP(hostname); ip != nil && IsBlockedIP(ip) {
		return nil, ErrBlockedIP
	}
	if !HostAllowed(hostname, allowHosts) {
		return nil, ErrBlockedHost
	}
	return u, nil
}

// NewSafeHTTPClient builds an HTTP client hardened against SSRF and DNS rebinding.
// It inspects the resolved IP inside net.Dialer.Control right before connect().
func NewSafeHTTPClient(timeout time.Duration, allowHosts []string) *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, c syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("%w: %v", ErrBlockedIP, err)
			}
			ip := net.ParseIP(host)
			if ip == nil || IsBlockedIP(ip) {
				return fmt.Errorf("%w: %s", ErrBlockedIP, host)
			}
			return nil
		},
	}

	transport := &http.Transport{
		Proxy:                 nil, // Never bypass SSRF controls through an ambient proxy
		DialContext:           func(ctx context.Context, network, addr string) (net.Conn, error) { return dialer.DialContext(ctx, network, addr) },
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return ErrTooManyHops
			}
			if _, err := ValidateURL(req.URL.String(), allowHosts); err != nil {
				return err
			}
			return nil
		},
	}
}
