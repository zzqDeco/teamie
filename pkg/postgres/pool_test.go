package postgres

import (
	"testing"
	"time"
)

func TestBuildPoolConfigBoundsDefaultConnections(t *testing.T) {
	t.Setenv("PGPOOL_MAX_CONNS", "")

	cfg, err := buildPoolConfig("postgres://user:pass@127.0.0.1:5432/teamie_identity?sslmode=disable")
	if err != nil {
		t.Fatalf("buildPoolConfig: %v", err)
	}
	if cfg.MaxConns != DefaultMaxConns {
		t.Fatalf("MaxConns = %d, want %d", cfg.MaxConns, DefaultMaxConns)
	}
	if cfg.MinConns != 0 {
		t.Fatalf("MinConns = %d, want 0", cfg.MinConns)
	}
	if cfg.MaxConnIdleTime != time.Minute {
		t.Fatalf("MaxConnIdleTime = %v, want %v", cfg.MaxConnIdleTime, time.Minute)
	}
	if got := cfg.ConnConfig.RuntimeParams["timezone"]; got != "UTC" {
		t.Fatalf("timezone = %q, want UTC", got)
	}
}

func TestBuildPoolConfigHonorsEnvAndOptionOverrides(t *testing.T) {
	t.Setenv("PGPOOL_MAX_CONNS", "")

	cfgOpt, err := buildPoolConfig(
		"postgres://user:pass@127.0.0.1:5432/teamie_gateway?sslmode=disable",
		WithMaxConns(2),
		WithMinConns(5),
	)
	if err != nil {
		t.Fatalf("buildPoolConfig with opts: %v", err)
	}
	if cfgOpt.MaxConns != 2 {
		t.Fatalf("MaxConns = %d, want 2 from WithMaxConns when env unset", cfgOpt.MaxConns)
	}
	if cfgOpt.MinConns != 2 {
		t.Fatalf("MinConns = %d, want clamped to 2", cfgOpt.MinConns)
	}

	t.Setenv("PGPOOL_MAX_CONNS", "6")

	cfg, err := buildPoolConfig("postgres://user:pass@127.0.0.1:5432/teamie_chat?sslmode=disable")
	if err != nil {
		t.Fatalf("buildPoolConfig: %v", err)
	}
	if cfg.MaxConns != 6 {
		t.Fatalf("MaxConns = %d, want 6 from PGPOOL_MAX_CONNS", cfg.MaxConns)
	}

	cfgEnvWins, err := buildPoolConfig(
		"postgres://user:pass@127.0.0.1:5432/teamie_gateway?sslmode=disable",
		WithMaxConns(2),
		WithMinConns(5),
	)
	if err != nil {
		t.Fatalf("buildPoolConfig env override: %v", err)
	}
	if cfgEnvWins.MaxConns != 6 {
		t.Fatalf("MaxConns = %d, want 6 from PGPOOL_MAX_CONNS overriding WithMaxConns", cfgEnvWins.MaxConns)
	}
	if cfgEnvWins.MinConns != 5 {
		t.Fatalf("MinConns = %d, want 5 under overridden MaxConns=6", cfgEnvWins.MinConns)
	}

	t.Setenv("PGPOOL_MAX_CONNS", "3")
	cfgClamp, err := buildPoolConfig(
		"postgres://user:pass@127.0.0.1:5432/teamie_gateway?sslmode=disable",
		WithMaxConns(8),
		WithMinConns(5),
	)
	if err != nil {
		t.Fatalf("buildPoolConfig env clamp: %v", err)
	}
	if cfgClamp.MaxConns != 3 || cfgClamp.MinConns != 3 {
		t.Fatalf("got MaxConns=%d MinConns=%d, want 3/3", cfgClamp.MaxConns, cfgClamp.MinConns)
	}
}

func TestBuildPoolConfigPreservesExplicitDSNAndRejectsInvalidEnv(t *testing.T) {
	t.Setenv("PGPOOL_MAX_CONNS", "6")

	cfg, err := buildPoolConfig("postgres://user:pass@127.0.0.1:5432/teamie_identity?pool_max_conns=5")
	if err != nil {
		t.Fatalf("buildPoolConfig: %v", err)
	}
	if cfg.MaxConns != 5 {
		t.Fatalf("MaxConns = %d, want explicit URL pool_max_conns=5", cfg.MaxConns)
	}

	t.Setenv("PGPOOL_MAX_CONNS", "0")
	if _, err := buildPoolConfig("postgres://user:pass@127.0.0.1:5432/teamie_identity"); err == nil {
		t.Fatal("expected error for invalid PGPOOL_MAX_CONNS=0")
	}
}
