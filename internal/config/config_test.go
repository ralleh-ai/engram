package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load("/tmp/does-not-exist.yaml"); err == nil {
		t.Fatal("expected error for missing config")
	}
}

func TestLoadRequiresQdrantCollectionWhenURLSet(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "bad-qdrant.yaml")
	content := "server:\n  bind: '127.0.0.1'\n  port: 8787\nstorage:\n  sqlite_path: '/tmp/rmem.sqlite'\n  qdrant_url: 'http://127.0.0.1:6333'\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write cfg: %v", err)
	}

	if _, err := Load(cfgPath); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestLoadValidation(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "bad.yaml")
	if err := os.WriteFile(cfgPath, []byte("server:\n  bind: ''\n  port: 0\nstorage:\n  sqlite_path: ''\n"), 0o644); err != nil {
		t.Fatalf("write cfg: %v", err)
	}

	if _, err := Load(cfgPath); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestLoadDefaultsAndEnvOverrides(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "minimal.yaml")
	if err := os.WriteFile(cfgPath, []byte("storage:\n  sqlite_path: './local.sqlite'\n"), 0o644); err != nil {
		t.Fatalf("write cfg: %v", err)
	}
	t.Setenv("RALLEH_MEMORY_SERVER_PORT", "9876")
	t.Setenv("RALLEH_MEMORY_API_KEY", "test-token")
	t.Setenv("RALLEH_MEMORY_READ_API_KEY", "read-token")
	t.Setenv("RALLEH_MEMORY_WRITE_API_KEY", "write-token")
	t.Setenv("RALLEH_MEMORY_ADMIN_API_KEY", "admin-token")
	t.Setenv("RALLEH_MEMORY_MAX_BODY_BYTES", "2048")
	t.Setenv("RALLEH_MEMORY_RATE_LIMIT_PER_MINUTE", "123")
	t.Setenv("RALLEH_MEMORY_RETENTION_EVENT_DAYS", "45")
	t.Setenv("RALLEH_MEMORY_RETENTION_DEPRECATED_MEMORY_DAYS", "120")
	t.Setenv("RALLEH_MEMORY_RETENTION_STALE_MEMORY_DAYS", "14")
	t.Setenv("RALLEH_MEMORY_RETENTION_MAX_CANDIDATES", "77")
	t.Setenv("RALLEH_MEMORY_QDRANT_COLLECTION", "test_collection")
	t.Setenv("RALLEH_MEMORY_POSTGRES_URL", "postgres://localhost:5432/rmem?sslmode=disable")
	t.Setenv("RALLEH_MEMORY_POSTGRES_SCHEMA", "rmem")
	t.Setenv("RALLEH_MEMORY_POSTGRES_TABLE", "memory_vectors")
	t.Setenv("RALLEH_MEMORY_REDIS_URL", "redis://localhost:6379/0")
	t.Setenv("RALLEH_MEMORY_REDIS_KEY_PREFIX", "rmem-test")
	t.Setenv("RALLEH_MEMORY_FEATURE_WORKING_MEMORY_SESSIONS", "true")
	t.Setenv("RALLEH_MEMORY_FEATURE_LONG_TERM_PGVECTOR", "true")

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Server.Bind != DefaultBind {
		t.Fatalf("expected default bind %q, got %q", DefaultBind, cfg.Server.Bind)
	}
	if cfg.Server.Port != 9876 {
		t.Fatalf("expected env port override, got %d", cfg.Server.Port)
	}
	if cfg.Server.APIKey != "test-token" {
		t.Fatalf("expected env API key override")
	}
	if len(cfg.Server.APIKeys) != 3 {
		t.Fatalf("expected 3 scoped env tokens, got %d", len(cfg.Server.APIKeys))
	}
	if cfg.Server.APIKeys[1].Token != "write-token" || len(cfg.Server.APIKeys[1].Scopes) != 2 {
		t.Fatalf("unexpected write token config: %+v", cfg.Server.APIKeys[1])
	}
	if cfg.Server.MaxBodyBytes != 2048 {
		t.Fatalf("expected max body override, got %d", cfg.Server.MaxBodyBytes)
	}
	if cfg.Server.RateLimitPerMinute != 123 {
		t.Fatalf("expected rate limit override, got %d", cfg.Server.RateLimitPerMinute)
	}
	if cfg.Storage.QdrantCollection != "test_collection" {
		t.Fatalf("expected qdrant collection override")
	}
	if cfg.Storage.PostgresURL == "" || cfg.Storage.PostgresSchema != "rmem" || cfg.Storage.PostgresTable != "memory_vectors" {
		t.Fatalf("unexpected postgres overrides: %+v", cfg.Storage)
	}
	if cfg.Storage.RedisURL != "redis://localhost:6379/0" || cfg.Storage.RedisKeyPrefix != "rmem-test" {
		t.Fatalf("unexpected redis overrides: %+v", cfg.Storage)
	}
	if !cfg.Feature.WorkingMemorySessions {
		t.Fatalf("expected working memory session feature to be enabled")
	}
	if !cfg.Feature.LongTermPGVector {
		t.Fatalf("expected long term pgvector feature to be enabled")
	}
	if cfg.Retention.EventRetentionDays != 45 || cfg.Retention.DeprecatedMemoryRetentionDays != 120 || cfg.Retention.StaleMemoryDays != 14 || cfg.Retention.MaxCandidates != 77 {
		t.Fatalf("unexpected retention env overrides: %+v", cfg.Retention)
	}
}

func TestLoadRejectsLongTermPGVectorWithoutPostgres(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "bad-longterm.yaml")
	content := "storage:\n  sqlite_path: './local.sqlite'\nfeature:\n  long_term_pgvector: true\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write cfg: %v", err)
	}
	if _, err := Load(cfgPath); err == nil {
		t.Fatal("expected postgres validation error")
	}
}

func TestLoadRejectsWorkingMemoryWithoutRedis(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "bad-working-memory.yaml")
	content := "storage:\n  sqlite_path: './local.sqlite'\nfeature:\n  working_memory_sessions: true\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write cfg: %v", err)
	}
	if _, err := Load(cfgPath); err == nil {
		t.Fatal("expected redis validation error")
	}
}

func TestLoadRejectsInvalidRetentionConfig(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "bad-retention.yaml")
	content := "storage:\n  sqlite_path: './local.sqlite'\nretention:\n  event_retention_days: 0\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write cfg: %v", err)
	}
	if _, err := Load(cfgPath); err == nil {
		t.Fatal("expected invalid retention validation error")
	}
}

func TestLoadRejectsInvalidScopedToken(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "bad-scopes.yaml")
	content := "storage:\n  sqlite_path: './local.sqlite'\nserver:\n  api_keys:\n    - name: bad\n      token: token\n      scopes: [root]\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write cfg: %v", err)
	}
	if _, err := Load(cfgPath); err == nil {
		t.Fatal("expected invalid scope validation error")
	}
}
