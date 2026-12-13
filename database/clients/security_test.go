package clients

import (
	"math"
	"testing"

	v1 "github.com/komari-monitor/komari/protocol/v1"
)

func TestFilterClientBasicInfoUpdate_Whitelist(t *testing.T) {
	raw := map[string]interface{}{
		"uuid":          "node-1",
		"cpu_name":      "AMD EPYC",
		"os":            "Ubuntu 24.04",
		"mem_total":     int64(16 << 30),
		"ipv4":          "203.0.113.10",
		"token":         "ATTACKER_TOKEN",
		"price":         0.0,
		"billing_cycle": 999,
		"expired_at":    "2099-01-01",
		"traffic_limit": int64(0),
		"hidden":        true,
		"weight":        9999,
		"name":          "PWNED",
		"public_remark": "hacked",
	}
	got := FilterClientBasicInfoUpdate(raw)
	for _, allowed := range []string{"cpu_name", "os", "mem_total", "ipv4"} {
		if _, ok := got[allowed]; !ok {
			t.Fatalf("expected whitelisted field %q to be kept", allowed)
		}
	}
	for _, forbidden := range []string{"uuid", "token", "price", "billing_cycle", "expired_at", "traffic_limit", "hidden", "weight", "name", "public_remark"} {
		if _, ok := got[forbidden]; ok {
			t.Fatalf("expected sensitive/admin field %q to be stripped", forbidden)
		}
	}
}

func TestReportVerify_RejectsNaNAndInf(t *testing.T) {
	rNaN := v1.Report{CPU: v1.CPUReport{Usage: math.NaN()}}
	if err := ReportVerify(rNaN); err == nil {
		t.Fatalf("expected NaN CPU.Usage to be rejected")
	}
	rInf := v1.Report{Load: v1.LoadReport{Load1: math.Inf(1)}}
	if err := ReportVerify(rInf); err == nil {
		t.Fatalf("expected +Inf Load.Load1 to be rejected")
	}
	rGPUNaN := v1.Report{GPU: &v1.GPUDetailReport{AverageUsage: math.NaN()}}
	if err := ReportVerify(rGPUNaN); err == nil {
		t.Fatalf("expected NaN GPU.AverageUsage to be rejected")
	}
	rValid := v1.Report{CPU: v1.CPUReport{Usage: 42.5}, Load: v1.LoadReport{Load1: 1.2}}
	if err := ReportVerify(rValid); err != nil {
		t.Fatalf("expected valid report to pass, got %v", err)
	}
}
