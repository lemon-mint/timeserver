(() => {
  'use strict';

  const WORLD_ZONES = [
    { city: 'UTC', zone: 'UTC' },
    { city: 'Seoul', zone: 'Asia/Seoul' },
    { city: 'Tokyo', zone: 'Asia/Tokyo' },
    { city: 'Singapore', zone: 'Asia/Singapore' },
    { city: 'San Francisco', zone: 'America/Los_Angeles' },
    { city: 'New York', zone: 'America/New_York' },
    { city: 'London', zone: 'Europe/London' },
    { city: 'Frankfurt', zone: 'Europe/Berlin' }
  ];

  const SAMPLE_COUNT = 8;
  const RESYNC_INTERVAL_MS = 60000;
  const CLOCK_JUMP_THRESHOLD_MS = 750;
  const NS_PER_MS = 1000000;
  const NS_PER_MS_BIG = 1000000n;
  const TAI_UTC_OFFSET_NS = 27000000000n;
  const ERROR_INFINITY_NS = 9223372036854775807n;

  const dtfCache = new Map();

  const state = {
    hour12: false,
    tz: 'local',
    predicate: 'after',
    syncing: false,
    // Client synchronization estimate (ms relative to local Date.now())
    offsetMs: 0,
    errorMs: 0,
    rttMs: 0,
    rawSamples: [],
    samples: [],
    inlierMask: [],
    syncedAtPerf: 0,
    // Latest server /api/v1/gstime snapshot
    server: null,
    // Wall-clock jump detector anchor
    wallPerfDelta: Date.now() - performance.now(),
    // WASM status
    wasmReady: false,
    wasmVersion: 'WebAssembly',
    wasmShaActual: '',
    wasmShaExpected: '',
    wasmVerified: null,
    wasmError: '',
    // UI throttle
    lastWorldPaint: 0,
    lastEnvelopePaint: 0,
    toastTimer: null
  };

  const els = {};

  function $(id) {
    return document.getElementById(id);
  }

  function initElements() {
    els.html = document.documentElement;
    els.themeToggle = $('theme-toggle');
    els.resyncBtn = $('resync-btn');
    els.tzSelect = $('tz-select');
    els.clockDate = $('clock-date');
    els.clockHms = $('clock-hms');
    els.clockMs = $('clock-ms');
    els.clockAmpm = $('clock-ampm');
    els.metricStatus = $('metric-status');
    els.metricOffset = $('metric-offset');
    els.metricUncertainty = $('metric-uncertainty');
    els.metricWidth = $('metric-width');
    els.metricEngine = $('metric-engine');
    els.envelopeSvg = $('envelope-svg');
    els.envEarliest = $('env-earliest');
    els.envEstimate = $('env-estimate');
    els.envLatest = $('env-latest');
    els.envWatermark = $('env-watermark');
    els.legendClientErr = $('legend-client-err');
    els.legendServerErr = $('legend-server-err');
    els.assureInput = $('assure-input');
    els.assureEvalBtn = $('assure-eval-btn');
    els.serverDecision = $('server-decision');
    els.serverBounds = $('server-bounds');
    els.wasmDecision = $('wasm-decision');
    els.wasmBounds = $('wasm-bounds');
    els.worldGrid = $('world-grid');
    els.marzulloSvg = $('marzullo-svg');
    els.marzulloSummary = $('marzullo-summary');
    els.telemetrySyncAge = $('telemetry-sync-age');
    els.metaDomains = $('meta-domains');
    els.metaBudget = $('meta-budget');
    els.metaLeap = $('meta-leap');
    els.metaConfig = $('meta-config');
    els.metaEpoch = $('meta-epoch');
    els.metaGens = $('meta-gens');
    els.wasmShaFull = $('wasm-sha-full');
    els.toast = $('toast');
    els.curlTt = $('curl-tt');
    els.curlGstime = $('curl-gstime');
    els.curlAssure = $('curl-assure');
  }

  function showToast(message) {
    if (!els.toast) return;
    els.toast.textContent = message;
    els.toast.hidden = false;
    clearTimeout(state.toastTimer);
    state.toastTimer = setTimeout(() => {
      els.toast.hidden = true;
    }, 2200);
  }

  async function copyText(text, label) {
    try {
      await navigator.clipboard.writeText(text);
      showToast(label ? `Copied ${label}` : 'Copied to clipboard');
    } catch {
      showToast('Clipboard is not available in this browser');
    }
  }

  function safeGetStorage(key) {
    try {
      return window.localStorage.getItem(key);
    } catch {
      return null;
    }
  }

  function safeSetStorage(key, val) {
    try {
      window.localStorage.setItem(key, val);
    } catch {
      // Ignore storage errors when localStorage is blocked
    }
  }

  function updateThemeToggleAria(theme) {
    if (!els.themeToggle) return;
    els.themeToggle.setAttribute(
      'aria-label',
      theme === 'dark' ? 'Switch to light color theme' : 'Switch to dark color theme'
    );
  }

  function initTheme() {
    const param = new URLSearchParams(window.location.search).get('theme');
    const saved = safeGetStorage('gstime-theme');
    const mq = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;
    const prefersDark = mq ? mq.matches : false;
    const theme = (param === 'dark' || param === 'light') ? param : (saved || (prefersDark ? 'dark' : 'light'));
    els.html.setAttribute('data-theme', theme);
    updateThemeToggleAria(theme);

    if (mq && typeof mq.addEventListener === 'function') {
      mq.addEventListener('change', (e) => {
        if (safeGetStorage('gstime-theme')) return;
        const next = e.matches ? 'dark' : 'light';
        els.html.setAttribute('data-theme', next);
        updateThemeToggleAria(next);
        renderEnvelope();
        renderMarzulloPlot();
      });
    }
  }

  function toggleTheme() {
    const next = els.html.getAttribute('data-theme') === 'dark' ? 'light' : 'dark';
    els.html.setAttribute('data-theme', next);
    safeSetStorage('gstime-theme', next);
    updateThemeToggleAria(next);
    renderEnvelope();
    renderMarzulloPlot();
  }

  function updateCurlOrigin() {
    const origin = window.location.origin && window.location.origin !== 'null'
      ? window.location.origin
      : 'http://localhost:8080';
    if (els.curlTt) els.curlTt.textContent = `curl -s ${origin}/tt`;
    if (els.curlGstime) els.curlGstime.textContent = `curl -s ${origin}/api/v1/gstime | jq .`;
    if (els.curlAssure) {
      els.curlAssure.textContent = `curl -s "${origin}/api/v1/assure/after?ts=${getEstimatedGstNs().toString()}" | jq .`;
    }
  }

  /* ------------------------------------------------------------------------
     SHA-256 & Reproducible Go WASM Loader
     ------------------------------------------------------------------------ */
  function toHex(buffer) {
    const bytes = new Uint8Array(buffer);
    let out = '';
    for (let i = 0; i < bytes.length; i++) {
      out += bytes[i].toString(16).padStart(2, '0');
    }
    return out;
  }

  function updateEngineBadge() {
    const shortSha = state.wasmShaActual ? state.wasmShaActual.slice(0, 10) : '';
    if (state.wasmReady) {
      const mark = state.wasmVerified === true ? 'verified' : state.wasmVerified === false ? 'mismatch' : 'unverified';
      els.metricEngine.textContent = shortSha
        ? `WebAssembly (${mark}) · ${shortSha}`
        : `WebAssembly (${mark})`;
    } else if (state.wasmVerified === false) {
      const reason = state.wasmError === 'SHA-256 digest mismatch'
        ? 'checksum mismatch'
        : 'verification required';
      els.metricEngine.textContent = `JavaScript fallback (${reason})`;
    } else {
      els.metricEngine.textContent = 'JavaScript fallback';
    }

    if (els.wasmShaFull) {
      if (state.wasmShaActual) {
        const badge = state.wasmVerified === true
          ? 'verified against /wasm.sha256'
          : state.wasmError === 'SHA-256 digest mismatch'
            ? 'checksum mismatch with /wasm.sha256, skipped'
            : '/wasm.sha256 missing or invalid, skipped';
        els.wasmShaFull.textContent = `${state.wasmShaActual} (${badge})`;
      } else {
        els.wasmShaFull.textContent = state.wasmError
          ? `Local WASM module unavailable (${state.wasmError}), using JavaScript fallback`
          : 'Local WASM module unavailable, using JavaScript fallback';
      }
    }
  }

  async function loadAndVerifyWasm() {
    try {
      const [wasmRes, shaRes] = await Promise.all([
        fetch('/gstime.wasm', { cache: 'no-cache' }),
        fetch('/wasm.sha256', { cache: 'no-cache' }).catch(() => null)
      ]);

      if (!wasmRes.ok) {
        throw new Error(`HTTP ${wasmRes.status}`);
      }

      if (shaRes && shaRes.ok) {
        const rawSha = (await shaRes.text()).trim().split(/\s+/)[0].toLowerCase();
        if (/^[0-9a-f]{64}$/.test(rawSha)) {
          state.wasmShaExpected = rawSha;
        }
      }

      const buf = await wasmRes.arrayBuffer();
      if (!window.crypto || !window.crypto.subtle) {
        state.wasmVerified = false;
        state.wasmError = 'Web Crypto API unavailable for SHA-256 verification';
        state.wasmReady = false;
        updateEngineBadge();
        return false;
      }

      const digest = await window.crypto.subtle.digest('SHA-256', buf);
      state.wasmShaActual = toHex(digest);

      if (!state.wasmShaExpected || !/^[0-9a-f]{64}$/.test(state.wasmShaExpected)) {
        state.wasmVerified = false;
        state.wasmError = 'Expected SHA-256 digest missing or malformed';
        state.wasmReady = false;
        updateEngineBadge();
        return false;
      }

      state.wasmVerified = state.wasmShaActual === state.wasmShaExpected;
      if (!state.wasmVerified) {
        state.wasmError = 'SHA-256 digest mismatch';
        state.wasmReady = false;
        updateEngineBadge();
        showToast('Module checksum mismatch, using JavaScript fallback');
        return false;
      }

      if (typeof window.Go !== 'function') {
        throw new Error('wasm_exec.js Go runtime missing');
      }

      const go = new window.Go();
      const { instance } = await WebAssembly.instantiate(buf, go.importObject);

      const readyPromise = new Promise((resolve) => {
        if (window.gstimeWasm) {
          resolve(true);
          return;
        }
        let settled = false;
        const onReady = () => {
          if (settled) return;
          settled = true;
          window.removeEventListener('gstime-wasm-ready', onReady);
          resolve(true);
        };
        window.addEventListener('gstime-wasm-ready', onReady, { once: true });
        setTimeout(() => {
          if (settled) return;
          settled = true;
          window.removeEventListener('gstime-wasm-ready', onReady);
          resolve(Boolean(window.gstimeWasm));
        }, 2000);
      });

      // Run Go main() without awaiting exit (it stays alive for JS callbacks)
      Promise.resolve(go.run(instance)).catch(() => {
        state.wasmReady = false;
        updateEngineBadge();
      });

      const ready = await readyPromise;
      if (ready && window.gstimeWasm) {
        state.wasmReady = true;
        state.wasmVersion = 'WebAssembly';
      }
    } catch (err) {
      state.wasmReady = false;
      state.wasmError = err && err.message ? err.message : 'load failed';
    }
    updateEngineBadge();
    return state.wasmReady;
  }

  /* ------------------------------------------------------------------------
     Marzullo / Intersection Math (Go WASM primary, pure-JS fallback)
     ------------------------------------------------------------------------ */
  function jsComputeSample(t0Ms, t1Str, t2Str, t3Ms) {
    const t1Ms = Number(t1Str) / NS_PER_MS;
    const t2Ms = Number(t2Str) / NS_PER_MS;
    const offset = ((t1Ms - t0Ms) + (t2Ms - t3Ms)) / 2;
    const rtt = Math.max(0, (t3Ms - t0Ms) - (t2Ms - t1Ms));
    const error = rtt / 2;
    return {
      offset,
      error,
      rtt,
      low: offset - error,
      high: offset + error,
      offsetNsStr: String(Math.round(offset * NS_PER_MS)),
      errorNsStr: String(Math.round(error * NS_PER_MS))
    };
  }

  function jsIntersect(samples) {
    if (!samples.length) {
      return { offset: 0, error: 0, low: 0, high: 0, inliers: 0, mask: [], offsetNsStr: '0', errorNsStr: '0' };
    }
    const tuples = [];
    for (let i = 0; i < samples.length; i++) {
      const s = samples[i];
      tuples.push({ val: s.offset - s.error, type: -1 });
      tuples.push({ val: s.offset + s.error, type: 1 });
    }
    tuples.sort((a, b) => (a.val !== b.val ? a.val - b.val : a.type - b.type));

    let best = 0;
    let cnt = 0;
    let bestStart = samples[0].offset - samples[0].error;
    let bestEnd = samples[0].offset + samples[0].error;

    for (let i = 0; i < tuples.length - 1; i++) {
      cnt -= tuples[i].type;
      if (cnt > best) {
        best = cnt;
        bestStart = tuples[i].val;
        bestEnd = tuples[i + 1].val;
      }
    }

    const offset = (bestStart + bestEnd) / 2;
    const error = Math.max(0, (bestEnd - bestStart) / 2);
    const mask = samples.map((s) => (s.offset - s.error <= bestEnd + 1e-6) && (s.offset + s.error >= bestStart - 1e-6));
    return {
      offset,
      error,
      low: bestStart,
      high: bestEnd,
      inliers: best,
      mask,
      offsetNsStr: String(Math.round(offset * NS_PER_MS)),
      errorNsStr: String(Math.round(error * NS_PER_MS))
    };
  }

  function computeSampleWithEngine(t0Ms, t1Str, t2Str, t3Ms) {
    if (state.wasmReady && window.gstimeWasm && typeof window.gstimeWasm.computeSample === 'function') {
      try {
        const res = window.gstimeWasm.computeSample(t0Ms, t1Str, t2Str, t3Ms);
        const obj = typeof res === 'string' ? JSON.parse(res) : res;
        if (obj && obj.ok === true) {
          const offsetNsStr = obj.offsetNsStr || String(obj.offsetNs ?? 0);
          const errorNsStr = obj.errorNsStr || String(obj.errorNs ?? 0);
          const rttNsStr = obj.rttNsStr || String(obj.rttNs ?? 0);
          const offset = Number(offsetNsStr) / NS_PER_MS;
          const error = Math.abs(Number(errorNsStr)) / NS_PER_MS;
          const rtt = Math.max(0, Number(rttNsStr) / NS_PER_MS);
          if (Number.isFinite(offset) && Number.isFinite(error)) {
            return {
              offset,
              error,
              rtt,
              low: offset - error,
              high: offset + error,
              offsetNsStr,
              errorNsStr
            };
          }
        }
      } catch {
        // Fall through to JS calculation
      }
    }
    return jsComputeSample(t0Ms, t1Str, t2Str, t3Ms);
  }

  function intersectWithEngine(samples) {
    const jsRes = jsIntersect(samples);
    if (state.wasmReady && window.gstimeWasm && typeof window.gstimeWasm.intersect === 'function') {
      try {
        const payload = samples.map((s) => ({
          offsetNsStr: s.offsetNsStr || String(Math.round(s.offset * NS_PER_MS)),
          errorNsStr: s.errorNsStr || String(Math.round(s.error * NS_PER_MS))
        }));
        const res = window.gstimeWasm.intersect(payload);
        const obj = typeof res === 'string' ? JSON.parse(res) : res;
        if (obj && obj.ok === true) {
          const offsetNsStr = obj.offsetNsStr || String(obj.offsetNs ?? 0);
          const errorNsStr = obj.errorNsStr || String(obj.errorNs ?? 0);
          const offset = Number(offsetNsStr) / NS_PER_MS;
          const error = Math.abs(Number(errorNsStr)) / NS_PER_MS;
          if (Number.isFinite(offset) && Number.isFinite(error)) {
            const low = offset - error;
            const high = offset + error;
            const mask = Array.isArray(obj.inliers) && obj.inliers.length === samples.length
              ? obj.inliers.map(Boolean)
              : samples.map((s) => (s.offset - s.error <= high + 1e-6) && (s.offset + s.error >= low - 1e-6));
            const inliers = mask.filter(Boolean).length;
            return { offset, error, low, high, inliers, mask, offsetNsStr, errorNsStr };
          }
        }
      } catch {
        // Use JS result
      }
    }
    return jsRes;
  }

  /* ------------------------------------------------------------------------
     Server Payload Normalization & Sync Burst
     ------------------------------------------------------------------------ */
  function pick(obj, keys, fallback = null) {
    if (!obj || typeof obj !== 'object') return fallback;
    for (let i = 0; i < keys.length; i++) {
      if (obj[keys[i]] !== undefined && obj[keys[i]] !== null) {
        return obj[keys[i]];
      }
    }
    return fallback;
  }

  function isInfiniteNs(nsBig) {
    return nsBig === null || nsBig >= ERROR_INFINITY_NS;
  }

  function normalizeServerSnapshot(raw) {
    if (!raw || typeof raw !== 'object') return null;
    const g = raw.gstime || {};

    const statusRaw = String(g.status || 'UNANCHORED').toUpperCase();
    const reason = String(g.reason || '');
    const hasInterval = Boolean(g.hasInterval);
    const hasEstimate = Boolean(g.hasEstimate);
    const hasPastWatermark = Boolean(g.hasPastWatermark);

    const earliestNs = hasInterval ? toBigIntOrNull(g.intervalEarliestNs) : null;
    const latestNs = hasInterval ? toBigIntOrNull(g.intervalLatestNs) : null;
    const estimateNs = hasEstimate ? toBigIntOrNull(g.estimateNs) : null;
    const symEpsNs = toBigIntOrNull(g.symmetricEpsilonNs);
    const watermarkNs = hasPastWatermark ? toBigIntOrNull(g.pastWatermarkNs) : null;

    const isInfiniteError = !hasInterval || isInfiniteNs(symEpsNs) || earliestNs === null || latestNs === null;
    const serverErrMs = isInfiniteError
      ? Infinity
      : (symEpsNs !== null ? Number(symEpsNs) / NS_PER_MS : Number(latestNs - earliestNs) / (2 * NS_PER_MS));

    return {
      raw,
      fetchedAtPerf: performance.now(),
      status: statusRaw,
      reason,
      hasInterval,
      hasEstimate,
      hasPastWatermark,
      isInfiniteError,
      earliestNs,
      estimateNs,
      latestNs,
      watermarkNs,
      serverErrMs,
      sources: Array.isArray(raw.sources) ? raw.sources : [],
      eligibleDomains: g.eligibleDomains !== undefined && g.eligibleDomains !== null ? g.eligibleDomains : null,
      faultBudget: g.faultBudget !== undefined && g.faultBudget !== null ? g.faultBudget : null,
      leapHistoryId: g.leapHistoryId || 'GSTL1',
      configId: g.configId || '--',
      epochId: g.assuranceEpochId || '--',
      assuranceGen: g.assuranceGeneration !== undefined && g.assuranceGeneration !== null ? g.assuranceGeneration : '--',
      mappingGen: g.mappingGeneration !== undefined && g.mappingGeneration !== null ? g.mappingGeneration : '--'
    };
  }

  function toBigIntOrNull(val) {
    if (val === null || val === undefined || val === '') return null;
    try {
      if (typeof val === 'bigint') return val;
      if (typeof val === 'number' && Number.isFinite(val)) return BigInt(Math.round(val));
      if (typeof val === 'string' && /^-?\d+$/.test(val.trim())) return BigInt(val.trim());
    } catch {
      return null;
    }
    return null;
  }

  function parseTTResponse(text) {
    const parts = text.trim().split('$');
    if (parts.length !== 2) return null;
    const t1Str = parts[0].trim();
    const t2Str = parts[1].trim();
    if (!/^-?\d+$/.test(t1Str) || !/^-?\d+$/.test(t2Str)) return null;
    return { t1Str, t2Str };
  }

  function applyRawSamples(rawSamples) {
    if (!rawSamples.length) return;
    const samples = rawSamples.map((r) => computeSampleWithEngine(r.t0, r.t1Str, r.t2Str, r.t3));
    const converged = intersectWithEngine(samples);
    state.samples = samples;
    state.offsetMs = converged.offset;
    state.errorMs = converged.error;
    state.inlierMask = converged.mask;
    state.rttMs = samples.reduce((acc, s) => acc + s.rtt, 0) / samples.length;
  }

  async function runSyncBurst() {
    if (state.syncing) return;
    state.syncing = true;
    els.html.setAttribute('data-state', 'syncing');
    if (els.resyncBtn) els.resyncBtn.classList.add('is-busy');
    if (els.metricStatus) els.metricStatus.textContent = 'Syncing';

    const rawSamples = [];
    let latestServer = null;

    try {
      // Fetch /api/v1/gstime first for full GSTimeAssure metadata
      try {
        const gRes = await fetch('/api/v1/gstime', { cache: 'no-store' });
        if (gRes.ok) {
          latestServer = normalizeServerSnapshot(await gRes.json());
        }
      } catch {
        // /api/v1/gstime may be unavailable in legacy mode
      }

      // 8-sample /tt burst for Marzullo intersection
      for (let i = 0; i < SAMPLE_COUNT; i++) {
        const t0 = Date.now();
        try {
          const res = await fetch('/tt', { cache: 'no-store' });
          const t3 = Date.now();
          if (res.ok) {
            const parsed = parseTTResponse(await res.text());
            if (parsed) {
              rawSamples.push({ t0, t1Str: parsed.t1Str, t2Str: parsed.t2Str, t3 });
            }
          }
        } catch {
          // Ignore single failed probe
        }
      }

      if (rawSamples.length > 0) {
        state.rawSamples = rawSamples;
        applyRawSamples(rawSamples);
        state.syncedAtPerf = performance.now();
        state.wallPerfDelta = Date.now() - performance.now();
      }

      if (latestServer) {
        state.server = latestServer;
      }

      const resolvedStatus = deriveVisualStatus(rawSamples.length > 0, state.server);
      applyStatusState(resolvedStatus);
      updateAssuranceMetrics(resolvedStatus);
      updateServerTelemetry();
      renderEnvelope();
      renderMarzulloPlot();
      updateCurlOrigin();
    } finally {
      state.syncing = false;
      if (els.resyncBtn) els.resyncBtn.classList.remove('is-busy');
    }
  }

  function deriveVisualStatus(hasSamples, server) {
    if (!hasSamples && !server) return 'DESYNC';
    const raw = server ? server.status : 'UNANCHORED';
    if (raw.includes('HOLD')) return 'HOLDOVER';
    if (raw.includes('DESYNC') || raw.includes('FAULT') || raw.includes('ERR')) return 'DESYNC';
    if (raw.includes('UNANCHOR')) return 'UNANCHORED';
    return 'SYNCED';
  }

  function applyStatusState(status) {
    const map = {
      SYNCED: 'synced',
      HOLDOVER: 'holdover',
      DESYNC: 'desync',
      UNANCHORED: 'unanchored'
    };
    els.html.setAttribute('data-state', map[status] || 'unanchored');
  }

  function getNowMs() {
    return Date.now() + state.offsetMs;
  }

  function getEstimatedUnixNs() {
    return BigInt(Math.round(getNowMs())) * NS_PER_MS_BIG;
  }

  function getEstimatedGstNs() {
    if (state.server && state.server.hasEstimate && state.server.estimateNs !== null) {
      const elapsedPerfNs = BigInt(Math.round((performance.now() - state.server.fetchedAtPerf) * NS_PER_MS));
      return state.server.estimateNs + elapsedPerfNs;
    }
    const unixNs = getEstimatedUnixNs();
    if (state.wasmReady && window.gstimeWasm && typeof window.gstimeWasm.unixToGstInstant === 'function') {
      try {
        const res = window.gstimeWasm.unixToGstInstant(unixNs.toString());
        const parsed = toBigIntOrNull(typeof res === 'object' ? (res.gstInstantNsStr || res.gstInstantNs || res.gstNsStr || res.gstNs) : res);
        if (parsed !== null) return parsed;
      } catch {
        // Fall through to TAI-UTC offset
      }
    }
    return unixNs + TAI_UTC_OFFSET_NS;
  }

  function getEndToEndBoundsNs() {
    const nowGstNs = getEstimatedGstNs();
    const hasServer = Boolean(state.server);
    const isUnanchored = hasServer && state.server.isInfiniteError;
    const serverErrMs = hasServer ? state.server.serverErrMs : 0;
    const watermark = hasServer && state.server.hasPastWatermark && state.server.watermarkNs !== null
      ? state.server.watermarkNs
      : null;

    if (isUnanchored) {
      return {
        anchored: false,
        earliest: null,
        estimate: state.server.hasEstimate ? nowGstNs : null,
        latest: null,
        watermark,
        serverErrMs: Infinity,
        clientErrMs: state.errorMs,
        totalErrMs: Infinity
      };
    }

    const totalErrMs = state.errorMs + serverErrMs;
    const clientErrNs = BigInt(Math.round(state.errorMs * NS_PER_MS));
    if (hasServer && state.server.hasInterval && state.server.earliestNs !== null && state.server.latestNs !== null) {
      const elapsedPerfNs = BigInt(Math.round((performance.now() - state.server.fetchedAtPerf) * NS_PER_MS));
      const earliest = state.server.earliestNs + elapsedPerfNs - clientErrNs;
      const latest = state.server.latestNs + elapsedPerfNs + clientErrNs;
      return {
        anchored: true,
        earliest,
        estimate: nowGstNs,
        latest,
        watermark: watermark !== null ? watermark : earliest,
        serverErrMs,
        clientErrMs: state.errorMs,
        totalErrMs
      };
    }

    const earliest = nowGstNs - clientErrNs;
    const latest = nowGstNs + clientErrNs;
    return {
      anchored: true,
      earliest,
      estimate: nowGstNs,
      latest,
      watermark: watermark !== null ? watermark : earliest,
      serverErrMs: 0,
      clientErrMs: state.errorMs,
      totalErrMs
    };
  }

  function formatSignedMs(ms) {
    const sign = ms >= 0 ? '+' : '';
    return `${sign}${ms.toFixed(2)} ms`;
  }

  function formatStatusLabel(status) {
    const labels = {
      SYNCING: 'Syncing',
      SYNCED: 'Synced',
      HOLDOVER: 'Holdover',
      DESYNC: 'Out of sync',
      UNANCHORED: 'Waiting for lock'
    };
    return labels[status] || status;
  }

  function updateAssuranceMetrics(status) {
    els.metricStatus.textContent = formatStatusLabel(status);
    els.metricOffset.textContent = formatSignedMs(state.offsetMs);
    const bounds = getEndToEndBoundsNs();
    if (!bounds.anchored) {
      els.metricUncertainty.textContent = 'Not locked';
      els.metricWidth.textContent = 'Not locked';
    } else {
      els.metricUncertainty.textContent = `±${bounds.totalErrMs.toFixed(2)} ms`;
      els.metricWidth.textContent = `${(bounds.totalErrMs * 2).toFixed(2)} ms`;
    }
  }

  function updateServerTelemetry() {
    const s = state.server;
    if (!s) {
      els.metaDomains.textContent = 'Direct /tt mode (summary endpoint off)';
      els.metaBudget.textContent = '--';
      els.metaLeap.textContent = 'GSTL1';
      els.metaConfig.textContent = '--';
      els.metaEpoch.textContent = '--';
      els.metaGens.textContent = '--';
      return;
    }

    if (Array.isArray(s.sources) && s.sources.length > 0) {
      let nts = 0;
      let ntp = 0;
      for (let i = 0; i < s.sources.length; i++) {
        if (Boolean(s.sources[i].nts)) nts++;
        else ntp++;
      }
      els.metaDomains.textContent = `${s.sources.length} sources (${nts} NTS, ${ntp} NTP)`;
    } else {
      els.metaDomains.textContent = 'Upstream time pool';
    }

    const elig = s.eligibleDomains !== null ? s.eligibleDomains : '--';
    const budget = s.faultBudget !== null ? `F = ${s.faultBudget}` : 'F = --';
    els.metaBudget.textContent = `${elig} active (${budget})`;
    els.metaLeap.textContent = String(s.leapHistoryId || 'GSTL1');
    els.metaConfig.textContent = String(s.configId || '--');
    els.metaEpoch.textContent = String(s.epochId || '--');
    els.metaGens.textContent = `${s.assuranceGen} / ${s.mappingGen}`;
  }
  /* ------------------------------------------------------------------------
     Transcendental Geometry: G2 Superellipse Corners & Optical Curves
     ------------------------------------------------------------------------ */
  let squircleObserver = null;

  function buildSuperellipseRectPathAt(x, y, w, h, r, n = 4.8, segs = 10) {
    if (w <= 0 || h <= 0) return '';
    const rr = Math.min(Math.max(0, r), w / 2, h / 2);
    if (rr < 0.5) {
      return `M${x.toFixed(2)} ${y.toFixed(2)}H${(x + w).toFixed(2)}V${(y + h).toFixed(2)}H${x.toFixed(2)}Z`;
    }
    const exp = 2 / n;
    const pts = [];
    const pushArc = (cx, cy, sx, sy, startA, endA) => {
      for (let i = 0; i <= segs; i++) {
        const t = startA + ((endA - startA) * i) / segs;
        const ct = Math.cos(t);
        const st = Math.sin(t);
        const px = cx + sx * rr * Math.pow(Math.abs(ct), exp);
        const py = cy + sy * rr * Math.pow(Math.abs(st), exp);
        pts.push(`${px.toFixed(2)} ${py.toFixed(2)}`);
      }
    };
    // Top-right, bottom-right, bottom-left, top-left quadrants
    pushArc(x + w - rr, y + rr, 1, -1, Math.PI / 2, 0);
    pushArc(x + w - rr, y + h - rr, 1, 1, 0, Math.PI / 2);
    pushArc(x + rr, y + h - rr, -1, 1, Math.PI / 2, 0);
    pushArc(x + rr, y + rr, -1, -1, 0, Math.PI / 2);
    return `M${pts[0]}L${pts.slice(1).join('L')}Z`;
  }

  function applySquircleClip(el) {
    if (window.CSS && CSS.supports && CSS.supports('corner-shape', 'superellipse(1.5)')) return;
    const w = el.offsetWidth;
    const h = el.offsetHeight;
    if (w < 2 || h < 2) return;
    const cs = window.getComputedStyle(el);
    const rawRadius = parseFloat(cs.borderTopLeftRadius) || 0;
    const isPill = rawRadius >= Math.min(w, h) / 2;
    const r = isPill ? Math.min(w, h) / 2 : Math.min(rawRadius, w / 2, h / 2);
    const d = buildSuperellipseRectPathAt(0, 0, w, h, r, 4.8, 10);
    if (d) el.style.clipPath = `path("${d}")`;
  }

  function observeSquircle(el) {
    if (!el || typeof window.ResizeObserver !== 'function') return;
    if (!squircleObserver) {
      squircleObserver = new window.ResizeObserver((entries) => {
        for (let i = 0; i < entries.length; i++) {
          applySquircleClip(entries[i].target);
        }
      });
    }
    squircleObserver.observe(el);
    applySquircleClip(el);
  }

  function initSquircleSurfaces() {
    if (window.CSS && CSS.supports && CSS.supports('corner-shape', 'superellipse(1.5)')) return;
    const targets = document.querySelectorAll('.clock-stage, .surface, .eval-pane');
    targets.forEach((el) => observeSquircle(el));
  }

  /* ------------------------------------------------------------------------
     SVG Visualizations: Certified Envelope & Marzullo Round Plot
     ------------------------------------------------------------------------ */
  function svgEl(tag, attrs, text) {
    const el = document.createElementNS('http://www.w3.org/2000/svg', tag);
    if (attrs) {
      for (const [k, v] of Object.entries(attrs)) {
        el.setAttribute(k, String(v));
      }
    }
    if (text !== undefined) el.textContent = text;
    return el;
  }

  function renderEnvelope() {
    if (!els.envelopeSvg) return;
    const b = getEndToEndBoundsNs();
    if (b.anchored) {
      els.envEarliest.textContent = b.earliest.toString();
      els.envEstimate.textContent = b.estimate.toString();
      els.envLatest.textContent = b.latest.toString();
    } else {
      els.envEarliest.textContent = 'Not locked';
      els.envEstimate.textContent = b.estimate !== null ? b.estimate.toString() : 'Not locked';
      els.envLatest.textContent = 'Not locked';
    }
    els.envWatermark.textContent = b.watermark !== null ? b.watermark.toString() : 'Not available';

    if (els.legendClientErr) {
      els.legendClientErr.textContent = `±${b.clientErrMs.toFixed(2)} ms`;
    }
    if (els.legendServerErr) {
      els.legendServerErr.textContent = b.anchored ? `±${b.serverErrMs.toFixed(2)} ms` : 'Not locked';
    }

    const svg = els.envelopeSvg;
    svg.replaceChildren();

    const wrapW = svg.parentElement ? svg.parentElement.clientWidth : 880;
    const compact = wrapW > 0 && wrapW < 520;
    const vbW = compact ? 420 : 880;
    const vbH = compact ? 172 : 180;
    svg.setAttribute('viewBox', `0 0 ${vbW} ${vbH}`);

    const isDark = els.html.getAttribute('data-theme') === 'dark';
    const ink = 'var(--ink-primary)';
    const muted = 'var(--ink-secondary)';
    const track = 'var(--border-hairline)';
    const padX = compact ? 20 : 56;
    const width = vbW - padX * 2;
    const midX = padX + width / 2;

    if (!b.anchored) {
      svg.appendChild(svgEl('line', { x1: padX, y1: 102, x2: vbW - padX, y2: 102, stroke: track, 'stroke-width': 2, 'stroke-dasharray': '6 4' }));
      svg.appendChild(svgEl('text', {
        x: midX, y: 88, fill: 'var(--svg-red)', 'font-size': compact ? 12 : 13, 'font-weight': 500, 'text-anchor': 'middle'
      }, compact ? 'Waiting for upstream time lock' : 'Waiting for enough upstream time sources to lock on'));
      return;
    }

    const maxSpanMs = Math.max(b.totalErrMs * 1.65, 0.25);
    const xOf = (deltaMs) => midX + (deltaMs / maxSpanMs) * (width / 2);

    // Super-Gaussian optical intensity profile I(t) = exp(-0.5 * |(t - mu) / sigma|^2.4)
    const defs = svgEl('defs');
    const gaussGrad = svgEl('linearGradient', { id: 'env-gauss-fill', x1: '0', y1: '0', x2: '0', y2: '1' });
    gaussGrad.appendChild(svgEl('stop', { offset: '0%', 'stop-color': isDark ? '#98A0FF' : '#8F96FF', 'stop-opacity': isDark ? '0.34' : '0.26' }));
    gaussGrad.appendChild(svgEl('stop', { offset: '60%', 'stop-color': isDark ? '#6DA6FF' : '#C7D4FF', 'stop-opacity': isDark ? '0.16' : '0.14' }));
    gaussGrad.appendChild(svgEl('stop', { offset: '100%', 'stop-color': isDark ? '#6DA6FF' : '#F8C8EB', 'stop-opacity': '0' }));
    defs.appendChild(gaussGrad);
    svg.appendChild(defs);

    const baseY = 112;
    const peakH = compact ? 58 : 66;
    const sigma = Math.max(b.totalErrMs * 0.56, 0.08);
    const gaussPts = [];
    const gaussSteps = 72;
    for (let i = 0; i <= gaussSteps; i++) {
      const u = i / gaussSteps;
      const deltaMs = -maxSpanMs + u * (maxSpanMs * 2);
      const intensity = Math.exp(-0.5 * Math.pow(Math.abs(deltaMs / sigma), 2.4));
      const gx = xOf(deltaMs);
      const gy = baseY - peakH * intensity;
      gaussPts.push(`${gx.toFixed(2)} ${gy.toFixed(2)}`);
    }
    const gaussStrokeD = `M${gaussPts[0]}L${gaussPts.slice(1).join('L')}`;
    const gaussFillD = `${gaussStrokeD}L${(padX + width).toFixed(2)} ${baseY}L${padX.toFixed(2)} ${baseY}Z`;
    svg.appendChild(svgEl('path', { d: gaussFillD, fill: 'url(#env-gauss-fill)' }));
    svg.appendChild(svgEl('path', {
      d: gaussStrokeD,
      fill: 'none',
      stroke: isDark ? 'rgba(152, 160, 255, 0.72)' : 'rgba(123, 108, 255, 0.56)',
      'stroke-width': 1.75,
      'stroke-linecap': 'round'
    }));

    // Axis baseline
    svg.appendChild(svgEl('line', { x1: padX, y1: baseY, x2: padX + width, y2: baseY, stroke: track, 'stroke-width': 2 }));

    // Client + Server combined end-to-end envelope (G2 superellipse-capped bar)
    const totalLeft = xOf(-b.totalErrMs);
    const totalRight = xOf(b.totalErrMs);
    const totalW = Math.max(8, totalRight - totalLeft);
    svg.appendChild(svgEl('path', {
      d: buildSuperellipseRectPathAt(totalLeft, 78, totalW, 30, 15, 4.8, 10),
      fill: 'rgba(56, 212, 255, 0.20)',
      stroke: '#38D4FF',
      'stroke-width': 1.5
    }));

    // Inner server assurance envelope (G2 superellipse-capped bar)
    const srvHalf = Math.min(b.serverErrMs, b.totalErrMs);
    const srvLeft = xOf(-srvHalf);
    const srvRight = xOf(srvHalf);
    const srvW = Math.max(6, srvRight - srvLeft);
    svg.appendChild(svgEl('path', {
      d: buildSuperellipseRectPathAt(srvLeft, 84, srvW, 18, 9, 4.8, 10),
      fill: 'rgba(143, 150, 255, 0.36)',
      stroke: '#8F96FF',
      'stroke-width': 1.5
    }));

    // Past watermark marker
    if (b.watermark !== null && b.estimate !== null) {
      const wmDeltaMs = Math.max(-maxSpanMs * 0.96, Math.min(0, Number(b.watermark - b.estimate) / NS_PER_MS));
      const wmX = xOf(wmDeltaMs);
      const wmLabelX = Math.max(padX + (compact ? 46 : 48), Math.min(vbW - padX - 48, wmX));
      svg.appendChild(svgEl('line', {
        x1: wmX, y1: 48, x2: wmX, y2: 128,
        stroke: 'var(--svg-violet)', 'stroke-width': 2, 'stroke-dasharray': '4 3'
      }));
      svg.appendChild(svgEl('text', {
        x: wmLabelX, y: 36, fill: 'var(--svg-violet)', 'font-size': compact ? 11 : 12, 'font-weight': 500, 'text-anchor': 'middle'
      }, 'Safe past mark'));
    }

    // Estimate center marker
    svg.appendChild(svgEl('line', {
      x1: midX, y1: 66, x2: midX, y2: 126,
      stroke: 'var(--svg-blue)', 'stroke-width': 2.5
    }));
    svg.appendChild(svgEl('circle', {
      cx: midX, cy: 93, r: 5.5, fill: 'var(--svg-blue)'
    }));

    // Leader ticks + non-colliding boundary labels
    const fontSize = compact ? 11 : 12;
    svg.appendChild(svgEl('line', { x1: totalLeft, y1: 112, x2: totalLeft, y2: 130, stroke: muted, 'stroke-width': 1 }));
    svg.appendChild(svgEl('text', {
      x: compact ? padX : totalLeft - 6,
      y: 148,
      fill: muted,
      'font-size': fontSize,
      'text-anchor': compact ? 'start' : 'end'
    }, compact ? `-${b.totalErrMs.toFixed(2)} ms` : `Earliest (-${b.totalErrMs.toFixed(2)} ms)`));

    svg.appendChild(svgEl('text', {
      x: midX, y: 148, fill: ink, 'font-size': fontSize, 'font-weight': 500, 'text-anchor': 'middle'
    }, compact ? 'Now' : 'Current time'));

    svg.appendChild(svgEl('line', { x1: totalRight, y1: 112, x2: totalRight, y2: 130, stroke: muted, 'stroke-width': 1 }));
    svg.appendChild(svgEl('text', {
      x: compact ? vbW - padX : totalRight + 6,
      y: 148,
      fill: muted,
      'font-size': fontSize,
      'text-anchor': compact ? 'end' : 'start'
    }, compact ? `+${b.totalErrMs.toFixed(2)} ms` : `Latest (+${b.totalErrMs.toFixed(2)} ms)`));
  }

  function renderMarzulloPlot() {
    if (!els.marzulloSvg) return;
    const svg = els.marzulloSvg;
    svg.replaceChildren();

    const wrapW = svg.parentElement ? svg.parentElement.clientWidth : 640;
    const compact = wrapW > 0 && wrapW < 460;
    const vbW = compact ? 360 : 640;
    const vbH = 240;
    svg.setAttribute('viewBox', `0 0 ${vbW} ${vbH}`);

    const muted = 'var(--ink-secondary)';
    const track = 'var(--border-hairline)';

    const samples = state.samples;
    if (!samples.length) {
      svg.appendChild(svgEl('text', {
        x: vbW / 2, y: 120, fill: muted, 'font-size': compact ? 12 : 13, 'text-anchor': 'middle'
      }, 'Collecting sync samples...'));
      els.marzulloSummary.textContent = '0 samples';
      return;
    }

    const inliers = state.inlierMask.filter(Boolean).length;
    els.marzulloSummary.textContent = `${inliers} of ${samples.length} kept · avg ping ${state.rttMs.toFixed(1)} ms`;

    let minVal = Infinity;
    let maxVal = -Infinity;
    for (let i = 0; i < samples.length; i++) {
      minVal = Math.min(minVal, samples[i].low);
      maxVal = Math.max(maxVal, samples[i].high);
    }
    const span = Math.max(maxVal - minVal, 2);
    const domMin = minVal - span * 0.12;
    const domMax = maxVal + span * 0.12;

    const padL = compact ? 32 : 44;
    const padR = compact ? 14 : 24;
    const plotW = vbW - padL - padR;
    const xOf = (v) => padL + ((v - domMin) / (domMax - domMin)) * plotW;

    // Converged confidence band
    const bandL = xOf(state.offsetMs - state.errorMs);
    const bandR = xOf(state.offsetMs + state.errorMs);
    svg.appendChild(svgEl('rect', {
      x: bandL,
      y: 22,
      width: Math.max(3, bandR - bandL),
      height: 186,
      rx: 6,
      fill: 'rgba(26, 115, 232, 0.14)'
    }));

    // Converged center line & top label
    const cx = xOf(state.offsetMs);
    svg.appendChild(svgEl('line', {
      x1: cx, y1: 22, x2: cx, y2: 208,
      stroke: 'var(--svg-blue)', 'stroke-width': 1.5, 'stroke-dasharray': '4 3'
    }));
    const labelX = Math.max(padL + 38, Math.min(vbW - padR - 38, cx));
    svg.appendChild(svgEl('text', {
      x: labelX, y: 12, fill: 'var(--svg-blue)', 'font-size': 11, 'font-weight': 500, 'text-anchor': 'middle', 'font-family': 'IBM Plex Mono, monospace'
    }, `${state.offsetMs.toFixed(2)} ms`));

    // Plot each sample interval
    const rowStep = 176 / Math.max(samples.length, 1);
    for (let i = 0; i < samples.length; i++) {
      const s = samples[i];
      const y = 30 + i * rowStep + rowStep / 2;
      const ok = state.inlierMask[i] !== false;
      const color = ok ? 'var(--svg-emerald)' : 'var(--svg-red)';

      svg.appendChild(svgEl('text', {
        x: compact ? 6 : 12, y: y + 4, fill: muted, 'font-size': 11, 'font-family': 'IBM Plex Mono, monospace'
      }, `#${i + 1}`));

      const x1 = xOf(s.low);
      const x2 = xOf(s.high);
      svg.appendChild(svgEl('line', {
        x1, y1: y, x2, y2: y,
        stroke: color, 'stroke-width': ok ? 2.5 : 1.75, 'stroke-linecap': 'round', opacity: ok ? 0.95 : 0.65
      }));
      svg.appendChild(svgEl('circle', {
        cx: xOf(s.offset), cy: y, r: ok ? 3.5 : 2.8, fill: color
      }));
    }

    // Bottom axis
    svg.appendChild(svgEl('line', { x1: padL, y1: 210, x2: vbW - padR, y2: 210, stroke: track, 'stroke-width': 1 }));
    svg.appendChild(svgEl('text', { x: padL, y: 228, fill: muted, 'font-size': 11, 'font-family': 'IBM Plex Mono, monospace' }, `${domMin.toFixed(1)} ms`));
    svg.appendChild(svgEl('text', { x: vbW - padR, y: 228, fill: muted, 'font-size': 11, 'text-anchor': 'end', 'font-family': 'IBM Plex Mono, monospace' }, `${domMax.toFixed(1)} ms`));
  }

  /* ------------------------------------------------------------------------
     Interactive Causality Evaluator (Server + Client Go WASM)
     ------------------------------------------------------------------------ */
  let assureSeq = 0;
  let assureAbortController = null;

  function decisionTone(decision) {
    const d = String(decision || '').trim().toLowerCase();
    if (d === 'certainyes' || d === 'certain_yes' || d === 'yes' || d === 'true' || d.startsWith('yes ')) return 'yes';
    if (d === 'certainno' || d === 'certain_no' || d === 'no' || d === 'false' || d.startsWith('no ')) return 'no';
    return 'unknown';
  }

  function formatDecisionLabel(decision) {
    const tone = decisionTone(decision);
    if (tone === 'yes') return 'Yes (certain)';
    if (tone === 'no') return 'No (certain)';
    return 'Too close to call';
  }

  function evalLocalCausality(predicate, targetNs, bounds) {
    if (!bounds.anchored) {
      return { decision: 'Unknown', engine: state.wasmReady ? 'WebAssembly' : 'JavaScript' };
    }

    if (state.wasmReady && window.gstimeWasm && typeof window.gstimeWasm.evaluateAssure === 'function') {
      try {
        // EvaluateAssure expects POSIX Unix nanoseconds for clientNowNsStr and converts via leap history in fallback mode.
        const clientNowNsStr = (BigInt(Math.round(Date.now())) * NS_PER_MS_BIG).toString();
        const offsetNsStr = String(Math.round(state.offsetMs * NS_PER_MS));
        const errorNsStr = String(Math.round(state.errorMs * NS_PER_MS));
        const hasSrv = Boolean(state.server && state.server.hasInterval && !state.server.isInfiniteError && state.server.earliestNs !== null && state.server.latestNs !== null);
        const elapsedPerfNs = hasSrv ? BigInt(Math.round((performance.now() - state.server.fetchedAtPerf) * NS_PER_MS)) : 0n;
        const serverEarliestNsStr = hasSrv ? (state.server.earliestNs + elapsedPerfNs).toString() : '';
        const serverLatestNsStr = hasSrv ? (state.server.latestNs + elapsedPerfNs).toString() : '';

        const res = window.gstimeWasm.evaluateAssure(
          clientNowNsStr,
          offsetNsStr,
          errorNsStr,
          serverEarliestNsStr,
          serverLatestNsStr,
          targetNs.toString()
        );
        const obj = typeof res === 'string' ? JSON.parse(res) : res;
        if (obj && obj.ok === true) {
          const decision = predicate === 'after' ? obj.afterDecision : obj.beforeDecision;
          if (decision) {
            return {
              decision,
              engine: 'WebAssembly'
            };
          }
        }
      } catch {
        // Fall through to pure BigInt check
      }
    }

    // Strict GSTimeAssure tri-state interval semantics:
    // After(target): CertainYes iff earliest > target; CertainNo iff latest <= target; else Unknown
    // Before(target): CertainYes iff latest < target; CertainNo iff earliest >= target; else Unknown
    let decision = 'Unknown';
    if (predicate === 'after') {
      if (bounds.earliest > targetNs) decision = 'CertainYes';
      else if (bounds.latest <= targetNs) decision = 'CertainNo';
    } else {
      if (bounds.latest < targetNs) decision = 'CertainYes';
      else if (bounds.earliest >= targetNs) decision = 'CertainNo';
    }
    return { decision, engine: 'JavaScript' };
  }

  function igniteEvalPanes() {
    const panes = document.querySelectorAll('.eval-pane');
    panes.forEach((pane) => {
      pane.classList.remove('is-ignited');
      void pane.offsetWidth;
      pane.classList.add('is-ignited');
    });
  }

  async function evaluateCausality() {
    const raw = (els.assureInput.value || '').trim();
    const targetNs = toBigIntOrNull(raw);
    if (targetNs === null) {
      showToast('Please enter a whole number timestamp in nanoseconds');
      return;
    }

    const seq = ++assureSeq;
    if (assureAbortController) {
      assureAbortController.abort();
    }
    const controller = typeof AbortController === 'function' ? new AbortController() : null;
    assureAbortController = controller;

    const pred = state.predicate;
    const bounds = getEndToEndBoundsNs();

    // 1. Local browser evaluation
    const localRes = evalLocalCausality(pred, targetNs, bounds);
    const localLabel = formatDecisionLabel(localRes.decision);
    els.wasmDecision.textContent = localLabel;
    els.wasmDecision.setAttribute('data-decision', decisionTone(localLabel));
    els.wasmBounds.textContent = bounds.anchored
      ? `${localRes.engine} window: [${bounds.earliest.toString()}, ${bounds.latest.toString()}]`
      : `${localRes.engine} · Not locked`;

    // 2. Server /api/v1/assure/{after|before}
    els.serverDecision.textContent = 'Checking...';
    els.serverDecision.setAttribute('data-decision', 'idle');
    try {
      const url = `/api/v1/assure/${pred}?ts=${encodeURIComponent(targetNs.toString())}`;
      const res = await fetch(url, {
        cache: 'no-store',
        signal: controller ? controller.signal : undefined
      });
      if (seq !== assureSeq) return;
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      if (seq !== assureSeq) return;
      const rawDecision = data.decision || 'Unknown';
      const label = formatDecisionLabel(rawDecision);
      const boundsText = data.hasInterval && data.intervalEarliestNs && data.intervalLatestNs
        ? `[${data.intervalEarliestNs}, ${data.intervalLatestNs}]`
        : 'Not locked';
      els.serverDecision.textContent = label;
      els.serverDecision.setAttribute('data-decision', decisionTone(label));
      els.serverBounds.textContent = `Server window: ${boundsText}`;
    } catch (err) {
      if (seq !== assureSeq || (err && err.name === 'AbortError')) return;
      els.serverDecision.textContent = 'Unavailable';
      els.serverDecision.setAttribute('data-decision', 'unknown');
      els.serverBounds.textContent = `Could not reach /api/v1/assure/${pred} (${err.message})`;
    } finally {
      if (assureAbortController === controller) {
        assureAbortController = null;
      }
      if (seq === assureSeq) {
        igniteEvalPanes();
      }
    }
  }

  /* ------------------------------------------------------------------------
     Live Clock & World Clock Rendering
     ------------------------------------------------------------------------ */
  function buildWorldGrid() {
    if (!els.worldGrid) return;
    const frag = document.createDocumentFragment();
    for (let i = 0; i < WORLD_ZONES.length; i++) {
      const z = WORLD_ZONES[i];
      const wrap = document.createElement('div');
      wrap.className = 'world-tile-wrap';
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'world-tile';
      btn.dataset.zone = z.zone;
      btn.dataset.city = z.city;
      btn.innerHTML = `
        <div class="world-tile-top">
          <span class="world-city">${z.city}</span>
          <span class="world-offset tabular" data-role="offset">--</span>
        </div>
        <div class="world-time tabular" data-role="time">--:--:--</div>
        <div class="world-date" data-role="date">--</div>
      `;
      btn.addEventListener('click', () => {
        const ts = formatRFC3339InZone(new Date(getNowMs()), z.zone);
        copyText(ts, `${z.city} RFC 3339`);
      });
      wrap.appendChild(btn);
      frag.appendChild(wrap);
    }
    els.worldGrid.replaceChildren(frag);
  }

  function getDateTimeFormatter(locale, opts) {
    const key = `${locale}|${JSON.stringify(opts)}`;
    let dtf = dtfCache.get(key);
    if (!dtf) {
      dtf = new Intl.DateTimeFormat(locale, opts);
      dtfCache.set(key, dtf);
    }
    return dtf;
  }

  function formatRFC3339InZone(date, zone) {
    if (zone === 'UTC') return date.toISOString();
    const parts = getDateTimeFormatter('en-CA', {
      timeZone: zone,
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hourCycle: 'h23',
      timeZoneName: 'longOffset'
    }).formatToParts(date);

    const map = {};
    for (let i = 0; i < parts.length; i++) map[parts[i].type] = parts[i].value;
    const ms = String(date.getMilliseconds()).padStart(3, '0');
    const rawOff = (map.timeZoneName || 'GMT').replace('GMT', '');
    const off = rawOff || 'Z';
    return `${map.year}-${map.month}-${map.day}T${map.hour}:${map.minute}:${map.second}.${ms}${off}`;
  }

  function getZoneParts(date, zone, hour12) {
    const opts = {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hour12,
      weekday: 'short',
      month: 'short',
      day: 'numeric',
      year: 'numeric',
      timeZoneName: 'shortOffset'
    };
    if (zone !== 'local') opts.timeZone = zone;
    const parts = getDateTimeFormatter('en-US', opts).formatToParts(date);
    const map = {};
    for (let i = 0; i < parts.length; i++) map[parts[i].type] = parts[i].value;
    return map;
  }

  function paintClock(nowPerf) {
    // Detect wall-clock jumps (sleep/wake or manual OS clock change)
    const currentDelta = Date.now() - nowPerf;
    if (Math.abs(currentDelta - state.wallPerfDelta) > CLOCK_JUMP_THRESHOLD_MS) {
      state.wallPerfDelta = currentDelta;
      runSyncBurst();
    }

    const nowMs = getNowMs();
    const date = new Date(nowMs);
    const msStr = '.' + String(date.getMilliseconds()).padStart(3, '0');
    const p = getZoneParts(date, state.tz, state.hour12);

    els.clockHms.textContent = `${p.hour}:${p.minute}:${p.second}`;
    els.clockMs.textContent = msStr;
    if (state.hour12 && p.dayPeriod) {
      els.clockAmpm.textContent = p.dayPeriod.toUpperCase();
      els.clockAmpm.hidden = false;
    } else {
      els.clockAmpm.hidden = true;
    }
    els.clockDate.textContent = `${p.weekday}, ${p.month} ${p.day}, ${p.year} · ${p.timeZoneName || ''}`.trim();

    // Update world clocks at ~10fps
    if (nowPerf - state.lastWorldPaint >= 100) {
      state.lastWorldPaint = nowPerf;
      const tiles = els.worldGrid.querySelectorAll('.world-tile');
      for (let i = 0; i < tiles.length; i++) {
        const tile = tiles[i];
        const zp = getZoneParts(date, tile.dataset.zone, state.hour12);
        const suffix = state.hour12 && zp.dayPeriod ? ` ${zp.dayPeriod.toUpperCase()}` : '';
        tile.querySelector('[data-role="time"]').textContent = `${zp.hour}:${zp.minute}:${zp.second}${suffix}`;
        tile.querySelector('[data-role="offset"]').textContent = (zp.timeZoneName || 'UTC').replace('GMT', 'UTC');
        tile.querySelector('[data-role="date"]').textContent = `${zp.weekday}, ${zp.month} ${zp.day}`;
      }

      if (state.syncedAtPerf > 0 && els.telemetrySyncAge) {
        const ageSec = Math.max(0, Math.floor((nowPerf - state.syncedAtPerf) / 1000));
        els.telemetrySyncAge.textContent = `Synced ${ageSec}s ago`;
      }
    }

    // Update envelope numeric readouts every 500ms
    if (nowPerf - state.lastEnvelopePaint >= 500) {
      state.lastEnvelopePaint = nowPerf;
      const b = getEndToEndBoundsNs();
      if (b.anchored) {
        els.envEarliest.textContent = b.earliest.toString();
        els.envEstimate.textContent = b.estimate.toString();
        els.envLatest.textContent = b.latest.toString();
      } else {
        els.envEarliest.textContent = 'Not locked';
        els.envEstimate.textContent = b.estimate !== null ? b.estimate.toString() : 'Not locked';
        els.envLatest.textContent = 'Not locked';
      }
      els.envWatermark.textContent = b.watermark !== null ? b.watermark.toString() : 'Not available';
    }

    window.requestAnimationFrame(paintClock);
  }

  /* ------------------------------------------------------------------------
     Event Bindings & Bootstrap
     ------------------------------------------------------------------------ */
  function bindEvents() {
    els.themeToggle.addEventListener('click', toggleTheme);
    els.resyncBtn.addEventListener('click', () => runSyncBurst());

    els.tzSelect.addEventListener('change', (e) => {
      state.tz = e.target.value;
    });

    // 24h / 12h toggle
    document.querySelectorAll('[data-format]').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.hour12 = btn.dataset.format === '12';
        document.querySelectorAll('[data-format]').forEach((b) => {
          const active = b === btn;
          b.classList.toggle('is-active', active);
          b.setAttribute('aria-pressed', String(active));
        });
      });
    });

    // Quick copy buttons in clock stage
    document.querySelectorAll('[data-copy]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const mode = btn.dataset.copy;
        const nowDate = new Date(getNowMs());
        if (mode === 'iso') {
          copyText(nowDate.toISOString(), 'ISO-8601');
        } else if (mode === 'unixns') {
          copyText(getEstimatedUnixNs().toString(), 'Unix ns');
        } else if (mode === 'gst') {
          copyText(getEstimatedGstNs().toString(), 'GST timestamp');
        }
      });
    });

    // Causality predicate toggle
    document.querySelectorAll('[data-predicate]').forEach((btn) => {
      btn.addEventListener('click', () => {
        state.predicate = btn.dataset.predicate;
        document.querySelectorAll('[data-predicate]').forEach((b) => {
          const active = b === btn;
          b.classList.toggle('is-active', active);
          b.setAttribute('aria-pressed', String(active));
        });
        if (els.serverDecision && els.serverDecision.getAttribute('data-decision') === 'idle' && els.serverBounds) {
          els.serverBounds.textContent = `Pick a preset or enter a timestamp to check with /api/v1/assure/${state.predicate}`;
        }
        if (els.assureInput.value.trim()) evaluateCausality();
      });
    });

    // Causality presets
    document.querySelectorAll('[data-preset]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const deltaMs = Number(btn.dataset.preset) || 0;
        const target = getEstimatedGstNs() + BigInt(deltaMs) * NS_PER_MS_BIG;
        els.assureInput.value = target.toString();
        evaluateCausality();
      });
    });

    els.assureEvalBtn.addEventListener('click', evaluateCausality);
    els.assureInput.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') evaluateCausality();
    });

    // Copy curl snippets
    document.querySelectorAll('.copy-code-btn').forEach((btn) => {
      btn.addEventListener('click', () => {
        const code = $(btn.dataset.target);
        if (code) copyText(code.textContent.trim(), 'command');
      });
    });

    document.addEventListener('visibilitychange', () => {
      if (!document.hidden && performance.now() - state.syncedAtPerf > RESYNC_INTERVAL_MS) {
        runSyncBurst();
      }
    });

    let resizeTimer = null;
    window.addEventListener('resize', () => {
      if (resizeTimer) window.clearTimeout(resizeTimer);
      resizeTimer = window.setTimeout(() => {
        renderEnvelope();
        renderMarzulloPlot();
      }, 120);
    });
  }

  async function boot() {
    initElements();
    initTheme();
    buildWorldGrid();
    initSquircleSurfaces();
    bindEvents();
    updateCurlOrigin();

    // Start live clock render immediately
    window.requestAnimationFrame(paintClock);

    // Load & verify Go WASM in parallel with initial /tt sync
    const wasmPromise = loadAndVerifyWasm().then((ready) => {
      if (ready && state.rawSamples.length > 0 && !state.syncing) {
        applyRawSamples(state.rawSamples);
        const resolvedStatus = deriveVisualStatus(true, state.server);
        updateAssuranceMetrics(resolvedStatus);
        renderEnvelope();
        renderMarzulloPlot();
      }
    });
    await Promise.all([wasmPromise, runSyncBurst()]);

    // Seed causality input with "Now" for immediate utility
    if (els.assureInput && !els.assureInput.value) {
      els.assureInput.value = getEstimatedGstNs().toString();
    }

    // Periodic automatic resync
    window.setInterval(() => {
      if (!document.hidden) runSyncBurst();
    }, RESYNC_INTERVAL_MS);
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', boot);
  } else {
    boot();
  }
})();
