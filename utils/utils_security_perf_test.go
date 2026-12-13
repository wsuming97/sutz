package utils

import (
	"math/rand"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/komari-monitor/komari/database/models"
	v1 "github.com/komari-monitor/komari/protocol/v1"
)

func referenceAverageReport(uuid string, t time.Time, records []v1.Report, topPercentage float64) models.Record {
	if len(records) == 0 {
		return models.Record{}
	}
	cp := append([]v1.Report(nil), records...)
	count := len(cp)
	k := count
	if topPercentage > 0 && topPercentage <= 1 {
		k = int(float64(count) * topPercentage)
		if k == 0 {
			k = 1
		}
	}
	latestIdx := latestReportIndex(cp)
	latest := cp[latestIdx]

	sumFloat := func(get func(v1.Report) float32) float32 {
		if topPercentage > 0 && topPercentage <= 1 {
			sort.Slice(cp, func(i, j int) bool { return get(cp[i]) > get(cp[j]) })
		}
		var s float32
		for i := 0; i < k; i++ {
			s += get(cp[i])
		}
		return s / float32(k)
	}
	sumInt := func(get func(v1.Report) int64) int64 {
		if topPercentage > 0 && topPercentage <= 1 {
			sort.Slice(cp, func(i, j int) bool { return get(cp[i]) > get(cp[j]) })
		}
		var s int64
		for i := 0; i < k; i++ {
			s += get(cp[i])
		}
		return s / int64(k)
	}

	return models.Record{
		Client:         uuid,
		Time:           models.FromTime(t),
		Cpu:            sumFloat(func(r v1.Report) float32 { return float32(r.CPU.Usage) }),
		Gpu:            sumFloat(func(r v1.Report) float32 { if r.GPU != nil { return float32(r.GPU.AverageUsage) }; return 0 }),
		Ram:            sumInt(func(r v1.Report) int64 { return r.Ram.Used }),
		RamTotal:       latest.Ram.Total,
		Swap:           sumInt(func(r v1.Report) int64 { return r.Swap.Used }),
		SwapTotal:      latest.Swap.Total,
		Load:           sumFloat(func(r v1.Report) float32 { return float32(r.Load.Load1) }),
		Temp:           0,
		Disk:           sumInt(func(r v1.Report) int64 { return r.Disk.Used }),
		DiskTotal:      latest.Disk.Total,
		NetIn:          sumInt(func(r v1.Report) int64 { return r.Network.Down }),
		NetOut:         sumInt(func(r v1.Report) int64 { return r.Network.Up }),
		NetTotalUp:     latest.Network.TotalUp,
		NetTotalDown:   latest.Network.TotalDown,
		Process:        int(sumInt(func(r v1.Report) int64 { return int64(r.Process) })),
		Connections:    int(sumInt(func(r v1.Report) int64 { return int64(r.Connections.TCP) })),
		ConnectionsUdp: int(sumInt(func(r v1.Report) int64 { return int64(r.Connections.UDP) })),
	}
}

func makeReportsForTest(n int, withGPU bool) []v1.Report {
	base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	out := make([]v1.Report, n)
	for i := 0; i < n; i++ {
		var gpu *v1.GPUDetailReport
		if withGPU && i%3 != 0 {
			gpu = &v1.GPUDetailReport{Count: 1, AverageUsage: float64((i*29)%100) + 0.25}
		}
		out[i] = v1.Report{
			UUID:      "node-001",
			UpdatedAt: base.Add(time.Duration(i) * time.Second),
			CPU:       v1.CPUReport{Usage: float64((i*37)%100) + 0.5},
			GPU:       gpu,
			Load:      v1.LoadReport{Load1: float64((i*13)%8) + 0.1},
			Ram:       v1.RamReport{Total: 16 << 30, Used: int64((i*1048576)%8192) << 20},
			Swap:      v1.RamReport{Total: 4 << 30, Used: int64((i*512)%2048) << 20},
			Disk:      v1.DiskReport{Total: 500 << 30, Used: int64((i*4096)%250000) << 20},
			Network: v1.NetworkReport{
				Up:        int64((i * 12345) % 1000000),
				Down:      int64((i * 54321) % 2000000),
				TotalUp:   int64(i) * 1000000,
				TotalDown: int64(i) * 2000000,
			},
			Process:     100 + (i % 50),
			Connections: v1.ConnectionsReport{TCP: 200 + (i % 100), UDP: 10 + (i % 20)},
		}
	}
	return out
}

func TestAverageReport_FullRecordEquivalence(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 1, 0, 0, time.UTC)
	cases := []struct {
		name    string
		n       int
		withGPU bool
		top     float64
	}{
		{"Empty", 0, false, 0.3},
		{"Single_Top30", 1, true, 0.3},
		{"Single_FullAvg", 1, true, 0},
		{"Sixty_NoGPU_Top30", 60, false, 0.3},
		{"Sixty_WithGPU_Top30", 60, true, 0.3},
		{"Sixty_WithGPU_FullAvg", 60, true, 0},
		{"Sixty_WithGPU_Top100", 60, true, 1.0},
		{"Sixty_WithGPU_Clamp1", 60, true, 0.01},
		{"Hundred_HeapPath_Top30", 100, true, 0.3},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := makeReportsForTest(tc.n, tc.withGPU)
			orig := append([]v1.Report(nil), src...)
			got := AverageReport("node-001", now, src, tc.top)
			want := referenceAverageReport("node-001", now, orig, tc.top)
			if got != want {
				t.Fatalf("mismatch:\nwant=%+v\ngot =%+v", want, got)
			}
			for i := range src {
				if src[i].UpdatedAt != orig[i].UpdatedAt || src[i].Connections.UDP != orig[i].Connections.UDP {
					t.Fatalf("AverageReport mutated caller slice at index %d", i)
				}
			}
		})
	}

	t.Run("ResizedCapacityUsesLatestTimestamp", func(t *testing.T) {
		recs := []v1.Report{
			{UpdatedAt: now.Add(-2 * time.Second), Ram: v1.RamReport{Total: 1000, Used: 500}, Swap: v1.RamReport{Total: 100}, Disk: v1.DiskReport{Total: 5000}, Connections: v1.ConnectionsReport{UDP: 999}},
			{UpdatedAt: now, Ram: v1.RamReport{Total: 2000, Used: 800}, Swap: v1.RamReport{Total: 200}, Disk: v1.DiskReport{Total: 9000}, Connections: v1.ConnectionsReport{UDP: 1}},
		}
		got := AverageReport("u1", now, recs, 0.5)
		if got.RamTotal != 2000 || got.SwapTotal != 200 || got.DiskTotal != 9000 {
			t.Fatalf("expected latest totals (2000/200/9000), got %+v", got)
		}
	})
}

func naiveLevenshtein(a, b []rune) int {
	la, lb := len(a), len(b)
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if ins := curr[j-1] + 1; ins < m {
				m = ins
			}
			if sub := prev[j-1] + cost; sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

func referenceDataMasking(str string, private []string) string {
	if str == "" || len(private) == 0 {
		return str
	}
	runes := []rune(str)
	n := len(runes)
	toMask := make([]bool, n)
	seen := map[string]struct{}{}
	for _, w := range private {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		if _, ok := seen[w]; ok {
			continue
		}
		seen[w] = struct{}{}
		wr := []rune(w)
		wl := len(wr)
		if wl == 0 || wl > n {
			continue
		}
		for i := 0; i <= n-wl; i++ {
			if allMasked(toMask[i : i+wl]) {
				continue
			}
			d := naiveLevenshtein(runes[i:i+wl], wr)
			if 1-float64(d)/float64(wl) >= 0.8 {
				for k := 0; k < wl; k++ {
					toMask[i+k] = true
				}
			}
		}
	}
	var b strings.Builder
	for i := 0; i < n; {
		if toMask[i] {
			start := i
			for i < n && toMask[i] {
				i++
			}
			if i-start > 5 {
				b.WriteRune(runes[start])
				b.WriteString("********")
				b.WriteRune(runes[i-1])
			} else {
				b.WriteString("********")
			}
		} else {
			b.WriteRune(runes[i])
			i++
		}
	}
	return b.String()
}

func TestDataMasking_FuzzySemanticsEquivalence(t *testing.T) {
	// Verify fuzzy variants are still masked (must NOT degrade to exact replacement).
	secret := "ghs_SuperSecretTokenValue1234567890"
	mutated := "ghs_SuperSecretTokenValue123456789X"
	masked := DataMasking("token="+mutated, []string{secret})
	if strings.Contains(masked, mutated) {
		t.Fatalf("DataMasking failed to mask 1-char mutated secret: %q", masked)
	}

	fixedCases := []struct {
		name    string
		str     string
		private []string
	}{
		{"Empty", "", []string{"abc"}},
		{"NoPrivate", "hello world", nil},
		{"BlankPrivate", "hello world", []string{"", "   "}},
		{"ExactShort", "token=abcde!", []string{"abcde"}},
		{"ExactLong", "token=" + secret + "!", []string{secret}},
		{"Fuzzy1Char", "err " + mutated + " end", []string{secret}},
		{"FuzzyBoundaryExact08", "xx abcde12345 yy abcdX1234X zz abcdX123XX", []string{"abcde12345"}},
		{"FuzzyShift", "prefix ghs_SuperSecretTokenValue123456780Z suffix", []string{secret}},
		{"Overlapping", "aa 1234567890 4567890abc bb", []string{"1234567890", "4567890abc", "1234567890"}},
		{"UnicodeCJKAndEmoji", "日志: 密码是🔑超级机密口令123456 近似🔑超级机密口令12345X 结束", []string{"🔑超级机密口令123456"}},
		{"SecretLongerThanText", "short", []string{"very_long_secret_string"}},
	}
	for _, tc := range fixedCases {
		t.Run(tc.name, func(t *testing.T) {
			want := referenceDataMasking(tc.str, tc.private)
			got := DataMasking(tc.str, tc.private)
			if got != want {
				t.Fatalf("mismatch:\nwant=%q\ngot =%q", want, got)
			}
		})
	}

	rng := rand.New(rand.NewSource(20261210))
	asciiAlpha := []rune("abcdef012345_")
	mixedAlpha := []rune("abcde密令🔑123")
	for iter := 0; iter < 200; iter++ {
		alpha := asciiAlpha
		if iter%2 == 1 {
			alpha = mixedAlpha
		}
		textRunes := make([]rune, 10+rng.Intn(80))
		for i := range textRunes {
			textRunes[i] = alpha[rng.Intn(len(alpha))]
		}
		secrets := make([]string, 1+rng.Intn(3))
		for s := range secrets {
			sec := make([]rune, 3+rng.Intn(12))
			for j := range sec {
				sec[j] = alpha[rng.Intn(len(alpha))]
			}
			secrets[s] = string(sec)
			if rng.Intn(2) == 0 && len(sec) < len(textRunes) {
				pos := rng.Intn(len(textRunes) - len(sec))
				copy(textRunes[pos:pos+len(sec)], sec)
				for m := 0; m < rng.Intn(3); m++ {
					textRunes[pos+rng.Intn(len(sec))] = alpha[rng.Intn(len(alpha))]
				}
			}
		}
		text := string(textRunes)
		if got, want := DataMasking(text, secrets), referenceDataMasking(text, secrets); got != want {
			t.Fatalf("fuzz iter %d mismatch:\nwant=%q\ngot =%q", iter, want, got)
		}
	}
}
