package config

import (
	"testing"
)

func TestConfig_WriteThroughCacheAndCorruptJSONFallback(t *testing.T) {
	defer ResetCache()

	// Seed cache with corrupt JSON for record_enabled and record_preserve_time (SM-B6b)
	SeedCacheForTest(map[string]string{
		RecordEnabledKey:      `"not_a_bool"`,
		RecordPreserveTimeKey: `"not_an_int"`,
		SitenameKey:           `"CustomSite"`,
		PrivateSiteKey:        `true`,
	})

	settings, err := GetManyAs[Settings]()
	if err != nil {
		t.Fatalf("GetManyAs failed: %v", err)
	}
	if !settings.RecordEnabled {
		t.Fatalf("expected corrupt record_enabled to fall back to default true, got false")
	}
	if settings.RecordPreserveTime != 720 {
		t.Fatalf("expected corrupt record_preserve_time to fall back to default 720, got %d", settings.RecordPreserveTime)
	}
	if settings.Sitename != "CustomSite" || !settings.PrivateSite {
		t.Fatalf("expected valid keys to load normally, got %+v", settings)
	}

	// Verify write-through cache updates immediately on Set (with nil DB in offline test)
	if err := Set(PrivateSiteKey, false); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	gotPrivate, err := GetAs[bool](PrivateSiteKey, true)
	if err != nil || gotPrivate != false {
		t.Fatalf("expected immediate cache update to false, got val=%v err=%v", gotPrivate, err)
	}
}
