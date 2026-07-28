package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/config"
	"github.com/ralleh-ai/ralleh-memory/internal/events"
	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/quality"
	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
	"github.com/ralleh-ai/ralleh-memory/internal/telemetry"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

type ingestor interface {
	Ingest(ctx context.Context, env events.Envelope) error
}

type searcher interface {
	Search(ctx context.Context, q retrieve.Query) (retrieve.Response, error)
	Recall(ctx context.Context, q retrieve.Query) (retrieve.Response, error)
	Related(ctx context.Context, q retrieve.Query) (retrieve.Response, error)
	Concepts(ctx context.Context, q retrieve.Query) (retrieve.ConceptsResponse, error)
	Timeline(ctx context.Context, q retrieve.Query, order string) (retrieve.TimelineResponse, error)
	Graph(ctx context.Context, q retrieve.Query, depth int) (retrieve.GraphResponse, error)
}

type qualityReporter interface {
	Metrics(ctx context.Context) (quality.Snapshot, error)
	Report(ctx context.Context) (quality.Report, error)
}

type curator interface {
	Curate(ctx context.Context, req contracts.MemoryWriteRequest) (models.MemoryObject, error)
}

type governor interface {
	Get(ctx context.Context, objectID string) (models.MemoryObject, error)
	Correct(ctx context.Context, objectID string, req contracts.MemoryCorrectRequest) (models.MemoryObject, error)
	Deprecate(ctx context.Context, objectID string, req contracts.MemoryDeprecateRequest) (models.MemoryObject, error)
	History(ctx context.Context, objectID string, req contracts.MemoryHistoryRequest) ([]map[string]any, error)
}

type pinger interface {
	Ping(ctx context.Context) error
}

func registerRoutes(mux *http.ServeMux, deps Dependencies) {
	mux.HandleFunc("/v1/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}

		sqliteOK := deps.Health != nil && deps.Health.Ping(r.Context()) == nil
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"service": "rmemd",
			"time":    time.Now().UTC().Format(time.RFC3339),
			"storage": map[string]any{"sqlite_ok": sqliteOK},
			"embedding": map[string]any{
				"hash_fallback_active": deps.EmbeddingIsHashFallback,
			},
		})
	})

	limiter := newRateLimiter(deps.RateLimitPerMinute, time.Minute)
	requireAuthDynamic := func(scopeFn func(*http.Request) string, next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			scope := scopeFn(r)
			if !authorized(r, deps.APIKey, deps.APIKeys, scope) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="rmem"`)
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"error":   "unauthorized",
					"message": "missing or invalid bearer token for required scope: " + scope,
				})
				return
			}
			if !limiter.Allow(clientID(r, deps.TrustProxyHeaders)) {
				w.Header().Set("Retry-After", "60")
				writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "rate limit exceeded"})
				return
			}
			next(w, r)
		}
	}
	requireAuth := func(scope string, next http.HandlerFunc) http.HandlerFunc {
		return requireAuthDynamic(func(*http.Request) string { return scope }, next)
	}

	mux.HandleFunc("/metrics", requireAuth("read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		if deps.Quality == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "quality service unavailable"})
			return
		}
		metrics, err := deps.Quality.Metrics(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "metrics unavailable"})
			return
		}
		writePrometheusMetrics(w, metrics)
	}))

	mux.HandleFunc("/v1/events/ingest", requireAuth("write", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		if deps.Ingest == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "ingest service unavailable"})
			return
		}

		var env events.Envelope
		if err := decodeJSONBody(w, r, deps.MaxBodyBytes, &env); err != nil {
			writeJSON(w, statusForDecodeError(err), map[string]any{"error": messageForDecodeError(err)})
			return
		}
		if err := deps.Ingest.Ingest(r.Context(), env); err != nil {
			status := http.StatusBadRequest
			msg := strings.ToLower(err.Error())
			if strings.Contains(msg, "already exists") {
				status = http.StatusConflict
			}
			writeJSON(w, status, map[string]any{"error": err.Error()})
			return
		}

		writeJSON(w, http.StatusAccepted, map[string]any{"status": "accepted", "event_id": env.EventID})
	}))

	mux.HandleFunc("/v1/memory/curate", requireAuth("write", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		if deps.Curate == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "curate service unavailable"})
			return
		}

		var req contracts.MemoryWriteRequest
		if err := decodeJSONBody(w, r, deps.MaxBodyBytes, &req); err != nil {
			writeJSON(w, statusForDecodeError(err), map[string]any{"error": messageForDecodeError(err)})
			return
		}
		obj, err := deps.Curate.Curate(r.Context(), req)
		if err != nil {
			status := http.StatusBadRequest
			if strings.Contains(strings.ToLower(err.Error()), "already exists") {
				status = http.StatusConflict
			}
			writeJSON(w, status, map[string]any{"error": err.Error()})
			return
		}

		writeJSON(w, http.StatusAccepted, map[string]any{"status": "accepted", "memory": obj})
	}))

	mux.HandleFunc("/v1/memory/search", requireAuth("read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		if deps.Search == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "search service unavailable"})
			return
		}

		queryText := strings.TrimSpace(r.URL.Query().Get("q"))
		status := strings.TrimSpace(r.URL.Query().Get("status"))
		cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
		includeEvents := parseBoolQuery(strings.TrimSpace(r.URL.Query().Get("include_events")))
		agent := strings.TrimSpace(r.URL.Query().Get("agent"))
		workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))

		limit, ok := parseIntQuery(strings.TrimSpace(r.URL.Query().Get("limit")), 20)
		if !ok {
			writeInvalidQueryParam(w, "limit")
			return
		}
		minConfidence, ok := parseFloatQuery(strings.TrimSpace(r.URL.Query().Get("min_confidence")), 0.0)
		if !ok {
			writeInvalidQueryParam(w, "min_confidence")
			return
		}

		resp, err := deps.Search.Search(r.Context(), retrieve.Query{
			Text:          queryText,
			Status:        status,
			MinConfidence: minConfidence,
			Agent:         agent,
			Workspace:     workspace,
			Limit:         limit,
			Cursor:        cursor,
			IncludeEvents: includeEvents,
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "search failed"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"results":     resp.Results,
			"count":       len(resp.Results),
			"next_cursor": resp.NextCursor,
			"filters": map[string]any{
				"q":              queryText,
				"status":         status,
				"agent":          agent,
				"workspace":      workspace,
				"min_confidence": minConfidence,
				"limit":          limit,
				"cursor":         cursor,
				"include_events": includeEvents,
			},
		})
	}))

	mux.HandleFunc("/v1/memory/recall", requireAuth("read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		if deps.Search == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "recall service unavailable"})
			return
		}

		queryText := strings.TrimSpace(r.URL.Query().Get("q"))
		status := strings.TrimSpace(r.URL.Query().Get("status"))
		cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
		agent := strings.TrimSpace(r.URL.Query().Get("agent"))
		workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))
		includeEvents := parseBoolQuery(strings.TrimSpace(r.URL.Query().Get("include_events")))

		limit, ok := parseIntQuery(strings.TrimSpace(r.URL.Query().Get("limit")), 20)
		if !ok {
			writeInvalidQueryParam(w, "limit")
			return
		}
		minConfidence, ok := parseFloatQuery(strings.TrimSpace(r.URL.Query().Get("min_confidence")), 0.0)
		if !ok {
			writeInvalidQueryParam(w, "min_confidence")
			return
		}

		resp, err := deps.Search.Recall(r.Context(), retrieve.Query{
			Text:          queryText,
			Status:        status,
			MinConfidence: minConfidence,
			Agent:         agent,
			Workspace:     workspace,
			Limit:         limit,
			Cursor:        cursor,
			IncludeEvents: includeEvents,
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "recall failed"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"results":     resp.Results,
			"count":       len(resp.Results),
			"next_cursor": resp.NextCursor,
			"filters": map[string]any{
				"q":              queryText,
				"status":         status,
				"agent":          agent,
				"workspace":      workspace,
				"min_confidence": minConfidence,
				"limit":          limit,
				"cursor":         cursor,
				"include_events": includeEvents,
			},
		})
	}))

	mux.HandleFunc("/v1/memory/related", requireAuth("read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		if deps.Search == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "recall service unavailable"})
			return
		}

		queryText := strings.TrimSpace(r.URL.Query().Get("q"))
		objectID := strings.TrimSpace(r.URL.Query().Get("object_id"))
		status := strings.TrimSpace(r.URL.Query().Get("status"))
		cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
		agent := strings.TrimSpace(r.URL.Query().Get("agent"))
		workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))

		limit, ok := parseIntQuery(strings.TrimSpace(r.URL.Query().Get("limit")), 20)
		if !ok {
			writeInvalidQueryParam(w, "limit")
			return
		}
		minConfidence, ok := parseFloatQuery(strings.TrimSpace(r.URL.Query().Get("min_confidence")), 0.0)
		if !ok {
			writeInvalidQueryParam(w, "min_confidence")
			return
		}

		resp, err := deps.Search.Related(r.Context(), retrieve.Query{
			Text:          queryText,
			ObjectID:      objectID,
			Status:        status,
			MinConfidence: minConfidence,
			Agent:         agent,
			Workspace:     workspace,
			Limit:         limit,
			Cursor:        cursor,
		})
		if err != nil {
			statusCode := http.StatusInternalServerError
			if strings.Contains(strings.ToLower(err.Error()), "not found") {
				statusCode = http.StatusNotFound
			}
			writeJSON(w, statusCode, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"results":     resp.Results,
			"count":       len(resp.Results),
			"next_cursor": resp.NextCursor,
			"filters": map[string]any{
				"q":              queryText,
				"object_id":      objectID,
				"status":         status,
				"agent":          agent,
				"workspace":      workspace,
				"min_confidence": minConfidence,
				"limit":          limit,
				"cursor":         cursor,
			},
		})
	}))

	mux.HandleFunc("/v1/memory/concepts", requireAuth("read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		if deps.Search == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "recall service unavailable"})
			return
		}

		queryText := strings.TrimSpace(r.URL.Query().Get("q"))
		status := strings.TrimSpace(r.URL.Query().Get("status"))
		cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
		agent := strings.TrimSpace(r.URL.Query().Get("agent"))
		workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))

		limit, ok := parseIntQuery(strings.TrimSpace(r.URL.Query().Get("limit")), 20)
		if !ok {
			writeInvalidQueryParam(w, "limit")
			return
		}
		minConfidence, ok := parseFloatQuery(strings.TrimSpace(r.URL.Query().Get("min_confidence")), 0.0)
		if !ok {
			writeInvalidQueryParam(w, "min_confidence")
			return
		}

		resp, err := deps.Search.Concepts(r.Context(), retrieve.Query{
			Text:          queryText,
			Status:        status,
			MinConfidence: minConfidence,
			Agent:         agent,
			Workspace:     workspace,
			Limit:         limit,
			Cursor:        cursor,
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "concept recall failed"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"concepts":    resp.Concepts,
			"count":       len(resp.Concepts),
			"next_cursor": resp.NextCursor,
			"filters": map[string]any{
				"q":              queryText,
				"status":         status,
				"agent":          agent,
				"workspace":      workspace,
				"min_confidence": minConfidence,
				"limit":          limit,
				"cursor":         cursor,
			},
		})
	}))

	mux.HandleFunc("/v1/memory/timeline", requireAuth("read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		if deps.Search == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "recall service unavailable"})
			return
		}

		queryText := strings.TrimSpace(r.URL.Query().Get("q"))
		status := strings.TrimSpace(r.URL.Query().Get("status"))
		cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
		agent := strings.TrimSpace(r.URL.Query().Get("agent"))
		workspace := strings.TrimSpace(r.URL.Query().Get("workspace"))
		order := strings.TrimSpace(r.URL.Query().Get("order"))
		includeEvents := parseBoolQuery(strings.TrimSpace(r.URL.Query().Get("include_events")))

		limit, ok := parseIntQuery(strings.TrimSpace(r.URL.Query().Get("limit")), 20)
		if !ok {
			writeInvalidQueryParam(w, "limit")
			return
		}
		minConfidence, ok := parseFloatQuery(strings.TrimSpace(r.URL.Query().Get("min_confidence")), 0.0)
		if !ok {
			writeInvalidQueryParam(w, "min_confidence")
			return
		}

		resp, err := deps.Search.Timeline(r.Context(), retrieve.Query{
			Text:          queryText,
			Status:        status,
			MinConfidence: minConfidence,
			Agent:         agent,
			Workspace:     workspace,
			Limit:         limit,
			Cursor:        cursor,
			IncludeEvents: includeEvents,
		}, order)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "timeline recall failed"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"entries":     resp.Entries,
			"count":       len(resp.Entries),
			"next_cursor": resp.NextCursor,
			"filters": map[string]any{
				"q":              queryText,
				"status":         status,
				"agent":          agent,
				"workspace":      workspace,
				"min_confidence": minConfidence,
				"limit":          limit,
				"cursor":         cursor,
				"order":          order,
				"include_events": includeEvents,
			},
		})
	}))

	handleGraph := requireAuth("read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		if deps.Search == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "graph service unavailable"})
			return
		}

		objectID := strings.TrimSpace(r.URL.Query().Get("object_id"))
		if objectID == "" {
			objectID = strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/v1/memory/graph/"))
		}
		if objectID == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "object_id is required"})
			return
		}
		depth, ok := parseIntQuery(strings.TrimSpace(r.URL.Query().Get("depth")), 1)
		if !ok {
			writeInvalidQueryParam(w, "depth")
			return
		}
		limit, ok := parseIntQuery(strings.TrimSpace(r.URL.Query().Get("limit")), 20)
		if !ok {
			writeInvalidQueryParam(w, "limit")
			return
		}

		resp, err := deps.Search.Graph(r.Context(), retrieve.Query{ObjectID: objectID, Limit: limit}, depth)
		if err != nil {
			statusCode := http.StatusInternalServerError
			if strings.Contains(strings.ToLower(err.Error()), "required") {
				statusCode = http.StatusBadRequest
			}
			writeJSON(w, statusCode, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"object_id": objectID,
			"depth":     depth,
			"nodes":     resp.Nodes,
			"edges":     resp.Edges,
			"count": map[string]any{
				"nodes": len(resp.Nodes),
				"edges": len(resp.Edges),
			},
		})
	})

	mux.HandleFunc("/v1/memory/graph", handleGraph)
	mux.HandleFunc("/v1/memory/graph/", handleGraph)

	mux.HandleFunc("/v1/quality/report", requireAuth("read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		if deps.Quality == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "quality service unavailable"})
			return
		}
		report, err := deps.Quality.Report(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "quality report unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"report": report})
	}))

	mux.HandleFunc("/v1/quality/metrics", requireAuth("read", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		if deps.Quality == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "quality service unavailable"})
			return
		}
		metrics, err := deps.Quality.Metrics(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "quality metrics unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"metrics": metrics})
	}))

	mux.HandleFunc("/v1/memory/", requireAuthDynamic(scopeForMemoryRoute, func(w http.ResponseWriter, r *http.Request) {
		if deps.Govern == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "govern service unavailable"})
			return
		}

		path := strings.TrimPrefix(r.URL.Path, "/v1/memory/")
		parts := strings.Split(path, "/")
		if len(parts) == 1 && strings.TrimSpace(parts[0]) != "" {
			if r.Method != http.MethodGet {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
				return
			}
			objectID := parts[0]
			obj, err := deps.Govern.Get(r.Context(), objectID)
			if err != nil {
				status := http.StatusBadRequest
				if strings.Contains(strings.ToLower(err.Error()), "not found") {
					status = http.StatusNotFound
				}
				writeJSON(w, status, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"memory": obj})
			return
		}
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
			return
		}
		objectID := parts[0]
		action := parts[1]

		switch action {
		case "history":
			if r.Method != http.MethodGet {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
				return
			}
			limit, ok := parseIntQuery(strings.TrimSpace(r.URL.Query().Get("limit")), 50)
			if !ok {
				writeInvalidQueryParam(w, "limit")
				return
			}
			before, ok := parseIntQuery(strings.TrimSpace(r.URL.Query().Get("before")), 0)
			if !ok {
				writeInvalidQueryParam(w, "before")
				return
			}
			action := strings.TrimSpace(r.URL.Query().Get("action"))
			events, err := deps.Govern.History(r.Context(), objectID, contracts.MemoryHistoryRequest{Action: action, Before: before, Limit: limit})
			if err != nil {
				status := http.StatusBadRequest
				if strings.Contains(strings.ToLower(err.Error()), "not found") {
					status = http.StatusNotFound
				}
				writeJSON(w, status, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"object_id": objectID,
				"count":     len(events),
				"events":    events,
				"filters":   map[string]any{"action": action, "before": before, "limit": limit},
			})
		case "correct":
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
				return
			}
			var req contracts.MemoryCorrectRequest
			if err := decodeJSONBody(w, r, deps.MaxBodyBytes, &req); err != nil {
				writeJSON(w, statusForDecodeError(err), map[string]any{"error": messageForDecodeError(err)})
				return
			}
			obj, err := deps.Govern.Correct(r.Context(), objectID, req)
			if err != nil {
				status := http.StatusBadRequest
				if strings.Contains(strings.ToLower(err.Error()), "not found") {
					status = http.StatusNotFound
				}
				writeJSON(w, status, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "memory": obj})
		case "deprecate":
			if r.Method != http.MethodPost {
				writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
				return
			}
			var req contracts.MemoryDeprecateRequest
			if err := decodeJSONBody(w, r, deps.MaxBodyBytes, &req); err != nil {
				writeJSON(w, statusForDecodeError(err), map[string]any{"error": messageForDecodeError(err)})
				return
			}
			obj, err := deps.Govern.Deprecate(r.Context(), objectID, req)
			if err != nil {
				status := http.StatusBadRequest
				if strings.Contains(strings.ToLower(err.Error()), "not found") {
					status = http.StatusNotFound
				}
				writeJSON(w, status, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "memory": obj})
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		}
	}))
}

func scopeForMemoryRoute(r *http.Request) string {
	path := strings.TrimPrefix(r.URL.Path, "/v1/memory/")
	parts := strings.Split(path, "/")
	if r.Method == http.MethodGet {
		return "read"
	}
	if len(parts) == 2 {
		switch parts[1] {
		case "correct", "deprecate":
			return "write"
		}
	}
	return "admin"
}

func authorized(r *http.Request, apiKey string, apiKeys []config.APIKeyConfig, requiredScope string) bool {
	if strings.TrimSpace(apiKey) == "" && len(apiKeys) == 0 {
		return true
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return false
	}
	got := strings.TrimSpace(auth[len("Bearer "):])
	if strings.TrimSpace(apiKey) != "" && subtle.ConstantTimeCompare([]byte(got), []byte(apiKey)) == 1 {
		return true // legacy api_key is admin-compatible.
	}
	for _, key := range apiKeys {
		if subtle.ConstantTimeCompare([]byte(got), []byte(strings.TrimSpace(key.Token))) == 1 && scopeAllowed(key.Scopes, requiredScope) {
			return true
		}
	}
	return false
}

func scopeAllowed(scopes []string, required string) bool {
	required = strings.ToLower(strings.TrimSpace(required))
	for _, scope := range scopes {
		switch strings.ToLower(strings.TrimSpace(scope)) {
		case "admin":
			return true
		case required:
			return true
		}
	}
	return false
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	if maxBytes <= 0 {
		maxBytes = 1 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain a single JSON value")
	}
	return nil
}

func statusForDecodeError(err error) int {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}

func messageForDecodeError(err error) string {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return "request body too large"
	}
	return "invalid JSON body"
}

func parseBoolQuery(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// parseIntQuery parses an optional integer query parameter. If raw is empty,
// def is returned with ok=true. If raw is non-empty but cannot be parsed as
// an integer, ok=false is returned so callers can respond with 400 instead
// of silently falling back to a default (kept consistent with the strict
// single-JSON-value body decoding used elsewhere in this package).
func parseIntQuery(raw string, def int) (int, bool) {
	if strings.TrimSpace(raw) == "" {
		return def, true
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, false
	}
	return v, true
}

// parseFloatQuery parses an optional float query parameter with the same
// fail-closed semantics as parseIntQuery.
func parseFloatQuery(raw string, def float64) (float64, bool) {
	if strings.TrimSpace(raw) == "" {
		return def, true
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func writeInvalidQueryParam(w http.ResponseWriter, name string) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("invalid query parameter: %s", name)})
}

func writeJSON(w http.ResponseWriter, status int, payload map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writePrometheusMetrics(w http.ResponseWriter, metrics quality.Snapshot) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = fmt.Fprintf(w, "# HELP rmem_events_total Total ingested events.\n")
	_, _ = fmt.Fprintf(w, "# TYPE rmem_events_total gauge\nrmem_events_total %d\n", metrics.EventCount)
	_, _ = fmt.Fprintf(w, "# HELP rmem_memory_objects_total Total memory objects.\n")
	_, _ = fmt.Fprintf(w, "# TYPE rmem_memory_objects_total gauge\nrmem_memory_objects_total %d\n", metrics.MemoryObjectCount)
	_, _ = fmt.Fprintf(w, "# HELP rmem_corrections_total Total memory corrections.\n")
	_, _ = fmt.Fprintf(w, "# TYPE rmem_corrections_total gauge\nrmem_corrections_total %d\n", metrics.CorrectionCount)
	_, _ = fmt.Fprintf(w, "# HELP rmem_deprecations_total Total memory deprecations.\n")
	_, _ = fmt.Fprintf(w, "# TYPE rmem_deprecations_total gauge\nrmem_deprecations_total %d\n", metrics.DeprecationCount)
	if metrics.IngestionLagSeconds != nil {
		_, _ = fmt.Fprintf(w, "# HELP rmem_ingestion_lag_seconds Current ingestion lag in seconds.\n")
		_, _ = fmt.Fprintf(w, "# TYPE rmem_ingestion_lag_seconds gauge\nrmem_ingestion_lag_seconds %d\n", *metrics.IngestionLagSeconds)
	}
	if exposition, err := telemetry.GatherPrometheusText(); err == nil {
		_, _ = fmt.Fprintln(w)
		_, _ = fmt.Fprint(w, exposition)
	}
}
