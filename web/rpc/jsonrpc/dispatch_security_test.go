package jsonrpc

import (
	"testing"

	"github.com/komari-monitor/komari/pkg/rpc"
)

func TestIsAllowedOnPrivateSite(t *testing.T) {
	guest := &rpc.ContextMeta{Permission: rpc.RoleGuest}
	for _, allowed := range []string{
		"public:getPublicSettings",
		"public:getMe",
		"public:getVersion",
		"common:getPublicInfo",
		"common:getMe",
		"common:getVersion",
	} {
		if !IsAllowedOnPrivateSite(guest, allowed) {
			t.Fatalf("expected %q to be allowed on private_site=true for login/setup UI", allowed)
		}
	}

	for _, denied := range []string{
		"public:getNodesInformation",
		"public:getClientRecentRecords",
		"common:getRecords",
		"admin:exec",
	} {
		if IsAllowedOnPrivateSite(guest, denied) {
			t.Fatalf("expected %q to be blocked for unauthenticated guest on private_site=true", denied)
		}
	}

	// Valid temp_key share permits guest read methods
	tempGuest := &rpc.ContextMeta{Permission: rpc.RoleGuest, TempShareValid: true}
	if !IsAllowedOnPrivateSite(tempGuest, "public:getNodesInformation") {
		t.Fatalf("expected TempShareValid=true to allow access on private_site=true")
	}
}
