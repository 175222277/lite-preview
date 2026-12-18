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

// URLPolicy configures SSRF validation and allowlist matching for remote URL fetching.
type URLPolicy struct {
	AllowHosts   []string
	AllowPrivate bool
}

func normalizeAddr(addr netip.Addr) netip.Addr {
	return addr.Unmap().WithZone("")
}

func parseAddrString(s string) (netip.Addr, bool) {
	trimmed := strings.Trim(strings.TrimSpace(s), "[]")
	addr, err := netip.ParseAddr(trimmed)
	if err != nil || !addr.IsValid() {
		return netip.Addr{}, false
	}
	return normalizeAddr(addr), true
}

func ipMatchesAllowHosts(addr netip.Addr, allowHosts []string) bool {
	addr = normalizeAddr(addr)
	if !addr.IsValid() {
		return false
	}
	for _, pattern := range allowHosts {
		p := strings.ToLower(strings.TrimSpace(pattern))
		if p == "" || p == "*" || strings.HasPrefix(p, "*.") {
			continue
		}
		if strings.Contains(p, "/") {
			if prefix, err := netip.ParsePrefix(p); err == nil && prefix.Contains(addr) {
				return true
			}
			continue
		}
		if allowedIP, ok := parseAddrString(p); ok && allowedIP == addr {
			return true
		}
	}
	return false
}

func isAlwaysBlockedAddr(addr netip.Addr) bool {
	return !addr.IsValid() ||
		addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr.IsInterfaceLocalMulticast()
}

func isPrivateAddr(addr netip.Addr) bool {
	return addr.IsPrivate() || (addr.Is4() && cgnatPrefix.Contains(addr))
}

func isBlockedAddr(addr netip.Addr, policy URLPolicy) bool {
	addr = normalizeAddr(addr)
	if !addr.IsValid() {
		return true
	}
	if ipMatchesAllowHosts(addr, policy.AllowHosts) {
		return false
	}
	if isAlwaysBlockedAddr(addr) {
		return true
	}
	if !policy.AllowPrivate && isPrivateAddr(addr) {
		return true
	}
	return false
}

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
	return isBlockedAddr(addr, URLPolicy{})
}

// HostAllowed checks whether hostname matches at least one entry in allowHosts.
// When allowHosts is empty, any public hostname is allowed (IP checks still apply).
// Entries starting with "*." match subdomains (e.g. "*.example.com"), and IP/CIDR
// entries match literal IP hosts.
func HostAllowed(hostname string, allowHosts []string) bool {
	if len(allowHosts) == 0 {
		return true
	}
	host := strings.ToLower(strings.TrimSpace(hostname))
	if host == "" {
		return false
	}
	if addr, ok := parseAddrString(host); ok && ipMatchesAllowHosts(addr, allowHosts) {
		return true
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
	return ValidateURLWithPolicy(rawURL, URLPolicy{AllowHosts: allowHosts})
}

// ValidateURLWithPolicy parses and validates the scheme, host, and SSRF policy.
func ValidateURLWithPolicy(rawURL string, policy URLPolicy) (*url.URL, error) {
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
	if addr, ok := parseAddrString(hostname); ok && isBlockedAddr(addr, policy) {
		return nil, ErrBlockedIP
	}
	if !HostAllowed(hostname, policy.AllowHosts) {
		return nil, ErrBlockedHost
	}
	return u, nil
}

// NewSafeHTTPClient builds an HTTP client hardened against SSRF and DNS rebinding.
// It inspects the resolved IP inside net.Dialer.Control right before connect().
func NewSafeHTTPClient(timeout time.Duration, allowHosts []string) *http.Client {
	return NewSafeHTTPClientWithPolicy(timeout, URLPolicy{AllowHosts: allowHosts})
}

// NewSafeHTTPClientWithPolicy builds an SSRF-hardened HTTP client enforcing policy.
func NewSafeHTTPClientWithPolicy(timeout time.Duration, policy URLPolicy) *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, c syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("%w: %v", ErrBlockedIP, err)
			}
			addr, ok := parseAddrString(host)
			if !ok || isBlockedAddr(addr, policy) {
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
			if _, err := ValidateURLWithPolicy(req.URL.String(), policy); err != nil {
				return err
			}
			return nil
		},
	}
}
