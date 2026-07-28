package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	DefaultBind               = "127.0.0.1"
	DefaultPort               = 8787
	DefaultMaxBodyBytes       = int64(1 << 20) // 1 MiB
	DefaultRateLimitPerMinute = 0              // disabled by default for local sidecars
)

type Config struct {
	Server    ServerConfig    `yaml:"server"`
	Storage   StorageConfig   `yaml:"storage"`
	Feature   FeatureConfig   `yaml:"feature"`
	Ingestion IngestionConfig `yaml:"ingestion"`
	Quality   QualityConfig   `yaml:"quality"`
	Retention RetentionConfig `yaml:"retention"`
	Embedding EmbeddingConfig `yaml:"embedding"`
	Retrieval RetrievalConfig `yaml:"retrieval"`
}

type ServerConfig struct {
	Bind               string         `yaml:"bind"`
	Port               int            `yaml:"port"`
	APIKey             string         `yaml:"api_key"`
	APIKeys            []APIKeyConfig `yaml:"api_keys"`
	MaxBodyBytes       int64          `yaml:"max_body_bytes"`
	RateLimitPerMinute int            `yaml:"rate_limit_per_minute"`
	TrustProxyHeaders  bool           `yaml:"trust_proxy_headers"`
}

type APIKeyConfig struct {
	Name   string   `yaml:"name"`
	Token  string   `yaml:"token"`
	Scopes []string `yaml:"scopes"`
}

type StorageConfig struct {
	SQLitePath       string `yaml:"sqlite_path"`
	QdrantURL        string `yaml:"qdrant_url"`
	QdrantCollection string `yaml:"qdrant_collection"`
	PostgresURL      string `yaml:"postgres_url"`
	PostgresSchema   string `yaml:"postgres_schema"`
	PostgresTable    string `yaml:"postgres_table"`
	RedisURL         string `yaml:"redis_url"`
	RedisKeyPrefix   string `yaml:"redis_key_prefix"`
}

type FeatureConfig struct {
	WorkingMemorySessions bool `yaml:"working_memory_sessions"`
	WorkingMemoryQueues   bool `yaml:"working_memory_queues"`
	LongTermPGVector      bool `yaml:"long_term_pgvector"`
}

type IngestionConfig struct {
	MaxBatchSize int `yaml:"max_batch_size"`
	WorkerCount  int `yaml:"worker_count"`
}

type QualityConfig struct {
	EvalInterval string `yaml:"eval_interval"`
}

type RetentionConfig struct {
	EventRetentionDays            int `yaml:"event_retention_days"`
	DeprecatedMemoryRetentionDays int `yaml:"deprecated_memory_retention_days"`
	StaleMemoryDays               int `yaml:"stale_memory_days"`
	MaxCandidates                 int `yaml:"max_candidates"`
}

// EmbeddingConfig selects and configures the embedding provider used for
// semantic indexing/search. Provider "hash" (the default) is the
// deterministic bag-of-words fallback (see internal/embedding.HashProvider);
// it is NOT semantic and is intended only as a degraded offline fallback.
// "ollama" and "openai_compatible" are real embedding backends.
type EmbeddingConfig struct {
	Provider string `yaml:"provider"` // hash | ollama | openai_compatible
	Model    string `yaml:"model"`
	BaseURL  string `yaml:"base_url"`
	APIKey   string `yaml:"api_key"`
}

// RetrievalConfig groups configuration for the retrieval pipeline that runs
// on top of hybrid (vector + FTS + recency/confidence) search, such as the
// optional rerank stage.
type RetrievalConfig struct {
	Rerank RerankConfig `yaml:"rerank"`
}

// RerankConfig selects and configures the optional reranking stage applied
// to the top-k hybrid search results. It defaults to disabled (no-op
// passthrough, existing behavior unchanged) when Enabled is false or unset.
// See internal/rerank for the wire contract of the "http" provider.
type RerankConfig struct {
	Enabled   bool   `yaml:"enabled"`
	Provider  string `yaml:"provider"` // "http" (only supported provider today)
	BaseURL   string `yaml:"base_url"`
	Model     string `yaml:"model"`
	APIKey    string `yaml:"api_key"`
	TimeoutMs int    `yaml:"timeout_ms"`
}

func Load(path string) (Config, error) {
	cfg := Defaults()
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	cfg.ApplyEnv()
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func Defaults() Config {
	var cfg Config
	cfg.Server.Bind = DefaultBind
	cfg.Server.Port = DefaultPort
	cfg.Server.MaxBodyBytes = DefaultMaxBodyBytes
	cfg.Server.RateLimitPerMinute = DefaultRateLimitPerMinute
	cfg.Storage.SQLitePath = "./data/rmem.sqlite"
	cfg.Storage.PostgresSchema = "public"
	cfg.Storage.PostgresTable = "memory_vectors"
	cfg.Storage.RedisKeyPrefix = "rmem"
	cfg.Ingestion.MaxBatchSize = 200
	cfg.Ingestion.WorkerCount = 1
	cfg.Quality.EvalInterval = "24h"
	cfg.Retention.EventRetentionDays = 90
	cfg.Retention.DeprecatedMemoryRetentionDays = 180
	cfg.Retention.StaleMemoryDays = 30
	cfg.Retention.MaxCandidates = 1000
	cfg.Embedding.Provider = "hash"
	return cfg
}

func (c *Config) ApplyEnv() {
	setString(&c.Server.Bind, "RALLEH_MEMORY_SERVER_BIND")
	setInt(&c.Server.Port, "RALLEH_MEMORY_SERVER_PORT")
	setString(&c.Server.APIKey, "RALLEH_MEMORY_API_KEY")
	c.applyScopedTokenEnv()
	setInt64(&c.Server.MaxBodyBytes, "RALLEH_MEMORY_MAX_BODY_BYTES")
	setInt(&c.Server.RateLimitPerMinute, "RALLEH_MEMORY_RATE_LIMIT_PER_MINUTE")
	setString(&c.Storage.SQLitePath, "RALLEH_MEMORY_SQLITE_PATH")
	setString(&c.Storage.QdrantURL, "RALLEH_MEMORY_QDRANT_URL")
	setString(&c.Storage.QdrantCollection, "RALLEH_MEMORY_QDRANT_COLLECTION")
	setString(&c.Storage.PostgresURL, "RALLEH_MEMORY_POSTGRES_URL")
	setString(&c.Storage.PostgresSchema, "RALLEH_MEMORY_POSTGRES_SCHEMA")
	setString(&c.Storage.PostgresTable, "RALLEH_MEMORY_POSTGRES_TABLE")
	setString(&c.Storage.RedisURL, "RALLEH_MEMORY_REDIS_URL")
	setString(&c.Storage.RedisKeyPrefix, "RALLEH_MEMORY_REDIS_KEY_PREFIX")
	setBool(&c.Feature.WorkingMemorySessions, "RALLEH_MEMORY_FEATURE_WORKING_MEMORY_SESSIONS")
	setBool(&c.Feature.WorkingMemoryQueues, "RALLEH_MEMORY_FEATURE_WORKING_MEMORY_QUEUES")
	setBool(&c.Feature.LongTermPGVector, "RALLEH_MEMORY_FEATURE_LONG_TERM_PGVECTOR")
	setInt(&c.Ingestion.MaxBatchSize, "RALLEH_MEMORY_MAX_BATCH_SIZE")
	setInt(&c.Ingestion.WorkerCount, "RALLEH_MEMORY_WORKER_COUNT")
	setString(&c.Quality.EvalInterval, "RALLEH_MEMORY_QUALITY_EVAL_INTERVAL")
	setInt(&c.Retention.EventRetentionDays, "RALLEH_MEMORY_RETENTION_EVENT_DAYS")
	setInt(&c.Retention.DeprecatedMemoryRetentionDays, "RALLEH_MEMORY_RETENTION_DEPRECATED_MEMORY_DAYS")
	setInt(&c.Retention.StaleMemoryDays, "RALLEH_MEMORY_RETENTION_STALE_MEMORY_DAYS")
	setInt(&c.Retention.MaxCandidates, "RALLEH_MEMORY_RETENTION_MAX_CANDIDATES")
	setString(&c.Embedding.Provider, "RALLEH_MEMORY_EMBEDDING_PROVIDER")
	setString(&c.Embedding.Model, "RALLEH_MEMORY_EMBEDDING_MODEL")
	setString(&c.Embedding.BaseURL, "RALLEH_MEMORY_EMBEDDING_BASE_URL")
	setString(&c.Embedding.APIKey, "RALLEH_MEMORY_EMBEDDING_API_KEY")
	setBool(&c.Retrieval.Rerank.Enabled, "RALLEH_MEMORY_RERANK_ENABLED")
	setString(&c.Retrieval.Rerank.Provider, "RALLEH_MEMORY_RERANK_PROVIDER")
	setString(&c.Retrieval.Rerank.BaseURL, "RALLEH_MEMORY_RERANK_BASE_URL")
	setString(&c.Retrieval.Rerank.Model, "RALLEH_MEMORY_RERANK_MODEL")
	setString(&c.Retrieval.Rerank.APIKey, "RALLEH_MEMORY_RERANK_API_KEY")
	setInt(&c.Retrieval.Rerank.TimeoutMs, "RALLEH_MEMORY_RERANK_TIMEOUT_MS")
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.Server.Bind) == "" {
		return fmt.Errorf("server.bind is required")
	}
	if c.Server.Port <= 0 || c.Server.Port > 65535 {
		return fmt.Errorf("server.port must be between 1 and 65535")
	}
	if c.Server.MaxBodyBytes <= 0 {
		return fmt.Errorf("server.max_body_bytes must be > 0")
	}
	if c.Server.RateLimitPerMinute < 0 {
		return fmt.Errorf("server.rate_limit_per_minute must be >= 0")
	}
	for _, key := range c.Server.APIKeys {
		if strings.TrimSpace(key.Token) == "" {
			return fmt.Errorf("server.api_keys token is required")
		}
		if len(key.Scopes) == 0 {
			return fmt.Errorf("server.api_keys scopes are required")
		}
		for _, scope := range key.Scopes {
			switch strings.ToLower(strings.TrimSpace(scope)) {
			case "read", "write", "admin":
			default:
				return fmt.Errorf("server.api_keys scope is not allowed: %s", scope)
			}
		}
	}
	if strings.TrimSpace(c.Storage.SQLitePath) == "" {
		return fmt.Errorf("storage.sqlite_path is required")
	}
	if strings.TrimSpace(c.Storage.QdrantURL) != "" && strings.TrimSpace(c.Storage.QdrantCollection) == "" {
		return fmt.Errorf("storage.qdrant_collection is required when storage.qdrant_url is set")
	}
	if c.Feature.LongTermPGVector && strings.TrimSpace(c.Storage.PostgresURL) == "" {
		return fmt.Errorf("storage.postgres_url is required when feature.long_term_pgvector is enabled")
	}
	if strings.TrimSpace(c.Storage.PostgresURL) != "" {
		if strings.TrimSpace(c.Storage.PostgresSchema) == "" {
			return fmt.Errorf("storage.postgres_schema is required when storage.postgres_url is set")
		}
		if strings.TrimSpace(c.Storage.PostgresTable) == "" {
			return fmt.Errorf("storage.postgres_table is required when storage.postgres_url is set")
		}
	}
	if (c.Feature.WorkingMemorySessions || c.Feature.WorkingMemoryQueues) && strings.TrimSpace(c.Storage.RedisURL) == "" {
		return fmt.Errorf("storage.redis_url is required when working memory feature flags are enabled")
	}
	if c.Ingestion.MaxBatchSize <= 0 {
		return fmt.Errorf("ingestion.max_batch_size must be > 0")
	}
	if c.Ingestion.WorkerCount <= 0 {
		return fmt.Errorf("ingestion.worker_count must be > 0")
	}
	if c.Retention.EventRetentionDays <= 0 {
		return fmt.Errorf("retention.event_retention_days must be > 0")
	}
	if c.Retention.DeprecatedMemoryRetentionDays <= 0 {
		return fmt.Errorf("retention.deprecated_memory_retention_days must be > 0")
	}
	if c.Retention.StaleMemoryDays <= 0 {
		return fmt.Errorf("retention.stale_memory_days must be > 0")
	}
	if c.Retention.MaxCandidates <= 0 {
		return fmt.Errorf("retention.max_candidates must be > 0")
	}
	switch strings.ToLower(strings.TrimSpace(c.Embedding.Provider)) {
	case "", "hash":
	case "ollama", "openai_compatible":
		if strings.TrimSpace(c.Embedding.BaseURL) == "" {
			return fmt.Errorf("embedding.base_url is required when embedding.provider=%s", c.Embedding.Provider)
		}
		if strings.TrimSpace(c.Embedding.Model) == "" {
			return fmt.Errorf("embedding.model is required when embedding.provider=%s", c.Embedding.Provider)
		}
	default:
		return fmt.Errorf("embedding.provider is not supported: %q (expected hash|ollama|openai_compatible)", c.Embedding.Provider)
	}
	if c.Retrieval.Rerank.Enabled {
		switch strings.ToLower(strings.TrimSpace(c.Retrieval.Rerank.Provider)) {
		case "", "http":
			if strings.TrimSpace(c.Retrieval.Rerank.BaseURL) == "" {
				return fmt.Errorf("retrieval.rerank.base_url is required when retrieval.rerank.enabled=true")
			}
		default:
			return fmt.Errorf("retrieval.rerank.provider is not supported: %q (expected http)", c.Retrieval.Rerank.Provider)
		}
		if c.Retrieval.Rerank.TimeoutMs < 0 {
			return fmt.Errorf("retrieval.rerank.timeout_ms must be >= 0")
		}
	}
	return nil
}

func (c *Config) applyScopedTokenEnv() {
	appendScoped := func(name, token string, scopes []string) {
		if strings.TrimSpace(token) == "" {
			return
		}
		c.Server.APIKeys = append(c.Server.APIKeys, APIKeyConfig{Name: name, Token: token, Scopes: scopes})
	}
	appendScoped("read-env", os.Getenv("RALLEH_MEMORY_READ_API_KEY"), []string{"read"})
	appendScoped("write-env", os.Getenv("RALLEH_MEMORY_WRITE_API_KEY"), []string{"read", "write"})
	appendScoped("admin-env", os.Getenv("RALLEH_MEMORY_ADMIN_API_KEY"), []string{"admin"})
}

func setString(target *string, key string) {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		*target = v
	}
}

func setInt(target *int, key string) {
	if raw := strings.TrimSpace(os.Getenv(key)); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			*target = v
		}
	}
}

func setInt64(target *int64, key string) {
	if raw := strings.TrimSpace(os.Getenv(key)); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
			*target = v
		}
	}
}

func setBool(target *bool, key string) {
	if raw := strings.TrimSpace(os.Getenv(key)); raw != "" {
		if v, err := strconv.ParseBool(raw); err == nil {
			*target = v
		}
	}
}
