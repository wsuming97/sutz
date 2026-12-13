package models

import (
	"testing"
	"time"
)

func TestLocalTime_LexicographicalOrderingAndEquality(t *testing.T) {
	loc := GetAppLocation()
	early := time.Date(2026, 6, 15, 1, 0, 0, 0, loc)
	late := time.Date(2026, 6, 15, 23, 59, 59, 0, loc)

	earlyVal, err := FromTime(early).Value()
	if err != nil {
		t.Fatal(err)
	}
	lateVal, err := FromTime(late).Value()
	if err != nil {
		t.Fatal(err)
	}
	if !(earlyVal.(string) < lateVal.(string)) {
		t.Fatalf("expected early LocalTime (%q) < late LocalTime (%q)", earlyVal, lateVal)
	}

	// Equality check for compaction time slots (SM-B13a)
	slot1, _ := FromTime(early).Value()
	slot2, _ := FromTime(early).Value()
	if slot1.(string) != slot2.(string) {
		t.Fatalf("expected identical LocalTime formatting, got %q vs %q", slot1, slot2)
	}
}
