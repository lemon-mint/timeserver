package leaps

import (
	"fmt"
	"os"
	"strings"

	"gosuda.org/gstime/core"
)

// InitialTaiMinusUtc is the TAI-UTC offset in seconds at the start of the
// modern UTC leap-second era (1972-01-01T00:00:00Z).
const InitialTaiMinusUtc int32 = 10

// iersEntries contains the complete authoritative IERS UTC leap second history
// (all 27 positive leap seconds from 1972-07-01 through 2017-01-01, bringing
// TAI-UTC from 10s to 37s). Each TransitionUnixSecond is the exact POSIX Unix
// second of 00:00:00 UTC immediately following the inserted leap second.
var iersEntries = []core.LeapEntry{
	{TransitionUnixSecond: 78796800, Delta: 1},   // 1972-07-01T00:00:00Z (TAI-UTC = 11)
	{TransitionUnixSecond: 94694400, Delta: 1},   // 1973-01-01T00:00:00Z (TAI-UTC = 12)
	{TransitionUnixSecond: 126230400, Delta: 1},  // 1974-01-01T00:00:00Z (TAI-UTC = 13)
	{TransitionUnixSecond: 157766400, Delta: 1},  // 1975-01-01T00:00:00Z (TAI-UTC = 14)
	{TransitionUnixSecond: 189302400, Delta: 1},  // 1976-01-01T00:00:00Z (TAI-UTC = 15)
	{TransitionUnixSecond: 220924800, Delta: 1},  // 1977-01-01T00:00:00Z (TAI-UTC = 16)
	{TransitionUnixSecond: 252460800, Delta: 1},  // 1978-01-01T00:00:00Z (TAI-UTC = 17)
	{TransitionUnixSecond: 283996800, Delta: 1},  // 1979-01-01T00:00:00Z (TAI-UTC = 18)
	{TransitionUnixSecond: 315532800, Delta: 1},  // 1980-01-01T00:00:00Z (TAI-UTC = 19)
	{TransitionUnixSecond: 362793600, Delta: 1},  // 1981-07-01T00:00:00Z (TAI-UTC = 20)
	{TransitionUnixSecond: 394329600, Delta: 1},  // 1982-07-01T00:00:00Z (TAI-UTC = 21)
	{TransitionUnixSecond: 425865600, Delta: 1},  // 1983-07-01T00:00:00Z (TAI-UTC = 22)
	{TransitionUnixSecond: 489024000, Delta: 1},  // 1985-07-01T00:00:00Z (TAI-UTC = 23)
	{TransitionUnixSecond: 567993600, Delta: 1},  // 1988-01-01T00:00:00Z (TAI-UTC = 24)
	{TransitionUnixSecond: 631152000, Delta: 1},  // 1990-01-01T00:00:00Z (TAI-UTC = 25)
	{TransitionUnixSecond: 662688000, Delta: 1},  // 1991-01-01T00:00:00Z (TAI-UTC = 26)
	{TransitionUnixSecond: 709948800, Delta: 1},  // 1992-07-01T00:00:00Z (TAI-UTC = 27)
	{TransitionUnixSecond: 741484800, Delta: 1},  // 1993-07-01T00:00:00Z (TAI-UTC = 28)
	{TransitionUnixSecond: 773020800, Delta: 1},  // 1994-07-01T00:00:00Z (TAI-UTC = 29)
	{TransitionUnixSecond: 820454400, Delta: 1},  // 1996-01-01T00:00:00Z (TAI-UTC = 30)
	{TransitionUnixSecond: 867715200, Delta: 1},  // 1997-07-01T00:00:00Z (TAI-UTC = 31)
	{TransitionUnixSecond: 915148800, Delta: 1},  // 1999-01-01T00:00:00Z (TAI-UTC = 32)
	{TransitionUnixSecond: 1136073600, Delta: 1}, // 2006-01-01T00:00:00Z (TAI-UTC = 33)
	{TransitionUnixSecond: 1230768000, Delta: 1}, // 2009-01-01T00:00:00Z (TAI-UTC = 34)
	{TransitionUnixSecond: 1341100800, Delta: 1}, // 2012-07-01T00:00:00Z (TAI-UTC = 35)
	{TransitionUnixSecond: 1435708800, Delta: 1}, // 2015-07-01T00:00:00Z (TAI-UTC = 36)
	{TransitionUnixSecond: 1483228800, Delta: 1}, // 2017-01-01T00:00:00Z (TAI-UTC = 37)
}

// DefaultLeapHistory returns the built-in authoritative IERS UTC leap second history.
func DefaultLeapHistory() (*core.LeapHistory, error) {
	entries := make([]core.LeapEntry, len(iersEntries))
	copy(entries, iersEntries)
	return core.NewLeapHistory(InitialTaiMinusUtc, entries)
}

// LoadLeapHistory loads a canonical GSTL1 leap history from path.
// If path is empty, DefaultLeapHistory is returned.
func LoadLeapHistory(path string) (*core.LeapHistory, error) {
	if strings.TrimSpace(path) == "" {
		return DefaultLeapHistory()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read leap history %q: %w", path, err)
	}
	lh, err := core.ParseLeapHistory(data)
	if err != nil {
		return nil, fmt.Errorf("parse leap history %q: %w", path, err)
	}
	return lh, nil
}
