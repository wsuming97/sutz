package api

import (
	"testing"
	"time"
)

func TestAuthRateLimiter_BlocksAndResets(t *testing.T) {
	limiter := NewAuthRateLimiter(3, 5*time.Minute, 10*time.Minute)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	for i := 0; i < 3; i++ {
		if !limiter.Allow("ip:1.2.3.4", now) {
			t.Fatalf("attempt %d should be allowed", i)
		}
		limiter.RecordFailure("ip:1.2.3.4", now)
	}

	if limiter.Allow("ip:1.2.3.4", now.Add(1*time.Minute)) {
		t.Fatalf("expected key to be locked out after 3 failures")
	}
	if !limiter.Allow("ip:1.2.3.4", now.Add(11*time.Minute)) {
		t.Fatalf("expected key to unlock after lockout expires")
	}

	limiter.RecordFailure("acct:1.2.3.4:admin", now)
	limiter.RecordFailure("acct:1.2.3.4:admin", now)
	limiter.RecordFailure("acct:1.2.3.4:admin", now)
	limiter.Reset("acct:1.2.3.4:admin")
	if !limiter.Allow("acct:1.2.3.4:admin", now) {
		t.Fatalf("expected Reset to clear rate limit bucket")
	}
}
