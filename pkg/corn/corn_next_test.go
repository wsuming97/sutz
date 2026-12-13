package corn

import (
	"testing"
	"time"
)

func naiveCronNext(s cronSchedule, t time.Time) time.Time {
	next := t.Truncate(time.Second).Add(time.Second)
	limit := next.Add(366 * 24 * time.Hour)
	for next.Before(limit) {
		if s.match(next) {
			return next
		}
		next = next.Add(time.Second)
	}
	return time.Time{}
}

func TestCronNext_MatchesReferenceAndFastMonthly(t *testing.T) {
	cases := []struct {
		name string
		spec string
		base time.Time
	}{
		{"MonthlyFirst", "0 0 0 1 * *", time.Date(2026, 3, 1, 0, 0, 1, 0, time.UTC)},
		{"EveryFiveMin", "0 */5 * * * *", time.Date(2026, 6, 15, 10, 12, 34, 0, time.UTC)},
		{"Day31SkipsShortMonth", "0 30 8 31 * *", time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)},
		{"DomAndDowIntersection", "0 0 9 13 * 5", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		{"YearBoundary", "0 0 0 1 1 *", time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)},
		{"LeapYearFeb29", "0 0 12 29 2 *", time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sched, err := Parse(tc.spec)
			if err != nil {
				t.Fatalf("Parse(%q) failed: %v", tc.spec, err)
			}
			cs := sched.(cronSchedule)
			start := time.Now()
			got := cs.Next(tc.base)
			elapsed := time.Since(start)
			want := naiveCronNext(cs, tc.base)
			if !got.Equal(want) {
				t.Fatalf("Next(%s) mismatch: got=%s want=%s", tc.spec, got, want)
			}
			if tc.name == "MonthlyFirst" && elapsed > 10*time.Millisecond {
				t.Fatalf("expected fast field-jumping Next(), took %v", elapsed)
			}
		})
	}
}
