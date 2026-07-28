package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/ralleh-ai/ralleh-memory/internal/api"
	"github.com/ralleh-ai/ralleh-memory/internal/config"
	"github.com/ralleh-ai/ralleh-memory/internal/curate"
	"github.com/ralleh-ai/ralleh-memory/internal/dream"
	"github.com/ralleh-ai/ralleh-memory/internal/embedding"
	"github.com/ralleh-ai/ralleh-memory/internal/govern"
	"github.com/ralleh-ai/ralleh-memory/internal/index"
	"github.com/ralleh-ai/ralleh-memory/internal/ingest"
	"github.com/ralleh-ai/ralleh-memory/internal/promotion"
	"github.com/ralleh-ai/ralleh-memory/internal/quality"
	"github.com/ralleh-ai/ralleh-memory/internal/rerank"
	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
	pgvectorstore "github.com/ralleh-ai/ralleh-memory/internal/storage/pgvector"
	qdrantstore "github.com/ralleh-ai/ralleh-memory/internal/storage/qdrant"
	redisstore "github.com/ralleh-ai/ralleh-memory/internal/storage/redis"
	sqlitestore "github.com/ralleh-ai/ralleh-memory/internal/storage/sqlite"
	"github.com/ralleh-ai/ralleh-memory/internal/workers"
)

func main() {
	configPath := flag.String("config", "./configs/example.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	store, err := sqlitestore.New(cfg.Storage.SQLitePath)
	if err != nil {
		log.Fatalf("init sqlite store: %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.ApplyMigrations(); err != nil {
		log.Fatalf("apply migrations: %v", err)
	}

	if cfg.Feature.WorkingMemorySessions || cfg.Feature.WorkingMemoryQueues {
		wmStore, err := redisstore.NewWorkingMemoryStore(cfg.Storage.RedisURL, cfg.Storage.RedisKeyPrefix)
		if err != nil {
			log.Fatalf("init redis working memory store: %v", err)
		}
		defer func() { _ = wmStore.Close() }()
		if err := wmStore.Ping(context.Background()); err != nil {
			log.Fatalf("ping redis working memory store: %v", err)
		}
		log.Printf("working memory redis enabled (sessions=%t queues=%t)", cfg.Feature.WorkingMemorySessions, cfg.Feature.WorkingMemoryQueues)
	}

	var indexSvc *index.Service
	embedder, err := embedding.NewProvider(embedding.Config{
		Provider: cfg.Embedding.Provider,
		Model:    cfg.Embedding.Model,
		BaseURL:  cfg.Embedding.BaseURL,
		APIKey:   cfg.Embedding.APIKey,
	}, embedding.HashVectorSize)
	if err != nil {
		log.Fatalf("init embedding provider: %v", err)
	}
	if cfg.Feature.LongTermPGVector {
		pgStore, err := pgvectorstore.New(cfg.Storage.PostgresURL, cfg.Storage.PostgresSchema, cfg.Storage.PostgresTable)
		if err != nil {
			log.Printf("init pgvector store failed, falling back: %v", err)
		} else {
			defer func() { _ = pgStore.Close() }()
			indexSvc = index.NewService(pgStore, embedder, embedding.HashVectorSize)
			if err := indexSvc.Ensure(context.Background()); err != nil {
				log.Printf("ensure pgvector store failed, falling back: %v", err)
				indexSvc = nil
			}
		}
	}
	if indexSvc == nil && cfg.Storage.QdrantURL != "" {
		qdrantClient, err := qdrantstore.New(cfg.Storage.QdrantURL, cfg.Storage.QdrantCollection)
		if err != nil {
			log.Fatalf("init qdrant client: %v", err)
		}
		indexSvc = index.NewService(qdrantClient, embedder, embedding.HashVectorSize)
		if err := indexSvc.Ensure(context.Background()); err != nil {
			log.Fatalf("ensure qdrant collection: %v", err)
		}
	}

	if indexSvc != nil && indexSvc.UsesHashFallback() {
		log.Printf("WARNING: active embedding provider is the hash-based fallback (bag-of-words hashing), not a real semantic embedding model; search relevance is degraded until a real embedding provider is configured")
	}

	ingestSvc := ingest.NewService(store)
	curateSvc := curate.NewService(store, indexSvc)
	governSvc := govern.NewService(store, indexSvc)
	retrieveSvc := retrieve.NewService(store, store, indexSvc)
	retrieveSvc.SetLatencyRecorder(quality.NewLatencyRecorder(store))
	if cfg.Retrieval.Rerank.Enabled {
		reranker, err := rerank.NewReranker(rerank.Config{
			Enabled:   cfg.Retrieval.Rerank.Enabled,
			Provider:  cfg.Retrieval.Rerank.Provider,
			BaseURL:   cfg.Retrieval.Rerank.BaseURL,
			Model:     cfg.Retrieval.Rerank.Model,
			APIKey:    cfg.Retrieval.Rerank.APIKey,
			TimeoutMs: cfg.Retrieval.Rerank.TimeoutMs,
		})
		if err != nil {
			log.Fatalf("init rerank stage: %v", err)
		}
		retrieveSvc.SetReranker(reranker)
	}
	qualitySvc := quality.NewService(store)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	dreamSvc := dream.NewService(store, indexSvc)
	w := workers.NewManager(cfg,
		workers.WithStore(store),
		workers.WithHandler(promotion.JobTypeScore, promotion.NewScoreHandler(store, store)),
		workers.WithHandler(promotion.JobTypeConsolidate, promotion.NewConsolidateHandler(store)),
		workers.WithHandler(dream.JobTypeCycle, dream.NewWorkerHandler(dreamSvc, dream.Options{Limit: 500, ClusterMinSize: 2, StaleDays: 45, ApplyRetirement: true})),
	)
	if err := w.Start(ctx); err != nil {
		log.Fatalf("start workers: %v", err)
	}
	defer w.Stop(context.Background())

	srv := api.NewServer(cfg, api.Dependencies{
		Ingest:                  ingestSvc,
		Curate:                  curateSvc,
		Govern:                  governSvc,
		Search:                  retrieveSvc,
		Quality:                 qualitySvc,
		Health:                  store,
		EmbeddingIsHashFallback: indexSvc != nil && indexSvc.UsesHashFallback(),
	})
	if err := srv.Start(ctx); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
