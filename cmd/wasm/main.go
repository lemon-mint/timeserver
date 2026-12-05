//go:build js && wasm

package main

import (
	"math"
	"runtime"
	"strconv"
	"strings"
	"syscall/js"
)

const wasmVersion = "1.0.0"

func jsArgToString(v js.Value) string {
	if v.IsUndefined() || v.IsNull() {
		return ""
	}
	switch v.Type() {
	case js.TypeString:
		return v.String()
	case js.TypeNumber:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return ""
		}
		rounded := math.Round(f)
		if rounded < float64(math.MinInt64) || rounded >= float64(math.MaxInt64) {
			return ""
		}
		return strconv.FormatInt(int64(rounded), 10)
	default:
		return js.Global().Get("String").Invoke(v).String()
	}
}

func jsValToInt64(v js.Value) (int64, bool) {
	if v.IsUndefined() || v.IsNull() {
		return 0, false
	}
	switch v.Type() {
	case js.TypeString:
		n, err := parseInt64String(v.String())
		return n, err == nil
	case js.TypeNumber:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		rounded := math.Round(f)
		if rounded < float64(math.MinInt64) || rounded >= float64(math.MaxInt64) {
			return 0, false
		}
		return int64(rounded), true
	default:
		n, err := parseInt64String(js.Global().Get("String").Invoke(v).String())
		return n, err == nil
	}
}

func jsValToFloat64(v js.Value) (float64, bool) {
	if v.IsUndefined() || v.IsNull() {
		return 0, false
	}
	switch v.Type() {
	case js.TypeNumber:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case js.TypeString:
		f, err := strconv.ParseFloat(strings.TrimSpace(v.String()), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func jsInfo(_ js.Value, _ []js.Value) any {
	return map[string]any{
		"version":   wasmVersion,
		"goVersion": runtime.Version(),
		"engine":    "gosuda.org/gstime/core",
		"ready":     true,
	}
}

func jsComputeSample(_ js.Value, args []js.Value) any {
	if len(args) < 4 {
		return map[string]any{
			"ok":    false,
			"error": "computeSample requires 4 arguments: (t0Ms, t1NsStr, t2NsStr, t3Ms)",
		}
	}
	t0Ms, ok0 := jsValToFloat64(args[0])
	if !ok0 {
		return map[string]any{
			"ok":    false,
			"error": "invalid t0Ms",
		}
	}
	t3Ms, ok3 := jsValToFloat64(args[3])
	if !ok3 {
		return map[string]any{
			"ok":    false,
			"error": "invalid t3Ms",
		}
	}
	res := ComputeSample(
		t0Ms,
		jsArgToString(args[1]),
		jsArgToString(args[2]),
		t3Ms,
	)
	if !res.OK {
		return map[string]any{
			"ok":    false,
			"error": res.Error,
		}
	}
	return map[string]any{
		"offsetNs":     res.OffsetNs,
		"offsetNsStr":  res.OffsetNsStr,
		"rttNs":        res.RttNs,
		"rttNsStr":     res.RttNsStr,
		"errorNs":      res.ErrorNs,
		"errorNsStr":   res.ErrorNsStr,
		"serverProcNs": res.ServerProcNs,
		"t0Ns":         res.T0Ns,
		"t1Ns":         res.T1Ns,
		"t2Ns":         res.T2Ns,
		"t3Ns":         res.T3Ns,
		"ok":           true,
	}
}

func jsIntersect(_ js.Value, args []js.Value) any {
	if len(args) < 1 || args[0].Type() != js.TypeObject {
		return map[string]any{
			"ok":    false,
			"error": "intersect requires an array of samples",
		}
	}

	arr := args[0]
	n := arr.Length()
	samples := make([]SampleInput, 0, n)
	for i := 0; i < n; i++ {
		item := arr.Index(i)
		if item.Type() != js.TypeObject {
			samples = append(samples, SampleInput{ErrorNs: -1})
			continue
		}
		offsetVal := item.Get("offsetNsStr")
		if offsetVal.IsUndefined() || offsetVal.IsNull() {
			offsetVal = item.Get("offsetNs")
		}
		errorVal := item.Get("errorNsStr")
		if errorVal.IsUndefined() || errorVal.IsNull() {
			errorVal = item.Get("errorNs")
		}
		off, ok1 := jsValToInt64(offsetVal)
		errNs, ok2 := jsValToInt64(errorVal)
		if !ok1 || !ok2 {
			samples = append(samples, SampleInput{ErrorNs: -1})
			continue
		}
		samples = append(samples, SampleInput{
			OffsetNs: off,
			ErrorNs:  errNs,
		})
	}

	res := Intersect(samples)
	if !res.OK {
		errMsg := res.Error
		if errMsg == "" {
			errMsg = "no intersecting interval"
		}
		return map[string]any{
			"ok":    false,
			"error": errMsg,
		}
	}
	inliers := make([]any, len(res.Inliers))
	for i, v := range res.Inliers {
		inliers[i] = v
	}

	return map[string]any{
		"lowerNs":     res.LowerNs,
		"lowerNsStr":  res.LowerNsStr,
		"upperNs":     res.UpperNs,
		"upperNsStr":  res.UpperNsStr,
		"offsetNs":    res.OffsetNs,
		"offsetNsStr": res.OffsetNsStr,
		"errorNs":     res.ErrorNs,
		"errorNsStr":  res.ErrorNsStr,
		"validCount":  res.ValidCount,
		"totalCount":  res.TotalCount,
		"inliers":     inliers,
		"ok":          true,
	}
}

func jsEvaluateAssure(_ js.Value, args []js.Value) any {
	if len(args) < 6 {
		return map[string]any{
			"ok":    false,
			"error": "evaluateAssure requires 6 arguments: (clientNowNsStr, offsetNsStr, errorNsStr, serverEarliestNsStr, serverLatestNsStr, targetNsStr)",
		}
	}
	res := EvaluateAssure(
		jsArgToString(args[0]),
		jsArgToString(args[1]),
		jsArgToString(args[2]),
		jsArgToString(args[3]),
		jsArgToString(args[4]),
		jsArgToString(args[5]),
	)
	if !res.OK {
		return map[string]any{
			"ok":    false,
			"error": res.Error,
		}
	}
	return map[string]any{
		"totalEarliestNs":    res.TotalEarliestNs,
		"totalEarliestNsStr": res.TotalEarliestNsStr,
		"totalLatestNs":      res.TotalLatestNs,
		"totalLatestNsStr":   res.TotalLatestNsStr,
		"totalEpsilonNs":     res.TotalEpsilonNs,
		"totalEpsilonNsStr":  res.TotalEpsilonNsStr,
		"serverEpsilonNs":    res.ServerEpsilonNs,
		"clientErrorNs":      res.ClientErrorNs,
		"hasServerInterval":  res.HasServerInterval,
		"afterDecision":      res.AfterDecision,
		"beforeDecision":     res.BeforeDecision,
		"ok":                 true,
	}
}

func jsFormatGstInstant(_ js.Value, args []js.Value) any {
	if len(args) < 1 {
		return map[string]any{
			"ok":    false,
			"error": "formatGstInstant requires 1 argument: (gstNsStr)",
		}
	}
	res := FormatGstInstant(jsArgToString(args[0]))
	if !res.OK {
		return map[string]any{
			"ok":    false,
			"error": res.Error,
		}
	}
	return map[string]any{
		"isoUtc":       res.IsoUtc,
		"unixNanos":    res.UnixNanos,
		"unixNanosStr": res.UnixNanosStr,
		"isLeapSecond": res.IsLeapSecond,
		"taiMinusUtc":  res.TaiMinusUtc,
		"ok":           true,
	}
}

func jsUnixToGstInstant(_ js.Value, args []js.Value) any {
	if len(args) < 1 {
		return map[string]any{
			"ok":    false,
			"error": "unixToGstInstant requires 1 argument: (unixNsStr)",
		}
	}
	res := UnixNanosToGstInstant(jsArgToString(args[0]))
	if !res.OK {
		return map[string]any{
			"ok":    false,
			"error": res.Error,
		}
	}
	return map[string]any{
		"gstInstantNs":    res.GstInstantNs,
		"gstInstantNsStr": res.GstInstantNsStr,
		"ok":              true,
	}
}

func main() {
	api := map[string]any{
		"info":             js.FuncOf(jsInfo),
		"computeSample":    js.FuncOf(jsComputeSample),
		"intersect":        js.FuncOf(jsIntersect),
		"evaluateAssure":   js.FuncOf(jsEvaluateAssure),
		"formatGstInstant": js.FuncOf(jsFormatGstInstant),
		"unixToGstInstant": js.FuncOf(jsUnixToGstInstant),
	}
	js.Global().Set("gstimeWasm", js.ValueOf(api))

	// Dispatch CustomEvent("gstime-wasm-ready") on window when running in a browser.
	global := js.Global()
	customEventCtor := global.Get("CustomEvent")
	dispatchEvent := global.Get("dispatchEvent")
	if customEventCtor.Type() == js.TypeFunction && dispatchEvent.Type() == js.TypeFunction {
		evt := customEventCtor.New("gstime-wasm-ready")
		global.Call("dispatchEvent", evt)
	}

	select {}
}
