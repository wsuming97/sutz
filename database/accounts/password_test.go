package accounts

import (
	"strings"
	"testing"
)

func TestPasswordHash_BcryptAndLegacyUpgrade(t *testing.T) {
	pw := "CorrectHorseBatteryStaple! 123"
	hashed, err := HashPassword(pw)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !strings.HasPrefix(hashed, "$2a$") && !strings.HasPrefix(hashed, "$2b$") {
		t.Fatalf("expected bcrypt hash prefix, got %q", hashed)
	}

	ok, upgrade := VerifyPasswordHash(hashed, pw)
	if !ok || upgrade {
		t.Fatalf("expected bcrypt hash to verify without upgrade, got ok=%v upgrade=%v", ok, upgrade)
	}
	if ok, _ := VerifyPasswordHash(hashed, "wrong"); ok {
		t.Fatalf("expected wrong password to fail verification")
	}

	// Legacy SHA-256 hash should still verify and signal transparent upgrade
	legacy := legacyHashPasswd(pw)
	ok, upgrade = VerifyPasswordHash(legacy, pw)
	if !ok || !upgrade {
		t.Fatalf("expected legacy hash to verify with needsUpgrade=true, got ok=%v upgrade=%v", ok, upgrade)
	}
}
