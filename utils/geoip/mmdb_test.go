package geoip

import (
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestMaxMindUpdateDatabase_NoDeadlockOnHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	origURL := GeoIpUrl
	GeoIpUrl = srv.URL + "/GeoLite2-Country.mmdb"
	defer func() { GeoIpUrl = origURL }()

	svc := &MaxMindGeoIPService{
		dbFilePath: filepath.Join(t.TempDir(), "GeoLite2-Country.mmdb"),
	}

	if err := svc.UpdateDatabase(); err == nil {
		t.Fatalf("expected UpdateDatabase to fail on HTTP 500")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = svc.GetGeoInfo(net.ParseIP("1.1.1.1"))
		_ = svc.Close()
	}()

	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("MaxMindGeoIPService deadlocked after UpdateDatabase error")
	}
}
