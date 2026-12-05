package main

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/lemon-mint/timeserver/internal/leaps"
	"gosuda.org/gstime/core"
)

const (
	nsPerSecond      int64 = 1_000_000_000
	nsPerMillisecond int64 = 1_000_000
)

var defaultLeapHistory = mustBuildDefaultLeapHistory()

func mustBuildDefaultLeapHistory() *core.LeapHistory {
	lh, err := leaps.DefaultLeapHistory()
	if err != nil {
		panic("failed to initialize IERS leap history: " + err.Error())
	}
	return lh
}

// DefaultLeapHistory returns the validated IERS UTC leap history used by the WASM engine.
func DefaultLeapHistory() *core.LeapHistory {
	return defaultLeapHistory
}

// SampleResult holds the exact 64-bit integer nanosecond result of a single NTP-style
// four-timestamp exchange (T0, T1, T2, T3).
type SampleResult struct {
	OffsetNs     int64  `json:"offsetNs"`
	OffsetNsStr  string `json:"offsetNsStr"`
	RttNs        int64  `json:"rttNs"`
	RttNsStr     string `json:"rttNsStr"`
	ErrorNs      int64  `json:"errorNs"`
	ErrorNsStr   string `json:"errorNsStr"`
	ServerProcNs int64  `json:"serverProcNs"`
	T0Ns         int64  `json:"t0Ns"`
	T1Ns         int64  `json:"t1Ns"`
	T2Ns         int64  `json:"t2Ns"`
	T3Ns         int64  `json:"t3Ns"`
	OK           bool   `json:"ok"`
	Error        string `json:"error,omitempty"`
}

// SampleInput represents one offset measurement with its symmetric half-RTT error bound.
type SampleInput struct {
	OffsetNs int64 `json:"offsetNs"`
	ErrorNs  int64 `json:"errorNs"`
}

// IntersectionResult is the output of Marzullo's Intersection algorithm in int64 nanoseconds.
type IntersectionResult struct {
	LowerNs     int64  `json:"lowerNs"`
	LowerNsStr  string `json:"lowerNsStr"`
	UpperNs     int64  `json:"upperNs"`
	UpperNsStr  string `json:"upperNsStr"`
	OffsetNs    int64  `json:"offsetNs"`
	OffsetNsStr string `json:"offsetNsStr"`
	ErrorNs     int64  `json:"errorNs"`
	ErrorNsStr  string `json:"errorNsStr"`
	ValidCount  int    `json:"validCount"`
	TotalCount  int    `json:"totalCount"`
	Inliers     []bool `json:"inliers"`
	OK          bool   `json:"ok"`
	Error       string `json:"error,omitempty"`
}

// AssureEvaluation holds the end-to-end client-assured time interval and tri-state causality
// decisions against a target instant.
type AssureEvaluation struct {
	TotalEarliestNs    int64  `json:"totalEarliestNs"`
	TotalEarliestNsStr string `json:"totalEarliestNsStr"`
	TotalLatestNs      int64  `json:"totalLatestNs"`
	TotalLatestNsStr   string `json:"totalLatestNsStr"`
	TotalEpsilonNs     int64  `json:"totalEpsilonNs"`
	TotalEpsilonNsStr  string `json:"totalEpsilonNsStr"`
	ServerEpsilonNs    int64  `json:"serverEpsilonNs"`
	ClientErrorNs      int64  `json:"clientErrorNs"`
	HasServerInterval  bool   `json:"hasServerInterval"`
	AfterDecision      string `json:"afterDecision"`
	BeforeDecision     string `json:"beforeDecision"`
	OK                 bool   `json:"ok"`
	Error              string `json:"error,omitempty"`
}

// FormattedInstant is the civil UTC and POSIX projection of a continuous GstInstant.
type FormattedInstant struct {
	IsoUtc       string `json:"isoUtc"`
	UnixNanos    int64  `json:"unixNanos"`
	UnixNanosStr string `json:"unixNanosStr"`
	IsLeapSecond bool   `json:"isLeapSecond"`
	TaiMinusUtc  int32  `json:"taiMinusUtc"`
	OK           bool   `json:"ok"`
	Error        string `json:"error,omitempty"`
}

// GstConversionResult holds the continuous GstInstant converted from a POSIX Unix nanosecond timestamp.
type GstConversionResult struct {
	GstInstantNs    int64  `json:"gstInstantNs"`
	GstInstantNsStr string `json:"gstInstantNsStr"`
	OK              bool   `json:"ok"`
	Error           string `json:"error,omitempty"`
}

// msFloatToInt64Ns converts a JS millisecond timestamp (Date.now() or epoch ms with sub-ms
// precision) to int64 nanoseconds without multiplying the full epoch value in float64.
func msFloatToInt64Ns(ms float64) (int64, bool) {
	if math.IsNaN(ms) || math.IsInf(ms, 0) {
		return 0, false
	}
	const maxSafeMs = float64(math.MaxInt64 / nsPerMillisecond)
	const minSafeMs = float64(math.MinInt64 / nsPerMillisecond)
	if ms >= maxSafeMs || ms <= minSafeMs {
		return 0, false
	}
	wholeMs := math.Trunc(ms)
	fracNs := math.Round((ms - wholeMs) * float64(nsPerMillisecond))
	return int64(wholeMs)*nsPerMillisecond + int64(fracNs), true
}

// avgInt64 computes (a + b) / 2 truncated toward zero without signed int64 overflow.
func avgInt64(a, b int64) int64 {
	q := (a / 2) + (b / 2)
	r := (a % 2) + (b % 2)
	// Adjust when remainders have opposite signs or sum to ±2 so the result
	// matches exact (a + b) / 2 truncated toward zero.
	sum := q + r/2
	if r == 1 && sum < 0 {
		sum++
	} else if r == -1 && sum > 0 {
		sum--
	}
	return sum
}

func parseInt64String(s string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(s), 10, 64)
}

func checkedAddInt64(a, b int64) (int64, bool) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, false
	}
	return a + b, true
}

func checkedSubInt64(a, b int64) (int64, bool) {
	if (b < 0 && a > math.MaxInt64+b) || (b > 0 && a < math.MinInt64+b) {
		return 0, false
	}
	return a - b, true
}

func ceilHalfWidth(lo, hi int64) (int64, bool) {
	width := uint64(hi) - uint64(lo)
	half := (width >> 1) + (width & 1)
	if half > math.MaxInt64 {
		return 0, false
	}
	return int64(half), true
}

// ComputeSample computes exact 64-bit integer nanosecond clock offset, RTT, error bound,
// and server processing time from client ms timestamps (t0Ms, t3Ms) and server ns strings (t1NsStr, t2NsStr).
func ComputeSample(t0Ms float64, t1NsStr, t2NsStr string, t3Ms float64) SampleResult {
	t0, ok := msFloatToInt64Ns(t0Ms)
	if !ok {
		return SampleResult{OK: false, Error: "invalid t0Ms"}
	}
	t3, ok := msFloatToInt64Ns(t3Ms)
	if !ok {
		return SampleResult{OK: false, Error: "invalid t3Ms"}
	}
	t1, err := parseInt64String(t1NsStr)
	if err != nil {
		return SampleResult{OK: false, Error: "invalid t1NsStr"}
	}
	t2, err := parseInt64String(t2NsStr)
	if err != nil {
		return SampleResult{OK: false, Error: "invalid t2NsStr"}
	}

	d1, ok := checkedSubInt64(t1, t0)
	if !ok {
		return SampleResult{OK: false, Error: "timestamp delta overflow"}
	}
	d2, ok := checkedSubInt64(t2, t3)
	if !ok {
		return SampleResult{OK: false, Error: "timestamp delta overflow"}
	}
	offsetNs := avgInt64(d1, d2)

	serverProcNs, ok := checkedSubInt64(t2, t1)
	if !ok {
		return SampleResult{OK: false, Error: "timestamp delta overflow"}
	}
	elapsedNs, ok := checkedSubInt64(t3, t0)
	if !ok {
		return SampleResult{OK: false, Error: "timestamp delta overflow"}
	}
	rttNs, ok := checkedSubInt64(elapsedNs, serverProcNs)
	if !ok {
		return SampleResult{OK: false, Error: "timestamp delta overflow"}
	}
	if rttNs < 0 {
		rttNs = 0
	}
	errorNs, ok := ceilHalfWidth(0, rttNs)
	if !ok {
		return SampleResult{OK: false, Error: "rtt error bound overflow"}
	}

	return SampleResult{
		OffsetNs:     offsetNs,
		OffsetNsStr:  strconv.FormatInt(offsetNs, 10),
		RttNs:        rttNs,
		RttNsStr:     strconv.FormatInt(rttNs, 10),
		ErrorNs:      errorNs,
		ErrorNsStr:   strconv.FormatInt(errorNs, 10),
		ServerProcNs: serverProcNs,
		T0Ns:         t0,
		T1Ns:         t1,
		T2Ns:         t2,
		T3Ns:         t3,
		OK:           true,
	}
}

type marzulloTuple struct {
	edge int64
	typ  int // -1 for lower bound (interval start), +1 for upper bound (interval end)
}

// Intersect executes Marzullo's Intersection algorithm in exact int64 nanoseconds.
func Intersect(samples []SampleInput) IntersectionResult {
	total := len(samples)
	inliers := make([]bool, total)
	if total == 0 {
		return IntersectionResult{
			TotalCount: 0,
			Inliers:    inliers,
			OK:         false,
			Error:      "no samples",
		}
	}

	tuples := make([]marzulloTuple, 0, total*2)
	for _, s := range samples {
		if s.ErrorNs < 0 {
			continue
		}
		lo, ok1 := checkedSubInt64(s.OffsetNs, s.ErrorNs)
		hi, ok2 := checkedAddInt64(s.OffsetNs, s.ErrorNs)
		if !ok1 || !ok2 {
			continue
		}
		tuples = append(tuples,
			marzulloTuple{edge: lo, typ: -1},
			marzulloTuple{edge: hi, typ: 1},
		)
	}

	if len(tuples) == 0 {
		return IntersectionResult{
			TotalCount: total,
			Inliers:    inliers,
			OK:         false,
			Error:      "no valid samples",
		}
	}

	sort.Slice(tuples, func(i, j int) bool {
		if tuples[i].edge != tuples[j].edge {
			return tuples[i].edge < tuples[j].edge
		}
		return tuples[i].typ < tuples[j].typ
	})

	best := 0
	cnt := 0
	var bestStart, bestEnd int64
	for i := 0; i < len(tuples)-1; i++ {
		cnt -= tuples[i].typ
		if cnt > best {
			best = cnt
			bestStart = tuples[i].edge
			bestEnd = tuples[i+1].edge
		} else if cnt == best && best > 0 {
			width := uint64(tuples[i+1].edge) - uint64(tuples[i].edge)
			bestWidth := uint64(bestEnd) - uint64(bestStart)
			if width < bestWidth {
				bestStart = tuples[i].edge
				bestEnd = tuples[i+1].edge
			}
		}
	}

	if best == 0 {
		return IntersectionResult{
			TotalCount: total,
			Inliers:    inliers,
			OK:         false,
			Error:      "no intersecting interval",
		}
	}

	offsetNs := avgInt64(bestStart, bestEnd)
	errorNs, ok := ceilHalfWidth(bestStart, bestEnd)
	if !ok {
		return IntersectionResult{
			TotalCount: total,
			Inliers:    inliers,
			OK:         false,
			Error:      "interval width overflow",
		}
	}

	validCount := 0
	for i, s := range samples {
		if s.ErrorNs < 0 {
			continue
		}
		lo, ok1 := checkedSubInt64(s.OffsetNs, s.ErrorNs)
		hi, ok2 := checkedAddInt64(s.OffsetNs, s.ErrorNs)
		if !ok1 || !ok2 {
			continue
		}
		if lo <= bestEnd && hi >= bestStart {
			inliers[i] = true
			validCount++
		}
	}

	return IntersectionResult{
		LowerNs:     bestStart,
		LowerNsStr:  strconv.FormatInt(bestStart, 10),
		UpperNs:     bestEnd,
		UpperNsStr:  strconv.FormatInt(bestEnd, 10),
		OffsetNs:    offsetNs,
		OffsetNsStr: strconv.FormatInt(offsetNs, 10),
		ErrorNs:     errorNs,
		ErrorNsStr:  strconv.FormatInt(errorNs, 10),
		ValidCount:  validCount,
		TotalCount:  total,
		Inliers:     inliers,
		OK:          true,
	}
}

// EvaluateAssure combines the client sync bound (offsetNs ± errorNs) with the server's
// GSTimeAssure certified interval [serverEarliest, serverLatest] (falling back to
// clientNow + offset ± error when the server interval is unavailable) and evaluates
// tri-state causality against targetNs.
func EvaluateAssure(
	clientNowNsStr,
	offsetNsStr,
	errorNsStr,
	serverEarliestNsStr,
	serverLatestNsStr,
	targetNsStr string,
) AssureEvaluation {
	offsetNs, err := parseInt64String(offsetNsStr)
	if err != nil {
		return AssureEvaluation{OK: false, Error: "invalid offsetNsStr"}
	}
	errorNs, err := parseInt64String(errorNsStr)
	if err != nil {
		return AssureEvaluation{OK: false, Error: "invalid errorNsStr"}
	}
	if errorNs < 0 {
		return AssureEvaluation{OK: false, Error: "errorNs must be non-negative"}
	}

	sEarliestTrim := strings.TrimSpace(serverEarliestNsStr)
	sLatestTrim := strings.TrimSpace(serverLatestNsStr)

	var (
		totalEarliest     int64
		totalLatest       int64
		serverEpsilonNs   int64
		hasServerInterval bool
	)

	if sEarliestTrim != "" && sLatestTrim != "" {
		serverEarliest, err1 := parseInt64String(sEarliestTrim)
		serverLatest, err2 := parseInt64String(sLatestTrim)
		if err1 != nil || err2 != nil {
			return AssureEvaluation{OK: false, Error: "invalid server interval"}
		}
		if serverEarliest > serverLatest {
			return AssureEvaluation{OK: false, Error: "serverEarliest exceeds serverLatest"}
		}
		hasServerInterval = true
		var ok bool
		serverEpsilonNs, ok = ceilHalfWidth(serverEarliest, serverLatest)
		if !ok {
			return AssureEvaluation{OK: false, Error: "server interval overflow"}
		}
		loInst, err1 := core.CheckedInstantAdd(core.GstInstant(serverEarliest), -errorNs)
		hiInst, err2 := core.CheckedInstantAdd(core.GstInstant(serverLatest), errorNs)
		if err1 != nil || err2 != nil {
			return AssureEvaluation{OK: false, Error: "server interval overflow"}
		}
		totalEarliest = int64(loInst)
		totalLatest = int64(hiInst)
	} else {
		clientNowNs, err := parseInt64String(clientNowNsStr)
		if err != nil {
			return AssureEvaluation{OK: false, Error: "invalid clientNowNsStr"}
		}
		unixEstimate, ok := checkedAddInt64(clientNowNs, offsetNs)
		if !ok {
			return AssureEvaluation{OK: false, Error: "client time estimate overflow"}
		}
		gstEstimate, err := defaultLeapHistory.UnixNanosToGstInstant(core.UnixNanos(unixEstimate))
		if err != nil {
			return AssureEvaluation{OK: false, Error: "invalid unix estimate: " + err.Error()}
		}
		loInst, err1 := core.CheckedInstantAdd(gstEstimate, -errorNs)
		hiInst, err2 := core.CheckedInstantAdd(gstEstimate, errorNs)
		if err1 != nil || err2 != nil {
			return AssureEvaluation{OK: false, Error: "total interval overflow"}
		}
		totalEarliest = int64(loInst)
		totalLatest = int64(hiInst)
	}

	totalEpsilonNs, ok := ceilHalfWidth(totalEarliest, totalLatest)
	if !ok {
		return AssureEvaluation{OK: false, Error: "total interval overflow"}
	}
	afterDecision := core.Unknown
	beforeDecision := core.Unknown

	if strings.TrimSpace(targetNsStr) != "" {
		targetNs, err := parseInt64String(targetNsStr)
		if err != nil {
			return AssureEvaluation{OK: false, Error: "invalid targetNsStr"}
		}
		switch {
		case totalEarliest > targetNs:
			afterDecision = core.CertainYes
		case totalLatest <= targetNs:
			afterDecision = core.CertainNo
		default:
			afterDecision = core.Unknown
		}

		switch {
		case totalLatest < targetNs:
			beforeDecision = core.CertainYes
		case totalEarliest >= targetNs:
			beforeDecision = core.CertainNo
		default:
			beforeDecision = core.Unknown
		}
	}

	return AssureEvaluation{
		TotalEarliestNs:    totalEarliest,
		TotalEarliestNsStr: strconv.FormatInt(totalEarliest, 10),
		TotalLatestNs:      totalLatest,
		TotalLatestNsStr:   strconv.FormatInt(totalLatest, 10),
		TotalEpsilonNs:     totalEpsilonNs,
		TotalEpsilonNsStr:  strconv.FormatInt(totalEpsilonNs, 10),
		ServerEpsilonNs:    serverEpsilonNs,
		ClientErrorNs:      errorNs,
		HasServerInterval:  hasServerInterval,
		AfterDecision:      afterDecision.String(),
		BeforeDecision:     beforeDecision.String(),
		OK:                 true,
	}
}

// taiMinusUtcAt returns TAI-UTC (in seconds) active at the given continuous GstInstant.
func taiMinusUtcAt(lh *core.LeapHistory, inst core.GstInstant) int32 {
	siNanos := int64(inst)
	siSec := siNanos / nsPerSecond
	if siNanos%nsPerSecond < 0 {
		siSec--
	}

	var cumDelta int64
	for _, e := range lh.Entries {
		transSiSec := e.TransitionUnixSecond + cumDelta + int64(e.Delta)
		if siSec >= transSiSec {
			cumDelta += int64(e.Delta)
		}
	}
	return lh.InitialTaiMinusUtc + int32(cumDelta)
}

// FormatGstInstant converts a continuous GstInstant (nanoseconds string) into a civil UTC
// label and POSIX Unix projection using gosuda.org/gstime/core.
func FormatGstInstant(gstNsStr string) FormattedInstant {
	gstNs, err := parseInt64String(gstNsStr)
	if err != nil {
		return FormattedInstant{OK: false, Error: "invalid gstNsStr"}
	}

	inst := core.GstInstant(gstNs)
	utc := defaultLeapHistory.GstInstantToUtc(inst)
	proj := defaultLeapHistory.GstInstantToUnixProjection(inst)
	taiMinusUtc := taiMinusUtcAt(defaultLeapHistory, inst)

	return FormattedInstant{
		IsoUtc:       utc.String(),
		UnixNanos:    int64(proj.Nanos),
		UnixNanosStr: strconv.FormatInt(int64(proj.Nanos), 10),
		IsLeapSecond: proj.IsLeapSecond,
		TaiMinusUtc:  taiMinusUtc,
		OK:           true,
	}
}

// UnixNanosToGstInstant converts a POSIX Unix nanosecond timestamp string into a continuous
// GstInstant (SI nanoseconds) using the authoritative IERS leap history.
func UnixNanosToGstInstant(unixNsStr string) GstConversionResult {
	u, err := parseInt64String(unixNsStr)
	if err != nil {
		return GstConversionResult{OK: false, Error: "invalid unixNsStr"}
	}
	inst, err := defaultLeapHistory.UnixNanosToGstInstant(core.UnixNanos(u))
	if err != nil {
		return GstConversionResult{OK: false, Error: err.Error()}
	}
	return GstConversionResult{
		GstInstantNs:    int64(inst),
		GstInstantNsStr: strconv.FormatInt(int64(inst), 10),
		OK:              true,
	}
}
