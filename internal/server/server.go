package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"math"
	"net/http"
	"path"
	"runtime"
	"strconv"
	"strings"
	"time"

	"gosuda.org/gstime"
	gstimecfg "gosuda.org/gstime/config"
	"gosuda.org/gstime/core"
)

// Options configures a timeserver HTTP Server.
type Options struct {
	Service     *gstime.ClockService
	LeapHistory *core.LeapHistory
	ConfigID    [32]byte
	Sources     []gstimecfg.SourceConfig
	StaticFS    fs.FS
	WasmSHA256  string
	NowFunc     func() time.Time
}

// Server serves the timeserver HTTP API and static web assets.
type Server struct {
	svc        *gstime.ClockService
	lh         *core.LeapHistory
	configID   [32]byte
	sources    []SourceDTO
	staticFS   fs.FS
	wasmSHA256 string
	nowFunc    func() time.Time
	handler    http.Handler
}

// SourceDTO is the JSON representation of an upstream time source.
type SourceDTO struct {
	FaultDomainID string `json:"faultDomainId"`
	Endpoint      string `json:"endpoint"`
	NTS           bool   `json:"nts"`
}

// GSTimeResponse is the JSON payload for GET /api/v1/gstime.
// All 64-bit nanosecond fields are encoded as decimal strings to avoid
// IEEE-754 precision loss in JavaScript clients.
type GSTimeResponse struct {
	T1UnixNs string        `json:"t1UnixNs"`
	T2UnixNs string        `json:"t2UnixNs"`
	GSTime   GSTimeDTO     `json:"gstime"`
	UTC      UTCDTO        `json:"utc"`
	Sources  []SourceDTO   `json:"sources"`
	Server   ServerInfoDTO `json:"server"`
}

// GSTimeDTO carries the GSTime & GSTimeAssure snapshot fields.
type GSTimeDTO struct {
	Status                   string `json:"status"`
	Reason                   string `json:"reason"`
	HasInterval              bool   `json:"hasInterval"`
	HasEstimate              bool   `json:"hasEstimate"`
	IntervalEarliestNs       string `json:"intervalEarliestNs"`
	IntervalLatestNs         string `json:"intervalLatestNs"`
	EstimateNs               string `json:"estimateNs"`
	SymmetricEpsilonNs             string `json:"symmetricEpsilonNs"`
	HasPublicInterval              bool   `json:"hasPublicInterval"`
	PublicCenterNs                 string `json:"publicCenterNs"`
	PublicSymmetricEpsilonNs       string `json:"publicSymmetricEpsilonNs"`
	PublicSymmetricEpsilonInfinite bool   `json:"publicSymmetricEpsilonInfinite"`
	PastWatermarkNs          string `json:"pastWatermarkNs"`
	HasPastWatermark         bool   `json:"hasPastWatermark"`
	AssuranceGeneration      uint64 `json:"assuranceGeneration"`
	MappingGeneration        uint64 `json:"mappingGeneration"`
	AssuranceEpochID         string `json:"assuranceEpochId"`
	LeapHistoryID            string `json:"leapHistoryId"`
	ConfigID                 string `json:"configId"`
	FaultBudget              uint32 `json:"faultBudget"`
	EligibleDomains          uint32 `json:"eligibleDomains"`
	AgeNs                    string `json:"ageNs"`
}

// UTCDTO carries the civil UTC labels and POSIX projection.
type UTCDTO struct {
	Earliest     string `json:"earliest"`
	Latest       string `json:"latest"`
	Estimate     string `json:"estimate"`
	UnixNanos    string `json:"unixNanos"`
	IsLeapSecond bool   `json:"isLeapSecond"`
}

// ServerInfoDTO carries runtime metadata for the timeserver instance.
type ServerInfoDTO struct {
	GoVersion  string `json:"goVersion"`
	WasmSHA256 string `json:"wasmSha256"`
}

// AssureDecisionResponse is the JSON payload for /api/v1/assure/after and /before.
type AssureDecisionResponse struct {
	Operation          string `json:"operation"`
	TargetNs           string `json:"targetNs"`
	Decision           string `json:"decision"`
	Status             string `json:"status"`
	Reason             string `json:"reason"`
	HasInterval        bool   `json:"hasInterval"`
	IntervalEarliestNs string `json:"intervalEarliestNs"`
	IntervalLatestNs   string `json:"intervalLatestNs"`
}

// WatermarkResponse is the JSON payload for /api/v1/assure/watermark.
type WatermarkResponse struct {
	WatermarkNs string `json:"watermarkNs"`
	Status      string `json:"status"`
	Reason      string `json:"reason"`
	Available   bool   `json:"available"`
}

// ReadyResponse is the JSON payload for /readyz.
type ReadyResponse struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
	Ready  bool   `json:"ready"`
}

// New constructs a Server with all routes and security headers wired.
func New(opts Options) *Server {
	nowFn := opts.NowFunc
	if nowFn == nil {
		nowFn = time.Now
	}

	sources := make([]SourceDTO, len(opts.Sources))
	for i, src := range opts.Sources {
		sources[i] = SourceDTO{
			FaultDomainID: src.FaultDomainID,
			Endpoint:      src.Endpoint,
			NTS:           src.NTS,
		}
	}

	wasmHash := opts.WasmSHA256
	if wasmHash == "" && opts.StaticFS != nil {
		wasmHash = computeWasmSHA256(opts.StaticFS)
	}

	s := &Server{
		svc:        opts.Service,
		lh:         opts.LeapHistory,
		configID:   opts.ConfigID,
		sources:    sources,
		staticFS:   opts.StaticFS,
		wasmSHA256: wasmHash,
		nowFunc:    nowFn,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /tt", s.handleTT)
	mux.HandleFunc("GET /time", s.handleTime)
	mux.HandleFunc("GET /api/v1/gstime", s.handleGSTime)
	mux.HandleFunc("GET /api/v1/assure/after", s.handleAssureAfter)
	mux.HandleFunc("GET /api/v1/assure/before", s.handleAssureBefore)
	mux.HandleFunc("GET /api/v1/assure/watermark", s.handleWatermark)
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	mux.HandleFunc("GET /wasm.sha256", s.handleWasmSHA256)
	mux.Handle("GET /", s.staticHandler())

	s.handler = securityHeadersMiddleware(mux)
	return s
}

// Handler returns the root http.Handler wrapped in security & isolation headers.
func (s *Server) Handler() http.Handler {
	return s.handler
}

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Embedder-Policy", "require-corp")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) currentUnixNs() (int64, string) {
	status := gstime.StatusUnanchored
	if s.svc != nil {
		snap := s.svc.Now()
		status = snap.Status
		if (status == gstime.StatusSynced || status == gstime.StatusHoldover) && s.lh != nil && snap.HasEstimate {
			return int64(s.lh.GstInstantToUnixProjection(snap.Estimate).Nanos), status.String()
		}
	}
	return s.nowFunc().UTC().UnixNano(), status.String()
}

func (s *Server) handleTT(w http.ResponseWriter, _ *http.Request) {
	t1, status := s.currentUnixNs()

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-GSTime-Status", status)

	t2, _ := s.currentUnixNs()
	if t2 < t1 {
		t2 = t1
	}

	var buf [48]byte
	out := strconv.AppendInt(buf[:0], t1, 10)
	out = append(out, '$')
	out = strconv.AppendInt(out, t2, 10)

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}

func (s *Server) handleTime(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	var formatted string
	if s.svc != nil && s.lh != nil {
		if utcNow, err := s.svc.NowUtc(s.lh.ID); err == nil && utcNow.HasEstimate {
			formatted = utcNow.Estimate.String()
		}
	}
	if formatted == "" {
		formatted = s.nowFunc().UTC().Format(time.RFC3339Nano)
	}

	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, formatted)
}

func (s *Server) handleGSTime(w http.ResponseWriter, _ *http.Request) {
	var (
		snap core.AssuredNow
		pub  core.PublicAssuredNow
	)

	if s.svc != nil {
		snap = s.svc.Now()
		pub = s.svc.NowPublicAssured()
	} else {
		snap.Status = gstime.StatusUnanchored
		snap.Reason = gstime.ReasonNoEligibleDomains
		pub.PublicSymmetricEpsilon = core.ErrorInfinity
		pub.Center = math.MinInt64
	}

	var (
		hasWatermark bool
		watermarkNs  = "0"
	)
	if s.svc != nil && s.lh != nil {
		if wm, _, err := s.svc.PastWatermark(snap.AssuranceEpochID, s.lh.ID, s.configID); err == nil {
			hasWatermark = true
			watermarkNs = strconv.FormatInt(int64(wm), 10)
		}
	}

	var (
		t1           int64
		t2           int64
		unixNanosStr string
		isLeapSecond bool
		utcDTO       UTCDTO
	)
	if s.lh != nil && snap.HasEstimate {
		proj := s.lh.GstInstantToUnixProjection(snap.Estimate)
		unixNanosStr = strconv.FormatInt(int64(proj.Nanos), 10)
		isLeapSecond = proj.IsLeapSecond
		if snap.Status == gstime.StatusSynced || snap.Status == gstime.StatusHoldover {
			t1 = int64(proj.Nanos)
			t2 = t1
		} else {
			t1 = s.nowFunc().UTC().UnixNano()
			t2 = s.nowFunc().UTC().UnixNano()
			if t2 < t1 {
				t2 = t1
			}
		}
	} else {
		t1 = s.nowFunc().UTC().UnixNano()
		t2 = s.nowFunc().UTC().UnixNano()
		if t2 < t1 {
			t2 = t1
		}
		unixNanosStr = strconv.FormatInt(t1, 10)
	}

	utcDTO.UnixNanos = unixNanosStr
	utcDTO.IsLeapSecond = isLeapSecond
	if s.lh != nil {
		if snap.HasInterval {
			utcDTO.Earliest = s.lh.GstInstantToUtc(snap.Interval.Earliest).String()
			utcDTO.Latest = s.lh.GstInstantToUtc(snap.Interval.Latest).String()
		}
		if snap.HasEstimate {
			utcDTO.Estimate = s.lh.GstInstantToUtc(snap.Estimate).String()
		}
	}

	symEpsNs := ""
	if snap.HasSymmetricEpsilon && snap.SymmetricEpsilon != core.ErrorInfinity {
		symEpsNs = strconv.FormatUint(uint64(snap.SymmetricEpsilon), 10)
	}

	hasPubInterval := pub.HasInterval && pub.Center != math.MinInt64
	pubCenterNs := ""
	if hasPubInterval {
		pubCenterNs = strconv.FormatInt(int64(pub.Center), 10)
	}

	pubSymEpsInfinite := pub.PublicSymmetricEpsilon == core.ErrorInfinity
	pubSymEpsNs := ""
	if !pubSymEpsInfinite {
		pubSymEpsNs = strconv.FormatUint(uint64(pub.PublicSymmetricEpsilon), 10)
	}

	leapID := snap.LeapHistoryID
	if leapID == ([32]byte{}) && s.lh != nil {
		leapID = s.lh.ID
	}
	cfgID := snap.ConfigID
	if cfgID == ([32]byte{}) {
		cfgID = s.configID
	}

	resp := GSTimeResponse{
		T1UnixNs: strconv.FormatInt(t1, 10),
		T2UnixNs: strconv.FormatInt(t2, 10),
		GSTime: GSTimeDTO{
			Status:                         snap.Status.String(),
			Reason:                         string(snap.Reason),
			HasInterval:                    snap.HasInterval,
			HasEstimate:                    snap.HasEstimate,
			IntervalEarliestNs:             strconv.FormatInt(int64(snap.Interval.Earliest), 10),
			IntervalLatestNs:               strconv.FormatInt(int64(snap.Interval.Latest), 10),
			EstimateNs:                     strconv.FormatInt(int64(snap.Estimate), 10),
			SymmetricEpsilonNs:             symEpsNs,
			HasPublicInterval:              hasPubInterval,
			PublicCenterNs:                 pubCenterNs,
			PublicSymmetricEpsilonNs:       pubSymEpsNs,
			PublicSymmetricEpsilonInfinite: pubSymEpsInfinite,
			PastWatermarkNs:                watermarkNs,
			HasPastWatermark:               hasWatermark,
			AssuranceGeneration:            uint64(snap.AssuranceGeneration),
			MappingGeneration:              uint64(snap.MappingGeneration),
			AssuranceEpochID:               hex.EncodeToString(snap.AssuranceEpochID[:]),
			LeapHistoryID:                  hex.EncodeToString(leapID[:]),
			ConfigID:                       hex.EncodeToString(cfgID[:]),
			FaultBudget:                    snap.FaultBudget,
			EligibleDomains:                snap.EligibleDomains,
			AgeNs:                          strconv.FormatInt(int64(snap.Age), 10),
		},
		UTC:     utcDTO,
		Sources: s.sources,
		Server: ServerInfoDTO{
			GoVersion:  runtime.Version(),
			WasmSHA256: s.wasmSHA256,
		},
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAssureAfter(w http.ResponseWriter, r *http.Request) {
	s.handleAssureComparison(w, r, "after")
}

func (s *Server) handleAssureBefore(w http.ResponseWriter, r *http.Request) {
	s.handleAssureComparison(w, r, "before")
}

func (s *Server) handleAssureComparison(w http.ResponseWriter, r *http.Request, op string) {
	q := r.URL.Query()
	tsStr := strings.TrimSpace(q.Get("ts"))
	if tsStr == "" {
		tsStr = strings.TrimSpace(q.Get("target_ns"))
	}
	if tsStr == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing required query parameter: ts"})
		return
	}
	tsVal, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid int64 query parameter: ts"})
		return
	}

	target := core.GstInstant(tsVal)
	var (
		dec    core.Decision
		status core.SyncStatus
		reason core.StatusReason
		snap   core.AssuredNow
	)

	if s.svc != nil {
		snap = s.svc.Now()
		status = snap.Status
		reason = snap.Reason
		dec = gstime.Unknown
		if snap.HasInterval {
			if op == "after" {
				if snap.Interval.Earliest > target {
					dec = gstime.CertainYes
				} else if snap.Interval.Latest <= target {
					dec = gstime.CertainNo
				}
			} else {
				if snap.Interval.Latest < target {
					dec = gstime.CertainYes
				} else if snap.Interval.Earliest >= target {
					dec = gstime.CertainNo
				}
			}
		}
	} else {
		dec = gstime.Unknown
		status = gstime.StatusUnanchored
		reason = gstime.ReasonNoEligibleDomains
	}

	writeJSON(w, http.StatusOK, AssureDecisionResponse{
		Operation:          op,
		TargetNs:           strconv.FormatInt(tsVal, 10),
		Decision:           dec.String(),
		Status:             status.String(),
		Reason:             string(reason),
		HasInterval:        snap.HasInterval,
		IntervalEarliestNs: strconv.FormatInt(int64(snap.Interval.Earliest), 10),
		IntervalLatestNs:   strconv.FormatInt(int64(snap.Interval.Latest), 10),
	})
}

func (s *Server) handleWatermark(w http.ResponseWriter, _ *http.Request) {
	if s.svc == nil || s.lh == nil {
		writeJSON(w, http.StatusOK, WatermarkResponse{
			WatermarkNs: "0",
			Status:      gstime.StatusUnanchored.String(),
			Reason:      string(gstime.ReasonNoEligibleDomains),
			Available:   false,
		})
		return
	}

	snap := s.svc.Now()
	wm, status, err := s.svc.PastWatermark(snap.AssuranceEpochID, s.lh.ID, s.configID)
	available := err == nil
	wmStr := "0"
	if available {
		wmStr = strconv.FormatInt(int64(wm), 10)
	}

	writeJSON(w, http.StatusOK, WatermarkResponse{
		WatermarkNs: wmStr,
		Status:      status.String(),
		Reason:      string(snap.Reason),
		Available:   available,
	})
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReadyz(w http.ResponseWriter, _ *http.Request) {
	status := gstime.StatusUnanchored
	reason := gstime.ReasonNoEligibleDomains
	if s.svc != nil {
		snap := s.svc.Now()
		status = snap.Status
		reason = snap.Reason
	}

	ready := status == gstime.StatusSynced || status == gstime.StatusHoldover
	code := http.StatusServiceUnavailable
	if ready {
		code = http.StatusOK
	}

	writeJSON(w, code, ReadyResponse{
		Status: status.String(),
		Reason: string(reason),
		Ready:  ready,
	})
}

func (s *Server) handleWasmSHA256(w http.ResponseWriter, r *http.Request) {
	if s.wasmSHA256 == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, s.wasmSHA256+"  gstime.wasm\n")
}

func (s *Server) staticHandler() http.Handler {
	if s.staticFS == nil {
		return http.NotFoundHandler()
	}
	fileServer := http.FileServer(http.FS(s.staticFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := path.Clean("/" + r.URL.Path)
		fsPath := strings.TrimPrefix(cleanPath, "/")
		if fsPath == "" {
			fsPath = "index.html"
		}
		info, statErr := fs.Stat(s.staticFS, fsPath)
		if statErr == nil && info.IsDir() {
			http.NotFound(w, r)
			return
		}

		if statErr == nil {
			switch {
			case cleanPath == "/" || cleanPath == "/index.html" || cleanPath == "/wasm.sha256":
				w.Header().Set("Cache-Control", "no-cache")
			case strings.HasSuffix(cleanPath, ".wasm"):
				w.Header().Set("Content-Type", "application/wasm")
				w.Header().Set("Cache-Control", "no-cache")
			default:
				w.Header().Set("Cache-Control", "public, max-age=3600")
			}
		}
		fileServer.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

func computeWasmSHA256(fsys fs.FS) string {
	if data, err := fs.ReadFile(fsys, "gstime.wasm"); err == nil {
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}
	var digest string
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || digest != "" {
			return nil
		}
		if strings.HasSuffix(p, ".wasm") {
			data, readErr := fs.ReadFile(fsys, p)
			if readErr == nil {
				sum := sha256.Sum256(data)
				digest = hex.EncodeToString(sum[:])
				return fs.SkipAll
			}
		}
		return nil
	})
	return digest
}
