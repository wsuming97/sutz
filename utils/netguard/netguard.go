package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	// cgnatCIDR is RFC 6598 Shared Address Space (100.64.0.0/10).
	_, cgnatCIDR, _ = net.ParseCIDR("100.64.0.0/10")
	// benchmarkCIDR is RFC 2544 (198.18.0.0/15).
	_, benchmarkCIDR, _ = net.ParseCIDR("198.18.0.0/15")
)

// IsDisallowedIP reports whether ip is private, loopback, link-local,
// unspecified, multicast, or shared/internal address space.
func IsDisallowedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified() ||
		ip.IsInterfaceLocalMulticast() {
		return true
	}
	if cgnatCIDR != nil && cgnatCIDR.Contains(ip) {
		return true
	}
	if benchmarkCIDR != nil && benchmarkCIDR.Contains(ip) {
		return true
	}
	return false
}

// ValidateHTTPURL checks that rawURL uses http or https and has a host.
func ValidateHTTPURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("disallowed URL scheme %q (only http/https allowed)", u.Scheme)
	}
	if u.Hostname() == "" {
		return nil, errors.New("URL missing host")
	}
	return u, nil
}

// SafeDialContext resolves the target host at connect time, rejects any
// disallowed/internal IP (blocking DNS Rebinding and 302 redirects to internal
// hosts), and dials the validated IP literal directly.
func SafeDialContext(dialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid address %q: %w", addr, err)
		}
		if ip := net.ParseIP(host); ip != nil {
			if IsDisallowedIP(ip) {
				return nil, fmt.Errorf("blocked connection to private/internal IP %s", ip.String())
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve host %q: %w", host, err)
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("no IP addresses resolved for host %q", host)
		}
		var allowed []net.IP
		for _, ipAddr := range ips {
			if IsDisallowedIP(ipAddr.IP) {
				return nil, fmt.Errorf("blocked connection to private/internal IP %s for host %q", ipAddr.IP.String(), host)
			}
			allowed = append(allowed, ipAddr.IP)
		}
		var lastErr error
		for _, ip := range allowed {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		return nil, lastErr
	}
}

// NewSafeHTTPClient builds an *http.Client that enforces SSRF IP validation on
// every connection (including redirects) and caps redirect depth.
func NewSafeHTTPClient(timeout time.Duration, maxRedirects int) *http.Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if maxRedirects < 0 {
		maxRedirects = 0
	}
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	tr := &http.Transport{
		DialContext:           SafeDialContext(dialer),
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return fmt.Errorf("disallowed redirect scheme %q", req.URL.Scheme)
			}
			return nil
		},
	}
}
