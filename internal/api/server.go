package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/config"
)

type Dependencies struct {
	Ingest             ingestor
	Curate             curator
	Govern             governor
	Search             searcher
	Quality            qualityReporter
	Health             pinger
	APIKey             string
	APIKeys            []config.APIKeyConfig
	MaxBodyBytes       int64
	RateLimitPerMinute int
	// TrustProxyHeaders gates whether X-Forwarded-For/X-Real-IP are trusted
	// for client identification (rate limiting, logging). Defaults to false;
	// only enable behind a trusted reverse proxy that sets these headers.
	TrustProxyHeaders bool
	Logger            *slog.Logger
	// EmbeddingIsHashFallback indicates whether the active embedding
	// provider is the degraded hash-based fallback rather than a real
	// semantic embedding model. Surfaced via /v1/health so operators can
	// tell whether search is running in degraded mode.
	EmbeddingIsHashFallback bool
}

type Server struct {
	http *http.Server
}

func NewServer(cfg config.Config, deps Dependencies) *Server {
	deps.APIKey = cfg.Server.APIKey
	deps.APIKeys = cfg.Server.APIKeys
	deps.MaxBodyBytes = cfg.Server.MaxBodyBytes
	deps.RateLimitPerMinute = cfg.Server.RateLimitPerMinute
	deps.TrustProxyHeaders = cfg.Server.TrustProxyHeaders
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	mux := http.NewServeMux()
	registerRoutes(mux, deps)
	return &Server{http: &http.Server{Addr: fmt.Sprintf("%s:%d", cfg.Server.Bind, cfg.Server.Port), Handler: loggingMiddleware(deps.Logger, deps.TrustProxyHeaders, mux)}}
}

func (s *Server) Start(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() { errCh <- s.http.ListenAndServe() }()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.http.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}
