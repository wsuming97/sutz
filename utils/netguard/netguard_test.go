package netguard

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIsDisallowedIP(t *testing.T) {
	disallowed := []string{
		"127.0.0.1", "::1", "10.0.0.1", "172.16.0.5", "192.168.1.10",
		"169.254.169.254", "fe80::1", "fc00::1", "0.0.0.0", "::",
		"100.64.0.1", "198.18.0.1", "::ffff:127.0.0.1",
	}
	for _, s := range disallowed {
		ip := net.ParseIP(s)
		if !IsDisallowedIP(ip) {
			t.Fatalf("expected IP %s to be disallowed", s)
		}
	}

	allowed := []string{"1.1.1.1", "8.8.8.8", "93.184.216.34", "2606:4700:4700::1111"}
	for _, s := range allowed {
		ip := net.ParseIP(s)
		if IsDisallowedIP(ip) {
			t.Fatalf("expected public IP %s to be allowed", s)
		}
	}
}

func TestSafeHTTPClient_BlocksLoopbackAnd302Redirect(t *testing.T) {
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("SECRET_INTERNAL"))
	}))
	defer internal.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL, http.StatusFound)
	}))
	defer redirector.Close()

	client := NewSafeHTTPClient(5*time.Second, 5)
	if _, err := client.Get(internal.URL); err == nil {
		t.Fatalf("expected direct loopback request to be blocked")
	}
	if _, err := client.Get(redirector.URL); err == nil {
		t.Fatalf("expected 302 redirect to loopback to be blocked")
	}
}
