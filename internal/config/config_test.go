package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultConfig(t *testing.T) {
	cfg := Default()

	if cfg.ListenAddr != ":8080" {
		t.Fatalf("ListenAddr = %q, want :8080", cfg.ListenAddr)
	}
	if cfg.PollInterval != 64*time.Second {
		t.Fatalf("PollInterval = %v, want 64s", cfg.PollInterval)
	}
	if cfg.QueryTimeout != 5*time.Second {
		t.Fatalf("QueryTimeout = %v, want 5s", cfg.QueryTimeout)
	}
	if len(cfg.GSTime.Sources) != 4 {
		t.Fatalf("len(Sources) = %d, want 4", len(cfg.GSTime.Sources))
	}

	wantSources := []struct {
		domain   string
		endpoint string
		nts      bool
	}{
		{"apple", "time.apple.com:123", false},
		{"meta", "time.meta.com:123", false},
		{"cloudflare", "time.cloudflare.com:4460", true},
		{"google", "time.google.com:123", false},
	}
	for i, w := range wantSources {
		got := cfg.GSTime.Sources[i]
		if got.FaultDomainID != w.domain || got.Endpoint != w.endpoint || got.NTS != w.nts {
			t.Errorf("source[%d] = %+v, want domain=%s endpoint=%s nts=%v", i, got, w.domain, w.endpoint, w.nts)
		}
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	id1, err := cfg.ConfigID()
	if err != nil {
		t.Fatalf("ConfigID() error = %v", err)
	}
	if id1 == ([32]byte{}) {
		t.Fatalf("ConfigID() returned zero hash")
	}
	id2, err := cfg.ConfigID()
	if err != nil {
		t.Fatalf("second ConfigID() error = %v", err)
	}
	if id1 != id2 {
		t.Fatalf("ConfigID() not deterministic: %x != %x", id1, id2)
	}
}

func TestLoadFromEnvAndFlags(t *testing.T) {
	t.Run("PORT env normalized", func(t *testing.T) {
		env := map[string]string{"PORT": "9090"}
		cfg, err := LoadFromEnv(func(k string) string { return env[k] }, nil)
		if err != nil {
			t.Fatalf("LoadFromEnv error = %v", err)
		}
		if cfg.ListenAddr != ":9090" {
			t.Fatalf("ListenAddr = %q, want :9090", cfg.ListenAddr)
		}
	})

	t.Run("ADDR overrides PORT", func(t *testing.T) {
		env := map[string]string{
			"PORT":                     "9090",
			"ADDR":                     "127.0.0.1:8181",
			"TIMESERVER_POLL_INTERVAL": "30s",
			"TIMESERVER_QUERY_TIMEOUT": "3s",
			"TIMESERVER_LEAPS_FILE":    "/tmp/leaps.gstl1",
			"TIMESERVER_STATIC_DIR":    "/tmp/dist",
		}
		cfg, err := LoadFromEnv(func(k string) string { return env[k] }, nil)
		if err != nil {
			t.Fatalf("LoadFromEnv error = %v", err)
		}
		if cfg.ListenAddr != "127.0.0.1:8181" {
			t.Fatalf("ListenAddr = %q, want 127.0.0.1:8181", cfg.ListenAddr)
		}
		if cfg.PollInterval != 30*time.Second {
			t.Fatalf("PollInterval = %v, want 30s", cfg.PollInterval)
		}
		if cfg.QueryTimeout != 3*time.Second {
			t.Fatalf("QueryTimeout = %v, want 3s", cfg.QueryTimeout)
		}
		if cfg.LeapsFile != "/tmp/leaps.gstl1" {
			t.Fatalf("LeapsFile = %q, want /tmp/leaps.gstl1", cfg.LeapsFile)
		}
		if cfg.StaticDir != "/tmp/dist" {
			t.Fatalf("StaticDir = %q, want /tmp/dist", cfg.StaticDir)
		}
	})

	t.Run("flag overrides env", func(t *testing.T) {
		env := map[string]string{"ADDR": "127.0.0.1:8181"}
		cfg, err := LoadFromEnv(func(k string) string { return env[k] }, []string{
			"-addr", ":7070",
			"-poll-interval", "15s",
			"-query-timeout", "2s",
		})
		if err != nil {
			t.Fatalf("LoadFromEnv error = %v", err)
		}
		if cfg.ListenAddr != ":7070" {
			t.Fatalf("ListenAddr = %q, want :7070", cfg.ListenAddr)
		}
		if cfg.PollInterval != 15*time.Second {
			t.Fatalf("PollInterval = %v, want 15s", cfg.PollInterval)
		}
		if cfg.QueryTimeout != 2*time.Second {
			t.Fatalf("QueryTimeout = %v, want 2s", cfg.QueryTimeout)
		}
	})

	t.Run("config file loads gstime config", func(t *testing.T) {
		def := Default()
		raw, err := json.Marshal(def.GSTime)
		if err != nil {
			t.Fatalf("Marshal error = %v", err)
		}
		path := filepath.Join(t.TempDir(), "gstime.json")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatalf("WriteFile error = %v", err)
		}

		env := map[string]string{"TIMESERVER_CONFIG_FILE": path}
		cfg, err := LoadFromEnv(func(k string) string { return env[k] }, nil)
		if err != nil {
			t.Fatalf("LoadFromEnv error = %v", err)
		}
		wantID, _ := def.ConfigID()
		gotID, _ := cfg.ConfigID()
		if gotID != wantID {
			t.Fatalf("ConfigID mismatch: got %x, want %x", gotID, wantID)
		}
	})

	t.Run("partial config file preserves defaults", func(t *testing.T) {
		def := Default()
		partial := map[string]any{
			"sources": []map[string]any{
				{
					"faultDomainId": "custom-1",
					"endpoint":      "time.cloudflare.com:4460",
					"nts":           true,
				},
			},
		}
		raw, err := json.Marshal(partial)
		if err != nil {
			t.Fatalf("Marshal error = %v", err)
		}
		path := filepath.Join(t.TempDir(), "partial.json")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatalf("WriteFile error = %v", err)
		}

		env := map[string]string{"TIMESERVER_CONFIG_FILE": path}
		cfg, err := LoadFromEnv(func(k string) string { return env[k] }, nil)
		if err != nil {
			t.Fatalf("LoadFromEnv error = %v", err)
		}
		if len(cfg.GSTime.Sources) != 1 || cfg.GSTime.Sources[0].FaultDomainID != "custom-1" {
			t.Fatalf("unexpected sources: %+v", cfg.GSTime.Sources)
		}
		if cfg.GSTime.Assurance.MaxWidthNs != def.GSTime.Assurance.MaxWidthNs {
			t.Fatalf("MaxWidthNs = %d, want default %d", cfg.GSTime.Assurance.MaxWidthNs, def.GSTime.Assurance.MaxWidthNs)
		}
	})

	t.Run("invalid values fail validation", func(t *testing.T) {
		if _, err := LoadFromEnv(func(string) string { return "" }, []string{"-poll-interval", "0s"}); err == nil {
			t.Fatalf("expected error for zero poll interval")
		}
		if _, err := LoadFromEnv(func(string) string { return "" }, []string{"-query-timeout", "-1s"}); err == nil {
			t.Fatalf("expected error for negative query timeout")
		}
	})
}
