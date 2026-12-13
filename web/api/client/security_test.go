package client

import (
	"bytes"
	"compress/gzip"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/komari-monitor/komari/web/api"
)

func TestResolveReportTargetUUID_EnforcesClientIsolation(t *testing.T) {
	// RoleClient with matching or empty body UUID -> succeeds with authClientUUID
	if got, err := ResolveReportTargetUUID(api.RoleClient, "agent-A", ""); err != nil || got != "agent-A" {
		t.Fatalf("expected agent-A, got %q err=%v", got, err)
	}
	if got, err := ResolveReportTargetUUID(api.RoleClient, "agent-A", "agent-A"); err != nil || got != "agent-A" {
		t.Fatalf("expected agent-A, got %q err=%v", got, err)
	}
	// RoleClient spoofing another node's UUID -> MUST be rejected (SM-B4a)
	if _, err := ResolveReportTargetUUID(api.RoleClient, "agent-A", "agent-B"); err == nil {
		t.Fatalf("expected RoleClient UUID spoofing to be rejected")
	}
	// RoleAdmin may specify target UUID
	if got, err := ResolveReportTargetUUID(api.RoleAdmin, "", "agent-B"); err != nil || got != "agent-B" {
		t.Fatalf("expected RoleAdmin target agent-B, got %q err=%v", got, err)
	}
}

func TestReadMaybeCompressedBody_BlocksGzipBomb(t *testing.T) {
	// Build a 10 MiB zero-filled gzip bomb (~10 KiB compressed)
	var compressed bytes.Buffer
	zw := gzip.NewWriter(&compressed)
	_, _ = zw.Write(make([]byte, 10*1024*1024))
	_ = zw.Close()

	req := httptest.NewRequest("POST", "/api/clients/v2/rpc", bytes.NewReader(compressed.Bytes()))
	req.Header.Set("Content-Encoding", "gzip")

	_, err := ReadMaybeCompressedBody(req)
	if !errors.Is(err, errBodyTooLarge) {
		t.Fatalf("expected errBodyTooLarge for 10 MiB gzip bomb, got %v", err)
	}
}
