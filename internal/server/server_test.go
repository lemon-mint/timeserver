package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lemon-mint/timeserver/internal/config"
	"github.com/lemon-mint/timeserver/internal/leaps"
	"gosuda.org/gstime"
	"gosuda.org/gstime/clock"
	"gosuda.org/gstime/core"
)

func newTestFixture(t *testing.T, synced bool) (*Server, *clock.SimulatedRawClock, core.GstInstant) {
	t.Helper()

	lh, err := leaps.DefaultLeapHistory()
	if err != nil {
		t.Fatalf("DefaultLeapHistory error = %v", err)
	}
	cfg := config.Default()
	cfgID, err := cfg.ConfigID()
	if err != nil {
		t.Fatalf("ConfigID error = %v", err)
	}

	rawStart := core.RawNanos(1_000_000_000_000)
	sim := clock.NewSimulatedRawClock(rawStart)
	svc := gstime.NewClockService(sim, lh, cfgID, cfg.GSTime.Assurance.MaxWidthNs)

	// 2026-06-15T12:00:00Z
	baseUTC := time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC)
	baseGst, err := lh.UnixNanosToGstInstant(core.UnixNanos(baseUTC.UnixNano()))
	if err != nil {
		t.Fatalf("UnixNanosToGstInstant error = %v", err)
	}

	if synced {
		if err := svc.InitializeEstimate(rawStart, baseGst, 0); err != nil {
			t.Fatalf("InitializeEstimate error = %v", err)
		}
		hull := core.TimeInterval{
			Earliest: baseGst - 5_000_000, // -5ms
			Latest:   baseGst + 5_000_000, // +5ms
		}
		validUntil := rawStart + core.RawNanos(60*time.Second)
		if err := svc.PublishAssuranceRound(rawStart, hull, 1, 4, 2, 1, validUntil); err != nil {
			t.Fatalf("PublishAssuranceRound error = %v", err)
		}
	}

	staticFS := fstest.MapFS{
		"index.html":  {Data: []byte("<!doctype html><html><body>timeserver</body></html>")},
		"gstime.wasm": {Data: []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}},
		"wasm.sha256": {Data: []byte("deadbeef  gstime.wasm\n")},
		"app.js":      {Data: []byte("console.log('ok');")},
		"assets/style.css": {Data: []byte("body{}")},
	}

	srv := New(Options{
		Service:     svc,
		LeapHistory: lh,
		ConfigID:    cfgID,
		Sources:     cfg.GSTime.Sources,
		StaticFS:    staticFS,
		NowFunc:     func() time.Time { return baseUTC },
	})

	return srv, sim, baseGst
}

func assertSecurityHeaders(t *testing.T, resp *http.Response) {
	t.Helper()
	want := map[string]string{
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Embedder-Policy": "require-corp",
		"Cross-Origin-Resource-Policy": "same-origin",
		"X-Content-Type-Options":       "nosniff",
		"Referrer-Policy":              "no-referrer",
		"X-Frame-Options":              "DENY",
	}
	for k, v := range want {
		if got := resp.Header.Get(k); got != v {
			t.Errorf("header %s = %q, want %q", k, got, v)
		}
	}
}

func TestEndpointsUnanchored(t *testing.T) {
	srv, _, _ := newTestFixture(t, false)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// GET /healthz
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz error = %v", err)
	}
	defer resp.Body.Close()
	assertSecurityHeaders(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", resp.StatusCode)
	}

	// GET /readyz -> 503 when unanchored
	resp2, err := http.Get(ts.URL + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz error = %v", err)
	}
	defer resp2.Body.Close()
	assertSecurityHeaders(t, resp2)
	if resp2.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("GET /readyz status = %d, want 503", resp2.StatusCode)
	}
	var ready ReadyResponse
	if err := json.NewDecoder(resp2.Body).Decode(&ready); err != nil {
		t.Fatalf("decode /readyz error = %v", err)
	}
	if ready.Ready || ready.Status != "UNANCHORED" {
		t.Fatalf("unexpected /readyz body: %+v", ready)
	}

	// GET /tt -> still returns valid t1$t2 fallback
	resp3, err := http.Get(ts.URL + "/tt")
	if err != nil {
		t.Fatalf("GET /tt error = %v", err)
	}
	defer resp3.Body.Close()
	assertSecurityHeaders(t, resp3)
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("GET /tt status = %d, want 200", resp3.StatusCode)
	}
	if got := resp3.Header.Get("X-GSTime-Status"); got != "UNANCHORED" {
		t.Fatalf("X-GSTime-Status = %q, want UNANCHORED", got)
	}
	if got := resp3.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	buf := make([]byte, 128)
	n, _ := resp3.Body.Read(buf)
	parts := strings.Split(string(buf[:n]), "$")
	if len(parts) != 2 {
		t.Fatalf("GET /tt body = %q, want t1$t2", string(buf[:n]))
	}
	if _, err := strconv.ParseInt(parts[0], 10, 64); err != nil {
		t.Fatalf("invalid t1: %v", err)
	}
	if _, err := strconv.ParseInt(parts[1], 10, 64); err != nil {
		t.Fatalf("invalid t2: %v", err)
	}

	// GET /time -> fallback RFC3339Nano
	resp4, err := http.Get(ts.URL + "/time")
	if err != nil {
		t.Fatalf("GET /time error = %v", err)
	}
	defer resp4.Body.Close()
	assertSecurityHeaders(t, resp4)
	n, _ = resp4.Body.Read(buf)
	if _, err := time.Parse(time.RFC3339Nano, string(buf[:n])); err != nil {
		t.Fatalf("GET /time body %q is not valid RFC3339Nano: %v", string(buf[:n]), err)
	}

	// GET /api/v1/gstime
	resp5, err := http.Get(ts.URL + "/api/v1/gstime")
	if err != nil {
		t.Fatalf("GET /api/v1/gstime error = %v", err)
	}
	defer resp5.Body.Close()
	assertSecurityHeaders(t, resp5)
	var gs GSTimeResponse
	if err := json.NewDecoder(resp5.Body).Decode(&gs); err != nil {
		t.Fatalf("decode /api/v1/gstime error = %v", err)
	}
	if gs.GSTime.Status != "UNANCHORED" || gs.GSTime.HasInterval || gs.GSTime.HasPastWatermark {
		t.Fatalf("unexpected unanchored gstime response: %+v", gs.GSTime)
	}
	if gs.GSTime.HasPublicInterval || gs.GSTime.PublicCenterNs != "" {
		t.Fatalf("expected empty publicCenterNs and hasPublicInterval=false when unanchored, got %+v", gs.GSTime)
	}
	if !gs.GSTime.PublicSymmetricEpsilonInfinite || gs.GSTime.PublicSymmetricEpsilonNs != "" {
		t.Fatalf("expected empty publicSymmetricEpsilonNs and publicSymmetricEpsilonInfinite=true when unanchored, got %+v", gs.GSTime)
	}
	if gs.GSTime.SymmetricEpsilonNs != "" {
		t.Fatalf("expected empty symmetricEpsilonNs when unanchored, got %q", gs.GSTime.SymmetricEpsilonNs)
	}
	if len(gs.Sources) != 4 {
		t.Fatalf("len(Sources) = %d, want 4", len(gs.Sources))
	}

	// GET /api/v1/assure/watermark -> available: false
	resp6, err := http.Get(ts.URL + "/api/v1/assure/watermark")
	if err != nil {
		t.Fatalf("GET /api/v1/assure/watermark error = %v", err)
	}
	defer resp6.Body.Close()
	var wm WatermarkResponse
	if err := json.NewDecoder(resp6.Body).Decode(&wm); err != nil {
		t.Fatalf("decode watermark error = %v", err)
	}
	if wm.Available || wm.Status != "UNANCHORED" {
		t.Fatalf("unexpected unanchored watermark: %+v", wm)
	}
}

func TestEndpointsSynced(t *testing.T) {
	srv, _, baseGst := newTestFixture(t, true)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// GET /readyz -> 200 OK
	resp, err := http.Get(ts.URL + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz error = %v", err)
	}
	defer resp.Body.Close()
	assertSecurityHeaders(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /readyz status = %d, want 200", resp.StatusCode)
	}
	var ready ReadyResponse
	if err := json.NewDecoder(resp.Body).Decode(&ready); err != nil {
		t.Fatalf("decode /readyz error = %v", err)
	}
	if !ready.Ready || ready.Status != "SYNCED" {
		t.Fatalf("unexpected synced /readyz: %+v", ready)
	}

	// GET /tt -> X-GSTime-Status: SYNCED
	respTT, err := http.Get(ts.URL + "/tt")
	if err != nil {
		t.Fatalf("GET /tt error = %v", err)
	}
	defer respTT.Body.Close()
	if got := respTT.Header.Get("X-GSTime-Status"); got != "SYNCED" {
		t.Fatalf("X-GSTime-Status = %q, want SYNCED", got)
	}

	// GET /time -> exact synced UTC string
	respTime, err := http.Get(ts.URL + "/time")
	if err != nil {
		t.Fatalf("GET /time error = %v", err)
	}
	defer respTime.Body.Close()
	buf := make([]byte, 128)
	n, _ := respTime.Body.Read(buf)
	if got := string(buf[:n]); got != "2026-06-15T12:00:00.000000000Z" {
		t.Fatalf("GET /time = %q, want 2026-06-15T12:00:00.000000000Z", got)
	}

	// GET /api/v1/gstime
	respGS, err := http.Get(ts.URL + "/api/v1/gstime")
	if err != nil {
		t.Fatalf("GET /api/v1/gstime error = %v", err)
	}
	defer respGS.Body.Close()
	assertSecurityHeaders(t, respGS)
	var gs GSTimeResponse
	if err := json.NewDecoder(respGS.Body).Decode(&gs); err != nil {
		t.Fatalf("decode /api/v1/gstime error = %v", err)
	}
	if gs.GSTime.Status != "SYNCED" || !gs.GSTime.HasInterval || !gs.GSTime.HasEstimate || !gs.GSTime.HasPastWatermark {
		t.Fatalf("unexpected synced gstime payload: %+v", gs.GSTime)
	}
	if gs.UTC.Estimate != "2026-06-15T12:00:00.000000000Z" {
		t.Fatalf("UTC.Estimate = %q", gs.UTC.Estimate)
	}
	wantWasmSum := sha256.Sum256([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})
	if gs.Server.WasmSHA256 != hex.EncodeToString(wantWasmSum[:]) {
		t.Fatalf("WasmSHA256 = %q, want %q", gs.Server.WasmSHA256, hex.EncodeToString(wantWasmSum[:]))
	}

	// GET /api/v1/assure/after with past timestamp -> CertainYes
	pastTs := strconv.FormatInt(int64(baseGst-100_000_000), 10)
	respAfter, err := http.Get(ts.URL + "/api/v1/assure/after?ts=" + pastTs)
	if err != nil {
		t.Fatalf("GET /api/v1/assure/after error = %v", err)
	}
	defer respAfter.Body.Close()
	var afterDec AssureDecisionResponse
	if err := json.NewDecoder(respAfter.Body).Decode(&afterDec); err != nil {
		t.Fatalf("decode after error = %v", err)
	}
	if afterDec.Operation != "after" || afterDec.Decision != "CertainYes" || afterDec.Status != "SYNCED" {
		t.Fatalf("unexpected after response: %+v", afterDec)
	}

	// GET /api/v1/assure/before with future timestamp -> CertainYes
	futureTs := strconv.FormatInt(int64(baseGst+100_000_000), 10)
	respBefore, err := http.Get(ts.URL + "/api/v1/assure/before?ts=" + futureTs)
	if err != nil {
		t.Fatalf("GET /api/v1/assure/before error = %v", err)
	}
	defer respBefore.Body.Close()
	var beforeDec AssureDecisionResponse
	if err := json.NewDecoder(respBefore.Body).Decode(&beforeDec); err != nil {
		t.Fatalf("decode before error = %v", err)
	}
	if beforeDec.Operation != "before" || beforeDec.Decision != "CertainYes" || beforeDec.Status != "SYNCED" {
		t.Fatalf("unexpected before response: %+v", beforeDec)
	}

	// GET /api/v1/assure/after with target_ns fallback param -> CertainYes
	respTargetNs, err := http.Get(ts.URL + "/api/v1/assure/after?target_ns=" + pastTs)
	if err != nil {
		t.Fatalf("GET /api/v1/assure/after?target_ns error = %v", err)
	}
	defer respTargetNs.Body.Close()
	var targetNsDec AssureDecisionResponse
	if err := json.NewDecoder(respTargetNs.Body).Decode(&targetNsDec); err != nil {
		t.Fatalf("decode target_ns error = %v", err)
	}
	if targetNsDec.Decision != "CertainYes" || targetNsDec.TargetNs != pastTs {
		t.Fatalf("unexpected target_ns response: %+v", targetNsDec)
	}

	// GET /api/v1/assure/after with inside-interval timestamp -> Unknown
	midTs := strconv.FormatInt(int64(baseGst), 10)
	respMid, err := http.Get(ts.URL + "/api/v1/assure/after?ts=" + midTs)
	if err != nil {
		t.Fatalf("GET /api/v1/assure/after mid error = %v", err)
	}
	defer respMid.Body.Close()
	var midDec AssureDecisionResponse
	if err := json.NewDecoder(respMid.Body).Decode(&midDec); err != nil {
		t.Fatalf("decode mid error = %v", err)
	}
	if midDec.Decision != "Unknown" {
		t.Fatalf("mid Decision = %q, want Unknown", midDec.Decision)
	}

	// Missing & invalid ts -> 400
	for _, u := range []string{"/api/v1/assure/after", "/api/v1/assure/before?ts=notanumber"} {
		badResp, err := http.Get(ts.URL + u)
		if err != nil {
			t.Fatalf("GET %s error = %v", u, err)
		}
		badResp.Body.Close()
		if badResp.StatusCode != http.StatusBadRequest {
			t.Fatalf("GET %s status = %d, want 400", u, badResp.StatusCode)
		}
	}

	// GET /api/v1/assure/watermark -> available: true
	respWM, err := http.Get(ts.URL + "/api/v1/assure/watermark")
	if err != nil {
		t.Fatalf("GET /api/v1/assure/watermark error = %v", err)
	}
	defer respWM.Body.Close()
	var wm WatermarkResponse
	if err := json.NewDecoder(respWM.Body).Decode(&wm); err != nil {
		t.Fatalf("decode watermark error = %v", err)
	}
	if !wm.Available || wm.Status != "SYNCED" {
		t.Fatalf("unexpected synced watermark: %+v", wm)
	}
	wmVal, err := strconv.ParseInt(wm.WatermarkNs, 10, 64)
	if err != nil || wmVal <= 0 {
		t.Fatalf("invalid watermarkNs: %q", wm.WatermarkNs)
	}
}

func TestStaticAssetsHeaders(t *testing.T) {
	srv, _, _ := newTestFixture(t, false)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// index.html -> Cache-Control: no-cache
	respIdx, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET / error = %v", err)
	}
	defer respIdx.Body.Close()
	assertSecurityHeaders(t, respIdx)
	if respIdx.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", respIdx.StatusCode)
	}
	if got := respIdx.Header.Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("GET / Cache-Control = %q, want no-cache", got)
	}

	// .wasm -> Content-Type: application/wasm, Cache-Control: no-cache
	respWasm, err := http.Get(ts.URL + "/gstime.wasm")
	if err != nil {
		t.Fatalf("GET /gstime.wasm error = %v", err)
	}
	defer respWasm.Body.Close()
	assertSecurityHeaders(t, respWasm)
	if got := respWasm.Header.Get("Content-Type"); got != "application/wasm" {
		t.Fatalf("GET /gstime.wasm Content-Type = %q, want application/wasm", got)
	}
	if got := respWasm.Header.Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("GET /gstime.wasm Cache-Control = %q, want no-cache", got)
	}

	// .js -> Cache-Control: public, max-age=3600
	respJS, err := http.Get(ts.URL + "/app.js")
	if err != nil {
		t.Fatalf("GET /app.js error = %v", err)
	}
	defer respJS.Body.Close()
	assertSecurityHeaders(t, respJS)
	if got := respJS.Header.Get("Cache-Control"); got != "public, max-age=3600" {
		t.Fatalf("GET /app.js Cache-Control = %q, want public, max-age=3600", got)
	}

	// /wasm.sha256 -> Cache-Control: no-cache and dynamically matches gstime.wasm digest
	respSha, err := http.Get(ts.URL + "/wasm.sha256")
	if err != nil {
		t.Fatalf("GET /wasm.sha256 error = %v", err)
	}
	defer respSha.Body.Close()
	assertSecurityHeaders(t, respSha)
	if respSha.StatusCode != http.StatusOK {
		t.Fatalf("GET /wasm.sha256 status = %d, want 200", respSha.StatusCode)
	}
	if got := respSha.Header.Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("GET /wasm.sha256 Cache-Control = %q, want no-cache", got)
	}
	shaBuf := make([]byte, 256)
	shaN, _ := respSha.Body.Read(shaBuf)
	wantSum := sha256.Sum256([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})
	wantShaBody := hex.EncodeToString(wantSum[:]) + "  gstime.wasm\n"
	if got := string(shaBuf[:shaN]); got != wantShaBody {
		t.Fatalf("GET /wasm.sha256 body = %q, want %q", got, wantShaBody)
	}

	// Directory listing blocked -> /assets/ returns 404
	respDir, err := http.Get(ts.URL + "/assets/")
	if err != nil {
		t.Fatalf("GET /assets/ error = %v", err)
	}
	defer respDir.Body.Close()
	assertSecurityHeaders(t, respDir)
	if respDir.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /assets/ status = %d, want 404", respDir.StatusCode)
	}

	// Missing .wasm -> 404 without public cache or application/wasm
	respMissing, err := http.Get(ts.URL + "/missing.wasm")
	if err != nil {
		t.Fatalf("GET /missing.wasm error = %v", err)
	}
	defer respMissing.Body.Close()
	if respMissing.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /missing.wasm status = %d, want 404", respMissing.StatusCode)
	}
	if got := respMissing.Header.Get("Cache-Control"); got != "" {
		t.Fatalf("GET /missing.wasm Cache-Control = %q, want empty", got)
	}
	if got := respMissing.Header.Get("Content-Type"); got == "application/wasm" {
		t.Fatalf("GET /missing.wasm Content-Type = %q, must not be application/wasm", got)
	}

	// /wasm.sha256 returns 404 when server has no wasmSHA256
	emptySrv := New(Options{StaticFS: fstest.MapFS{}})
	emptyTS := httptest.NewServer(emptySrv.Handler())
	defer emptyTS.Close()
	respNoSha, err := http.Get(emptyTS.URL + "/wasm.sha256")
	if err != nil {
		t.Fatalf("GET /wasm.sha256 (empty) error = %v", err)
	}
	defer respNoSha.Body.Close()
	assertSecurityHeaders(t, respNoSha)
	if respNoSha.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /wasm.sha256 (empty) status = %d, want 404", respNoSha.StatusCode)
	}
}
