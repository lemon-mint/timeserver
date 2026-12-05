package leaps

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gosuda.org/gstime/core"
)

func TestDefaultLeapHistory(t *testing.T) {
	lh, err := DefaultLeapHistory()
	if err != nil {
		t.Fatalf("DefaultLeapHistory() error = %v", err)
	}

	if lh.InitialTaiMinusUtc != 10 {
		t.Fatalf("InitialTaiMinusUtc = %d, want 10", lh.InitialTaiMinusUtc)
	}
	if len(lh.Entries) != 27 {
		t.Fatalf("len(Entries) = %d, want 27", len(lh.Entries))
	}

	expectedDates := [][3]int{
		{1972, 7, 1}, {1973, 1, 1}, {1974, 1, 1}, {1975, 1, 1}, {1976, 1, 1},
		{1977, 1, 1}, {1978, 1, 1}, {1979, 1, 1}, {1980, 1, 1}, {1981, 7, 1},
		{1982, 7, 1}, {1983, 7, 1}, {1985, 7, 1}, {1988, 1, 1}, {1990, 1, 1},
		{1991, 1, 1}, {1992, 7, 1}, {1993, 7, 1}, {1994, 7, 1}, {1996, 1, 1},
		{1997, 7, 1}, {1999, 1, 1}, {2006, 1, 1}, {2009, 1, 1}, {2012, 7, 1},
		{2015, 7, 1}, {2017, 1, 1},
	}

	taiMinusUtc := lh.InitialTaiMinusUtc
	for i, e := range lh.Entries {
		if e.Delta != 1 {
			t.Errorf("entry[%d].Delta = %d, want 1", i, e.Delta)
		}
		if e.TransitionUnixSecond%86400 != 0 {
			t.Errorf("entry[%d].TransitionUnixSecond = %d is not UTC midnight", i, e.TransitionUnixSecond)
		}
		d := expectedDates[i]
		wantUnix := time.Date(d[0], time.Month(d[1]), d[2], 0, 0, 0, 0, time.UTC).Unix()
		if e.TransitionUnixSecond != wantUnix {
			t.Errorf("entry[%d] (%04d-%02d-%02d): got %d, want %d", i, d[0], d[1], d[2], e.TransitionUnixSecond, wantUnix)
		}
		taiMinusUtc += int32(e.Delta)
	}
	if taiMinusUtc != 37 {
		t.Fatalf("final TAI-UTC = %d, want 37", taiMinusUtc)
	}
}

func TestCanonicalRoundTrip(t *testing.T) {
	lh, err := DefaultLeapHistory()
	if err != nil {
		t.Fatalf("DefaultLeapHistory() error = %v", err)
	}

	raw := lh.CanonicalBytes()
	if !bytes.HasPrefix(raw, []byte("GSTL1")) {
		t.Fatalf("CanonicalBytes missing GSTL1 magic prefix")
	}

	parsed, err := core.ParseLeapHistory(raw)
	if err != nil {
		t.Fatalf("ParseLeapHistory() error = %v", err)
	}

	if parsed.ID != lh.ID {
		t.Fatalf("round-trip ID mismatch: got %x, want %x", parsed.ID, lh.ID)
	}
	if parsed.InitialTaiMinusUtc != lh.InitialTaiMinusUtc {
		t.Fatalf("round-trip InitialTaiMinusUtc = %d, want %d", parsed.InitialTaiMinusUtc, lh.InitialTaiMinusUtc)
	}
	if len(parsed.Entries) != len(lh.Entries) {
		t.Fatalf("round-trip len(Entries) = %d, want %d", len(parsed.Entries), len(lh.Entries))
	}
	for i := range lh.Entries {
		if parsed.Entries[i] != lh.Entries[i] {
			t.Fatalf("entry[%d] mismatch: got %+v, want %+v", i, parsed.Entries[i], lh.Entries[i])
		}
	}
}

func TestKnown2026DateConversion(t *testing.T) {
	lh, err := DefaultLeapHistory()
	if err != nil {
		t.Fatalf("DefaultLeapHistory() error = %v", err)
	}

	// 2026-06-15T12:34:56.789012345Z
	wantTime := time.Date(2026, time.June, 15, 12, 34, 56, 789012345, time.UTC)
	label := core.UtcLabel{
		Date: core.GregorianDate{
			Year:  2026,
			Month: 6,
			Day:   15,
		},
		SecondOfDay:   12*3600 + 34*60 + 56,
		Nanos:         789012345,
		LeapHistoryID: lh.ID,
	}

	inst, err := lh.UtcToGstInstant(label)
	if err != nil {
		t.Fatalf("UtcToGstInstant() error = %v", err)
	}

	// Continuous GST axis includes the 27 inserted leap seconds since 1970-01-01.
	wantGst := core.GstInstant(wantTime.UnixNano() + 27*int64(time.Second))
	if inst != wantGst {
		t.Fatalf("GstInstant = %d, want %d (diff = %d ns)", inst, wantGst, inst-wantGst)
	}

	gotLabel := lh.GstInstantToUtc(inst)
	if gotLabel != label {
		t.Fatalf("GstInstantToUtc() = %+v, want %+v", gotLabel, label)
	}
	if gotStr := gotLabel.String(); gotStr != "2026-06-15T12:34:56.789012345Z" {
		t.Fatalf("UtcLabel.String() = %q, want %q", gotStr, "2026-06-15T12:34:56.789012345Z")
	}

	proj := lh.GstInstantToUnixProjection(inst)
	if proj.IsLeapSecond {
		t.Fatalf("IsLeapSecond = true, want false")
	}
	if int64(proj.Nanos) != wantTime.UnixNano() {
		t.Fatalf("UnixProjection.Nanos = %d, want %d", proj.Nanos, wantTime.UnixNano())
	}

	backInst, err := lh.UnixNanosToGstInstant(proj.Nanos)
	if err != nil {
		t.Fatalf("UnixNanosToGstInstant() error = %v", err)
	}
	if backInst != inst {
		t.Fatalf("UnixNanosToGstInstant() = %d, want %d", backInst, inst)
	}
}

func TestLoadLeapHistory(t *testing.T) {
	def, err := LoadLeapHistory("")
	if err != nil {
		t.Fatalf("LoadLeapHistory(\"\") error = %v", err)
	}
	wantDef, err := DefaultLeapHistory()
	if err != nil {
		t.Fatalf("DefaultLeapHistory() error = %v", err)
	}
	if def.ID != wantDef.ID {
		t.Fatalf("default ID mismatch: %x != %x", def.ID, wantDef.ID)
	}

	dir := t.TempDir()
	validPath := filepath.Join(dir, "leaps.gstl1")
	if err := os.WriteFile(validPath, wantDef.CanonicalBytes(), 0o600); err != nil {
		t.Fatalf("WriteFile error = %v", err)
	}

	loaded, err := LoadLeapHistory(validPath)
	if err != nil {
		t.Fatalf("LoadLeapHistory(validPath) error = %v", err)
	}
	if loaded.ID != wantDef.ID {
		t.Fatalf("loaded ID mismatch: %x != %x", loaded.ID, wantDef.ID)
	}

	invalidPath := filepath.Join(dir, "bad.gstl1")
	if err := os.WriteFile(invalidPath, []byte("NOT_GSTL1"), 0o600); err != nil {
		t.Fatalf("WriteFile error = %v", err)
	}
	if _, err := LoadLeapHistory(invalidPath); err == nil {
		t.Fatalf("LoadLeapHistory(invalidPath) expected error, got nil")
	}

	if _, err := LoadLeapHistory(filepath.Join(dir, "missing.gstl1")); err == nil {
		t.Fatalf("LoadLeapHistory(missing) expected error, got nil")
	}
}
