package main

import (
	"math"
	"strconv"
	"testing"
	"time"

	"gosuda.org/gstime/core"
)

func TestDefaultLeapHistory(t *testing.T) {
	lh := DefaultLeapHistory()
	if lh == nil {
		t.Fatal("DefaultLeapHistory returned nil")
	}
	if lh.InitialTaiMinusUtc != 10 {
		t.Fatalf("InitialTaiMinusUtc = %d, want 10", lh.InitialTaiMinusUtc)
	}
	if len(lh.Entries) != 27 {
		t.Fatalf("len(Entries) = %d, want 27", len(lh.Entries))
	}
	firstExpected := time.Date(1972, 7, 1, 0, 0, 0, 0, time.UTC).Unix()
	lastExpected := time.Date(2017, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	if lh.Entries[0].TransitionUnixSecond != firstExpected {
		t.Errorf("first leap transition = %d, want %d", lh.Entries[0].TransitionUnixSecond, firstExpected)
	}
	if lh.Entries[len(lh.Entries)-1].TransitionUnixSecond != lastExpected {
		t.Errorf("last leap transition = %d, want %d", lh.Entries[len(lh.Entries)-1].TransitionUnixSecond, lastExpected)
	}
}

func TestComputeSample(t *testing.T) {
	// Symmetric network: client is 50ms behind server, 20ms total RTT, 2ms server processing.
	// t0 = 1700000000000 ms (1700000000000000000 ns)
	// t1 = t0 + 50ms + 10ms = 1700000000060000000 ns
	// t2 = t1 + 2ms         = 1700000000062000000 ns
	// t3 = t0 + 22ms        = 1700000000022 ms
	t0Ms := 1700000000000.0
	t3Ms := 1700000000022.0
	t1Str := "1700000000060000000"
	t2Str := "1700000000062000000"

	res := ComputeSample(t0Ms, t1Str, t2Str, t3Ms)
	if !res.OK {
		t.Fatalf("ComputeSample failed: %s", res.Error)
	}
	if res.OffsetNs != 50_000_000 {
		t.Errorf("OffsetNs = %d, want 50000000", res.OffsetNs)
	}
	if res.OffsetNsStr != "50000000" {
		t.Errorf("OffsetNsStr = %q, want %q", res.OffsetNsStr, "50000000")
	}
	if res.ServerProcNs != 2_000_000 {
		t.Errorf("ServerProcNs = %d, want 2000000", res.ServerProcNs)
	}
	if res.RttNs != 20_000_000 {
		t.Errorf("RttNs = %d, want 20000000", res.RttNs)
	}
	if res.ErrorNs != 10_000_000 {
		t.Errorf("ErrorNs = %d, want 10000000", res.ErrorNs)
	}
}

func TestComputeSampleNegativeOffsetAndRttClamp(t *testing.T) {
	// Client ahead of server by 12.5ms, negative RTT (clock step) clamped to 0.
	t0Ms := 1700000000100.0
	t3Ms := 1700000000101.0 // total elapsed 1ms
	t1Str := "1700000000087500000"
	t2Str := "1700000000090500000" // server proc 3ms > elapsed 1ms

	res := ComputeSample(t0Ms, t1Str, t2Str, t3Ms)
	if !res.OK {
		t.Fatalf("ComputeSample failed: %s", res.Error)
	}
	// (t1 - t0) = -12_500_000, (t2 - t3) = -10_500_000 -> avg = -11_500_000
	if res.OffsetNs != -11_500_000 {
		t.Errorf("OffsetNs = %d, want -11500000", res.OffsetNs)
	}
	if res.RttNs != 0 {
		t.Errorf("RttNs = %d, want 0 (clamped)", res.RttNs)
	}
	if res.ErrorNs != 0 {
		t.Errorf("ErrorNs = %d, want 0", res.ErrorNs)
	}
}

func TestComputeSampleSubMillisecondPrecision(t *testing.T) {
	// Sub-millisecond epoch timestamps should preserve nanosecond precision without float64 * 1e6 loss.
	t0Ms := 1700000000000.25
	t3Ms := 1700000000001.75
	t1Str := "1700000000000750000"
	t2Str := "1700000000001250000"

	res := ComputeSample(t0Ms, t1Str, t2Str, t3Ms)
	if !res.OK {
		t.Fatalf("ComputeSample failed: %s", res.Error)
	}
	if res.T0Ns != 1700000000000250000 {
		t.Errorf("T0Ns = %d, want 1700000000000250000", res.T0Ns)
	}
	if res.T3Ns != 1700000000001750000 {
		t.Errorf("T3Ns = %d, want 1700000000001750000", res.T3Ns)
	}
	if res.OffsetNs != 0 {
		t.Errorf("OffsetNs = %d, want 0", res.OffsetNs)
	}
	if res.RttNs != 1_000_000 {
		t.Errorf("RttNs = %d, want 1000000", res.RttNs)
	}
}

func TestComputeSampleErrors(t *testing.T) {
	if res := ComputeSample(math.NaN(), "100", "200", 1.0); res.OK {
		t.Error("expected NaN t0Ms to fail")
	}
	if res := ComputeSample(1.0, "100", "200", math.Inf(1)); res.OK {
		t.Error("expected Inf t3Ms to fail")
	}
	if res := ComputeSample(1.0, "not-a-number", "200", 2.0); res.OK {
		t.Error("expected invalid t1NsStr to fail")
	}
	if res := ComputeSample(1.0, "100", "", 2.0); res.OK {
		t.Error("expected empty t2NsStr to fail")
	}
}

func TestIntersectNormal(t *testing.T) {
	samples := []SampleInput{
		{OffsetNs: 100, ErrorNs: 30}, // [70, 130]
		{OffsetNs: 110, ErrorNs: 25}, // [85, 135]
		{OffsetNs: 95, ErrorNs: 20},  // [75, 115]
	}
	res := Intersect(samples)
	if !res.OK {
		t.Fatal("Intersect failed")
	}
	// Common intersection of all 3 is [85, 115] -> offset 100, error 15.
	if res.LowerNs != 85 || res.UpperNs != 115 {
		t.Errorf("interval = [%d, %d], want [85, 115]", res.LowerNs, res.UpperNs)
	}
	if res.OffsetNs != 100 || res.ErrorNs != 15 {
		t.Errorf("offset/error = (%d, %d), want (100, 15)", res.OffsetNs, res.ErrorNs)
	}
	if res.ValidCount != 3 || res.TotalCount != 3 {
		t.Errorf("counts = %d/%d, want 3/3", res.ValidCount, res.TotalCount)
	}
	for i, in := range res.Inliers {
		if !in {
			t.Errorf("Inliers[%d] = false, want true", i)
		}
	}
}

func TestIntersectWithOutliers(t *testing.T) {
	samples := []SampleInput{
		{OffsetNs: 1000, ErrorNs: 100},  // [900, 1100]  inlier
		{OffsetNs: 1050, ErrorNs: 100},  // [950, 1150]  inlier
		{OffsetNs: 980, ErrorNs: 80},    // [900, 1060]  inlier
		{OffsetNs: 5000, ErrorNs: 50},   // [4950, 5050] outlier
		{OffsetNs: -3000, ErrorNs: 100}, // [-3100, -2900] outlier
	}
	res := Intersect(samples)
	if !res.OK {
		t.Fatal("Intersect failed")
	}
	// Overlap of the 3 agreeing samples is [950, 1060] -> offset 1005, error 55.
	if res.LowerNs != 950 || res.UpperNs != 1060 {
		t.Errorf("interval = [%d, %d], want [950, 1060]", res.LowerNs, res.UpperNs)
	}
	if res.OffsetNs != 1005 || res.ErrorNs != 55 {
		t.Errorf("offset/error = (%d, %d), want (1005, 55)", res.OffsetNs, res.ErrorNs)
	}
	if res.ValidCount != 3 || res.TotalCount != 5 {
		t.Errorf("counts = %d/%d, want 3/5", res.ValidCount, res.TotalCount)
	}
	wantInliers := []bool{true, true, true, false, false}
	for i, want := range wantInliers {
		if res.Inliers[i] != want {
			t.Errorf("Inliers[%d] = %v, want %v", i, res.Inliers[i], want)
		}
	}
}

func TestIntersectEdgeCases(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		res := Intersect(nil)
		if res.OK || res.TotalCount != 0 {
			t.Errorf("empty Intersect = %+v, want OK=false", res)
		}
	})

	t.Run("single sample", func(t *testing.T) {
		res := Intersect([]SampleInput{{OffsetNs: -42, ErrorNs: 10}})
		if !res.OK || res.LowerNs != -52 || res.UpperNs != -32 || res.OffsetNs != -42 || res.ErrorNs != 10 {
			t.Errorf("single Intersect = %+v", res)
		}
	})

	t.Run("touching closed intervals", func(t *testing.T) {
		res := Intersect([]SampleInput{
			{OffsetNs: 5, ErrorNs: 5},  // [0, 10]
			{OffsetNs: 15, ErrorNs: 5}, // [10, 20]
		})
		if !res.OK || res.LowerNs != 10 || res.UpperNs != 10 || res.ValidCount != 2 {
			t.Errorf("touching Intersect = %+v, want [10, 10] with ValidCount=2", res)
		}
	})

	t.Run("all negative error", func(t *testing.T) {
		res := Intersect([]SampleInput{{OffsetNs: 10, ErrorNs: -5}})
		if res.OK || res.ValidCount != 0 || res.TotalCount != 1 {
			t.Errorf("negative error Intersect = %+v, want OK=false", res)
		}
	})
}

func TestEvaluateAssureWithServerInterval(t *testing.T) {
	// Server interval [1000, 1020] (server eps = 10), client error = 5
	// -> Total interval [995, 1025], TotalEpsilon = 15.
	tests := []struct {
		name       string
		target     string
		wantAfter  string
		wantBefore string
	}{
		{"target strictly before earliest", "994", "CertainYes", "CertainNo"},
		{"target equals earliest", "995", "Unknown", "CertainNo"},
		{"target inside interval", "1010", "Unknown", "Unknown"},
		{"target equals latest", "1025", "CertainNo", "Unknown"},
		{"target strictly after latest", "1026", "CertainNo", "CertainYes"},
		{"no target", "", "Unknown", "Unknown"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := EvaluateAssure("950", "60", "5", "1000", "1020", tc.target)
			if !res.OK {
				t.Fatalf("EvaluateAssure failed: %s", res.Error)
			}
			if !res.HasServerInterval {
				t.Error("expected HasServerInterval=true")
			}
			if res.TotalEarliestNs != 995 || res.TotalLatestNs != 1025 || res.TotalEpsilonNs != 15 {
				t.Errorf("total interval = [%d, %d] eps=%d, want [995, 1025] eps=15",
					res.TotalEarliestNs, res.TotalLatestNs, res.TotalEpsilonNs)
			}
			if res.AfterDecision != tc.wantAfter {
				t.Errorf("AfterDecision = %q, want %q", res.AfterDecision, tc.wantAfter)
			}
			if res.BeforeDecision != tc.wantBefore {
				t.Errorf("BeforeDecision = %q, want %q", res.BeforeDecision, tc.wantBefore)
			}
		})
	}
}

func TestEvaluateAssureFallbackWithoutServerInterval(t *testing.T) {
	// clientNow = 2000, offset = -100, error = 25 -> estimate = 1900, interval [1875, 1925].
	res := EvaluateAssure("2000", "-100", "25", "", "", "1800")
	if !res.OK {
		t.Fatalf("EvaluateAssure fallback failed: %s", res.Error)
	}
	if res.HasServerInterval {
		t.Error("expected HasServerInterval=false")
	}
	if res.TotalEarliestNs != 1875 || res.TotalLatestNs != 1925 || res.TotalEpsilonNs != 25 {
		t.Errorf("fallback interval = [%d, %d] eps=%d, want [1875, 1925] eps=25",
			res.TotalEarliestNs, res.TotalLatestNs, res.TotalEpsilonNs)
	}
	if res.AfterDecision != "CertainYes" || res.BeforeDecision != "CertainNo" {
		t.Errorf("decisions = (%s, %s), want (CertainYes, CertainNo)", res.AfterDecision, res.BeforeDecision)
	}

	// Invalid server interval (earliest > latest).
	bad := EvaluateAssure("2000", "0", "10", "5000", "4000", "4500")
	if bad.OK {
		t.Error("expected serverEarliest > serverLatest to fail")
	}
}

func TestFormatGstInstant(t *testing.T) {
	lh := DefaultLeapHistory()

	t.Run("normal post-2017 instant", func(t *testing.T) {
		utc := core.UtcLabel{
			Date:          core.GregorianDate{Year: 2026, Month: 12, Day: 5},
			SecondOfDay:   1*3600 + 44*60 + 57,
			Nanos:         123456789,
			LeapHistoryID: lh.ID,
		}
		inst, err := lh.UtcToGstInstant(utc)
		if err != nil {
			t.Fatalf("UtcToGstInstant: %v", err)
		}

		res := FormatGstInstant(strconv.FormatInt(int64(inst), 10))
		if !res.OK {
			t.Fatalf("FormatGstInstant failed: %s", res.Error)
		}
		if res.IsoUtc != "2026-12-05T01:44:57.123456789Z" {
			t.Errorf("IsoUtc = %q, want %q", res.IsoUtc, "2026-12-05T01:44:57.123456789Z")
		}
		wantUnix := time.Date(2026, 12, 5, 1, 44, 57, 123456789, time.UTC).UnixNano()
		if res.UnixNanos != wantUnix {
			t.Errorf("UnixNanos = %d, want %d", res.UnixNanos, wantUnix)
		}
		if res.IsLeapSecond {
			t.Error("IsLeapSecond = true, want false")
		}
		if res.TaiMinusUtc != 37 {
			t.Errorf("TaiMinusUtc = %d, want 37", res.TaiMinusUtc)
		}
	})

	t.Run("2016-12-31 positive leap second", func(t *testing.T) {
		leapUtc := core.UtcLabel{
			Date:          core.GregorianDate{Year: 2016, Month: 12, Day: 31},
			SecondOfDay:   86400, // 23:59:60
			Nanos:         500_000_000,
			LeapHistoryID: lh.ID,
		}
		inst, err := lh.UtcToGstInstant(leapUtc)
		if err != nil {
			t.Fatalf("UtcToGstInstant leap second: %v", err)
		}

		res := FormatGstInstant(strconv.FormatInt(int64(inst), 10))
		if !res.OK {
			t.Fatalf("FormatGstInstant failed: %s", res.Error)
		}
		if res.IsoUtc != "2016-12-31T23:59:60.500000000Z" {
			t.Errorf("IsoUtc = %q, want %q", res.IsoUtc, "2016-12-31T23:59:60.500000000Z")
		}
		if !res.IsLeapSecond {
			t.Error("IsLeapSecond = false, want true")
		}
		// During 2016-12-31 23:59:60, TAI-UTC is 36; at 2017-01-01 00:00:00 it becomes 37.
		if res.TaiMinusUtc != 36 {
			t.Errorf("TaiMinusUtc during leap second = %d, want 36", res.TaiMinusUtc)
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		res := FormatGstInstant("not-an-int")
		if res.OK {
			t.Error("expected invalid gstNsStr to fail")
		}
	})
}

func TestIntersectOddWidthCeilingAndOverflow(t *testing.T) {
	t.Run("odd width rounds up", func(t *testing.T) {
		// [0, 3] has width 3 -> ceil(3/2) = 2, offset = 1.
		res := Intersect([]SampleInput{
			{OffsetNs: 1, ErrorNs: 2}, // [-1, 3]
			{OffsetNs: 2, ErrorNs: 2}, // [0, 4]
		})
		if !res.OK {
			t.Fatal("Intersect failed")
		}
		if res.LowerNs != 0 || res.UpperNs != 3 {
			t.Fatalf("interval = [%d, %d], want [0, 3]", res.LowerNs, res.UpperNs)
		}
		if res.ErrorNs != 2 {
			t.Errorf("ErrorNs = %d, want 2 (ceiling of 3/2)", res.ErrorNs)
		}
	})

	t.Run("overflow sample skipped", func(t *testing.T) {
		res := Intersect([]SampleInput{
			{OffsetNs: math.MaxInt64 - 5, ErrorNs: 10}, // overflows hi
			{OffsetNs: math.MinInt64 + 5, ErrorNs: 10}, // overflows lo
		})
		if res.OK {
			t.Errorf("expected all-overflowing samples to fail, got %+v", res)
		}
	})
}

func TestEvaluateAssureErrorsAndRounding(t *testing.T) {
	t.Run("negative errorNs rejected", func(t *testing.T) {
		res := EvaluateAssure("2000", "0", "-1", "1000", "1020", "1010")
		if res.OK {
			t.Error("expected negative errorNs to fail")
		}
		minRes := EvaluateAssure("2000", "0", strconv.FormatInt(math.MinInt64, 10), "1000", "1020", "1010")
		if minRes.OK {
			t.Error("expected MinInt64 errorNs to fail")
		}
	})

	t.Run("odd width rounds up", func(t *testing.T) {
		// Server interval [1000, 1003] (width 3 -> serverEpsilon = 2), client error = 1
		// -> total [999, 1004] (width 5 -> totalEpsilon = 3).
		res := EvaluateAssure("950", "60", "1", "1000", "1003", "1002")
		if !res.OK {
			t.Fatalf("EvaluateAssure failed: %s", res.Error)
		}
		if res.ServerEpsilonNs != 2 {
			t.Errorf("ServerEpsilonNs = %d, want 2", res.ServerEpsilonNs)
		}
		if res.TotalEpsilonNs != 3 {
			t.Errorf("TotalEpsilonNs = %d, want 3", res.TotalEpsilonNs)
		}
	})

	t.Run("server interval overflow rejected", func(t *testing.T) {
		res := EvaluateAssure("0", "0", "10", strconv.FormatInt(math.MinInt64+5, 10), "0", "0")
		if res.OK {
			t.Error("expected serverEarliest - errorNs underflow to fail")
		}
		res2 := EvaluateAssure("0", "0", "10", "0", strconv.FormatInt(math.MaxInt64-5, 10), "0")
		if res2.OK {
			t.Error("expected serverLatest + errorNs overflow to fail")
		}
	})

	t.Run("fallback converts POSIX unix estimate to GstInstant", func(t *testing.T) {
		// 2026-12-05T01:44:57Z in POSIX Unix ns; TAI-UTC=37 -> +27 leap seconds from 1972.
		unixNow := time.Date(2026, 12, 5, 1, 44, 57, 0, time.UTC).UnixNano()
		offset := int64(500)
		errNs := int64(100)
		wantGst := unixNow + offset + 27*1_000_000_000
		target := wantGst - 200 // strictly before earliest (wantGst - 100)

		res := EvaluateAssure(
			strconv.FormatInt(unixNow, 10),
			strconv.FormatInt(offset, 10),
			strconv.FormatInt(errNs, 10),
			"",
			"",
			strconv.FormatInt(target, 10),
		)
		if !res.OK {
			t.Fatalf("EvaluateAssure fallback failed: %s", res.Error)
		}
		if res.TotalEarliestNs != wantGst-errNs || res.TotalLatestNs != wantGst+errNs {
			t.Errorf("interval = [%d, %d], want [%d, %d]",
				res.TotalEarliestNs, res.TotalLatestNs, wantGst-errNs, wantGst+errNs)
		}
		if res.AfterDecision != "CertainYes" || res.BeforeDecision != "CertainNo" {
			t.Errorf("decisions = (%s, %s), want (CertainYes, CertainNo)",
				res.AfterDecision, res.BeforeDecision)
		}
	})
}

func TestUnixNanosToGstInstant(t *testing.T) {
	t.Run("post-2017 unix timestamp includes 27 leap seconds", func(t *testing.T) {
		unixNs := time.Date(2026, 12, 5, 1, 44, 57, 123456789, time.UTC).UnixNano()
		res := UnixNanosToGstInstant(strconv.FormatInt(unixNs, 10))
		if !res.OK {
			t.Fatalf("UnixNanosToGstInstant failed: %s", res.Error)
		}
		want := unixNs + 27*1_000_000_000
		if res.GstInstantNs != want {
			t.Errorf("GstInstantNs = %d, want %d", res.GstInstantNs, want)
		}
		if res.GstInstantNsStr != strconv.FormatInt(want, 10) {
			t.Errorf("GstInstantNsStr = %q, want %q", res.GstInstantNsStr, strconv.FormatInt(want, 10))
		}
	})

	t.Run("invalid input", func(t *testing.T) {
		if res := UnixNanosToGstInstant("not-an-int"); res.OK {
			t.Error("expected invalid unixNsStr to fail")
		}
	})
}
