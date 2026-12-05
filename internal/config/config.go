package config

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	gstimecfg "gosuda.org/gstime/config"
)

const (
	DefaultListenAddr   = ":8080"
	DefaultPollInterval = 64 * time.Second
	DefaultQueryTimeout = 5 * time.Second
)

// ServerConfig holds the runtime configuration for timeserver, wrapping
// gosuda.org/gstime/config.Config.
type ServerConfig struct {
	GSTime       gstimecfg.Config `json:"gstime"`
	ListenAddr   string           `json:"listenAddr"`
	PollInterval time.Duration    `json:"pollInterval"`
	QueryTimeout time.Duration    `json:"queryTimeout"`
	LeapsFile    string           `json:"leapsFile,omitempty"`
	ConfigFile   string           `json:"configFile,omitempty"`
	StaticDir    string           `json:"staticDir,omitempty"`
}

// DefaultSources returns 4 independent upstream fault domains:
// Apple, Meta, Cloudflare (NTS-KE), and Google.
func DefaultSources() []gstimecfg.SourceConfig {
	return []gstimecfg.SourceConfig{
		{
			FaultDomainID: "apple",
			Endpoint:      "time.apple.com:123",
			NTS:           false,
		},
		{
			FaultDomainID: "meta",
			Endpoint:      "time.meta.com:123",
			NTS:           false,
		},
		{
			FaultDomainID: "cloudflare",
			Endpoint:      "time.cloudflare.com:4460",
			NTS:           true,
		},
		{
			FaultDomainID: "google",
			Endpoint:      "time.google.com:123",
			NTS:           false,
		},
	}
}

// Default returns a validated ServerConfig using gstimecfg.DefaultConfig()
// and 4 independent fault domains (Apple, Meta, Cloudflare NTS-KE, Google).
func Default() ServerConfig {
	gst := gstimecfg.DefaultConfig()
	gst.Sources = DefaultSources()
	return ServerConfig{
		GSTime:       gst,
		ListenAddr:   DefaultListenAddr,
		PollInterval: DefaultPollInterval,
		QueryTimeout: DefaultQueryTimeout,
	}
}

// Load parses environment variables, CLI flags (os.Args[1:]), and an optional
// JSON gstime config file, then validates the resulting ServerConfig.
func Load(args []string) (ServerConfig, error) {
	return LoadFromEnv(os.Getenv, args)
}

// LoadFromEnv loads configuration using the supplied getenv function and CLI args.
func LoadFromEnv(getenv func(string) string, args []string) (ServerConfig, error) {
	cfg := Default()

	if port := strings.TrimSpace(getenv("PORT")); port != "" {
		if strings.Contains(port, ":") {
			cfg.ListenAddr = port
		} else {
			cfg.ListenAddr = ":" + port
		}
	}
	if addr := strings.TrimSpace(getenv("ADDR")); addr != "" {
		cfg.ListenAddr = addr
	}

	if v := strings.TrimSpace(getenv("TIMESERVER_POLL_INTERVAL")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return ServerConfig{}, fmt.Errorf("invalid TIMESERVER_POLL_INTERVAL %q: %w", v, err)
		}
		cfg.PollInterval = d
	}
	if v := strings.TrimSpace(getenv("TIMESERVER_QUERY_TIMEOUT")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return ServerConfig{}, fmt.Errorf("invalid TIMESERVER_QUERY_TIMEOUT %q: %w", v, err)
		}
		cfg.QueryTimeout = d
	}

	cfg.LeapsFile = strings.TrimSpace(getenv("TIMESERVER_LEAPS_FILE"))
	cfg.ConfigFile = strings.TrimSpace(getenv("TIMESERVER_CONFIG_FILE"))
	cfg.StaticDir = strings.TrimSpace(getenv("TIMESERVER_STATIC_DIR"))

	fs := flag.NewFlagSet("timeserver", flag.ContinueOnError)

	addrFlag := fs.String("addr", cfg.ListenAddr, "HTTP listen address (overrides ADDR/PORT)")
	pollFlag := fs.Duration("poll-interval", cfg.PollInterval, "GSTime upstream poll interval")
	timeoutFlag := fs.Duration("query-timeout", cfg.QueryTimeout, "GSTime per-source query timeout")
	leapsFlag := fs.String("leaps", cfg.LeapsFile, "Path to canonical GSTL1 leap history file")
	configFlag := fs.String("config", cfg.ConfigFile, "Path to JSON gstime config file")
	staticFlag := fs.String("static-dir", cfg.StaticDir, "Optional directory to serve static assets from")

	if err := fs.Parse(args); err != nil {
		return ServerConfig{}, fmt.Errorf("parse flags: %w", err)
	}

	cfg.ListenAddr = strings.TrimSpace(*addrFlag)
	cfg.PollInterval = *pollFlag
	cfg.QueryTimeout = *timeoutFlag
	cfg.LeapsFile = strings.TrimSpace(*leapsFlag)
	cfg.ConfigFile = strings.TrimSpace(*configFlag)
	cfg.StaticDir = strings.TrimSpace(*staticFlag)

	if cfg.ConfigFile != "" {
		data, err := os.ReadFile(cfg.ConfigFile)
		if err != nil {
			return ServerConfig{}, fmt.Errorf("read config file %q: %w", cfg.ConfigFile, err)
		}
		if err := json.Unmarshal(data, &cfg.GSTime); err != nil {
			return ServerConfig{}, fmt.Errorf("unmarshal config file %q: %w", cfg.ConfigFile, err)
		}
	}

	if err := cfg.Validate(); err != nil {
		return ServerConfig{}, err
	}
	if _, err := cfg.ConfigID(); err != nil {
		return ServerConfig{}, fmt.Errorf("compute config ID: %w", err)
	}

	return cfg, nil
}

// Validate validates both server parameters and the wrapped gstime configuration.
func (c *ServerConfig) Validate() error {
	if strings.TrimSpace(c.ListenAddr) == "" {
		return errors.New("listen address must not be empty")
	}
	if c.PollInterval <= 0 {
		return errors.New("poll interval must be positive")
	}
	if c.QueryTimeout <= 0 {
		return errors.New("query timeout must be positive")
	}
	if err := c.GSTime.Validate(); err != nil {
		return fmt.Errorf("invalid gstime config: %w", err)
	}
	return nil
}

// ConfigID returns the canonical SHA-256 identity of the wrapped gstime configuration.
func (c *ServerConfig) ConfigID() ([32]byte, error) {
	return c.GSTime.ConfigID()
}
