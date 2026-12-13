package log

import (
	"strings"
	"testing"
)

func TestSanitizeRawQuery(t *testing.T) {
	raw := "token=agent_secret_123&hours=24&Authorization=Bearer+xyz&code=999999&temp_key=tmp_abc&appkey=qq_secret"
	got := SanitizeRawQuery(raw)
	for _, secret := range []string{"agent_secret_123", "xyz", "999999", "tmp_abc", "qq_secret"} {
		if strings.Contains(got, secret) {
			t.Fatalf("expected secret %q to be redacted in %q", secret, got)
		}
	}
	if !strings.Contains(got, "hours=24") {
		t.Fatalf("expected non-sensitive param hours=24 preserved in %q", got)
	}
}

func TestColorHelpers_PreserveLiteralPercent(t *testing.T) {
	fn := Yellow
	got := fn("value=%20test")
	if strings.Contains(got, "%!") {
		t.Fatalf("Yellow interpreted literal percent as format verb: %q", got)
	}
	if !strings.Contains(got, "value=%20test") {
		t.Fatalf("expected literal string preserved, got: %q", got)
	}
}
