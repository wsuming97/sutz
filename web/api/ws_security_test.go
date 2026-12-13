package api

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	v1 "github.com/komari-monitor/komari/protocol/v1"
	agent_runtime "github.com/komari-monitor/komari/web/agent"
)

func TestBuildClientsPayload_DoesNotMutateSharedPointer(t *testing.T) {
	uuid := "ws-test-node-01"
	orig := &v1.Report{UUID: uuid, CPU: v1.CPUReport{Usage: 0}}
	agent_runtime.SetLatestReport(uuid, orig)
	defer agent_runtime.DeleteLatestReport(uuid)

	snap := buildClientsPayload(true, nil, "")
	if snap.Data[uuid].UUID != "" || snap.Data[uuid].CPU.Usage != 0.01 {
		t.Fatalf("expected snapshot copy to sanitize UUID and zero CPU, got %+v", snap.Data[uuid])
	}

	// Verify shared pointer in agent_runtime was NOT mutated in place (SM-B9)
	after := agent_runtime.GetLatestReport()[uuid]
	if after.UUID != uuid || after.CPU.Usage != 0 {
		t.Fatalf("shared *v1.Report was mutated in place: UUID=%q CPU.Usage=%v", after.UUID, after.CPU.Usage)
	}
}

func TestExtract2FACode_SupportsSharedContractCodeField(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/admin/2fa/disable", bytes.NewBufferString(`{"code":"654321"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	if got := Extract2FACode(c); got != "654321" {
		t.Fatalf("expected Extract2FACode to read JSON 'code' field, got %q", got)
	}
}
