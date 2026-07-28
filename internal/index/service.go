package index

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"

	"github.com/ralleh-ai/ralleh-memory/internal/citations"
	"github.com/ralleh-ai/ralleh-memory/internal/embedding"
	"github.com/ralleh-ai/ralleh-memory/internal/longterm"
	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
	"github.com/ralleh-ai/ralleh-memory/internal/storage/qdrant"
)

// DefaultBatchSize is the default number of memory objects embedded and
// upserted per IndexMemories batch when the caller does not specify one.
const DefaultBatchSize = 64

// DefaultEmbedConcurrency is the default number of concurrent EmbedContext
// calls IndexMemories issues within a batch. HTTP embedding providers
// (Ollama/OpenAI-compatible) generally do not expose a true multi-input
// batch-embedding endpoint in the minimal API surface this client targets,
// so "batched" for those providers means pipelining several concurrent
// single-item EmbedContext calls per Qdrant upsert batch rather than one
// HTTP round trip carrying many texts. The HashProvider embeds locally
// (no network call) so concurrency there only reduces CPU-bound overhead.
const DefaultEmbedConcurrency = 8

// ContentHash returns the sha256 hex digest of the exact text that would be
// embedded for obj (see memoryText). EmbeddingCache implementations key
// cached entries on this hash so unchanged memory content is not
// re-embedded/re-upserted on repeat reindex runs.
func ContentHash(obj models.MemoryObject) string {
	sum := sha256.Sum256([]byte(memoryText(obj)))
	return hex.EncodeToString(sum[:])
}

// EmbeddingCacheEntry is the minimal information IndexMemories needs to
// decide whether an object's current content has already been embedded and
// upserted into the vector store.
type EmbeddingCacheEntry struct {
	ContentHash string
	PointID     string
	VectorSize  int
}

// EmbeddingCache is implemented by a persistence layer (e.g. the sqlite
// embedding_cache table) that lets IndexMemories skip re-embedding/
// re-upserting memory objects whose content hash has not changed since the
// last successful index run.
type EmbeddingCache interface {
	// Get returns the cached entries for the given object IDs, keyed by
	// object_id. Missing entries are simply absent from the returned map.
	Get(ctx context.Context, objectIDs []string) (map[string]EmbeddingCacheEntry, error)
	// Put records the entries that were embedded/upserted in this run.
	Put(ctx context.Context, entries map[string]EmbeddingCacheEntry) error
}

// IndexMemoriesStats summarizes the outcome of a batched IndexMemories call,
// primarily so callers (rmemctl reindex) can report cache-hit savings.
type IndexMemoriesStats struct {
	Total    int
	Skipped  int
	Embedded int
}

type Embedder interface {
	Embed(text string) []float32
}

// embedderCtx is implemented by real embedding providers that can propagate
// context and surface network/decoding errors, instead of silently returning
// an empty vector on failure (see embedding.OllamaProvider / OpenAICompatibleProvider).
type embedderCtx interface {
	EmbedContext(ctx context.Context, text string) ([]float32, error)
}

// hashFallbackDetector is implemented by embedding providers that can report
// whether they are the degraded hash-based fallback (as opposed to a real
// semantic embedding model). See embedding.HashProvider.
type hashFallbackDetector interface {
	IsHashFallback() bool
}

type Service struct {
	vectors    longterm.Store
	embedder   Embedder
	vectorSize int
	isHashOnly bool
}

func NewService(vectors longterm.Store, embedder Embedder, vectorSize int) *Service {
	if vectorSize <= 0 {
		vectorSize = embedding.HashVectorSize
	}
	isHashOnly := false
	if d, ok := embedder.(hashFallbackDetector); ok {
		isHashOnly = d.IsHashFallback()
	}
	return &Service{vectors: vectors, embedder: embedder, vectorSize: vectorSize, isHashOnly: isHashOnly}
}

// UsesHashFallback reports whether this index service's embedder is the
// degraded hash-based fallback rather than a real semantic embedding model.
func (s *Service) UsesHashFallback() bool {
	return s != nil && s.isHashOnly
}

// RetrievalSourceLabel returns the retrieval_source value that accurately
// reflects the backing store and embedder. It never claims "semantic" when
// the hash fallback embedder is in use.
func (s *Service) RetrievalSourceLabel(storeLabel string) string {
	if s.UsesHashFallback() {
		return storeLabel + "_hash_fallback"
	}
	return storeLabel
}

func (s *Service) Ensure(ctx context.Context) error {
	if s == nil || s.vectors == nil {
		return fmt.Errorf("index service is not initialized")
	}
	return s.vectors.EnsureCollection(ctx, s.vectorSize)
}

func (s *Service) IndexMemory(ctx context.Context, obj models.MemoryObject) error {
	if s == nil || s.vectors == nil || s.embedder == nil {
		return nil
	}
	vector, err := s.embed(ctx, memoryText(obj))
	if err != nil {
		return fmt.Errorf("embed memory object %s: %w", obj.ObjectID, err)
	}
	return s.vectors.Upsert(ctx, []qdrant.Point{pointForObject(obj, vector)})
}

func pointForObject(obj models.MemoryObject, vector []float32) qdrant.Point {
	return qdrant.Point{
		ID:     qdrant.PointID(obj.ObjectID),
		Vector: vector,
		Payload: map[string]any{
			"object_id":       obj.ObjectID,
			"type":            obj.Type,
			"schema_version":  obj.SchemaVer,
			"content":         obj.Content,
			"source_refs":     obj.SourceRefs,
			"confidence":      obj.Confidence,
			"classification":  obj.Classification,
			"scope":           obj.Scope,
			"visibility":      obj.Visibility,
			"agent":           obj.Agent,
			"workspace":       obj.Workspace,
			"importance":      obj.Importance,
			"ttl_seconds":     obj.TTLSeconds,
			"promoted_at":     obj.PromotedAt,
			"provenance_hash": obj.ProvenanceHash,
			"status":          obj.Status,
			"created_at":      obj.CreatedAt,
			"updated_at":      obj.UpdatedAt,
		},
	}
}

// IndexMemories embeds and upserts multiple memory objects in batches
// instead of one HTTP round-trip per object. If cache is non-nil, objects
// whose current content hash (see ContentHash) matches a previously cached
// entry for the same point ID and vector size are skipped entirely (no
// embed call, no upsert); only new or changed objects are processed. Each
// batch of up to batchSize newly-embedded objects is upserted to the vector
// store in a single Upsert call. Within a batch, embedding calls run with
// up to DefaultEmbedConcurrency goroutines in flight; for HTTP-backed
// providers this pipelines concurrent single-item requests since the
// minimal Ollama/OpenAI-compatible embeddings endpoints this client targets
// do not expose a multi-text batch-embedding request shape. The local
// HashProvider embeds synchronously in-process, so concurrency there only
// overlaps CPU-bound hashing work.
func (s *Service) IndexMemories(ctx context.Context, objects []models.MemoryObject, cache EmbeddingCache, batchSize int) (IndexMemoriesStats, error) {
	stats := IndexMemoriesStats{Total: len(objects)}
	if s == nil || s.vectors == nil || s.embedder == nil || len(objects) == 0 {
		return stats, nil
	}
	if batchSize <= 0 {
		batchSize = DefaultBatchSize
	}

	var cached map[string]EmbeddingCacheEntry
	if cache != nil {
		ids := make([]string, 0, len(objects))
		for _, obj := range objects {
			ids = append(ids, obj.ObjectID)
		}
		var err error
		cached, err = cache.Get(ctx, ids)
		if err != nil {
			return stats, fmt.Errorf("load embedding cache: %w", err)
		}
	}

	// Filter to objects that actually need (re-)embedding.
	pending := make([]models.MemoryObject, 0, len(objects))
	pendingHash := make(map[string]string, len(objects))
	for _, obj := range objects {
		hash := ContentHash(obj)
		if entry, ok := cached[obj.ObjectID]; ok && entry.ContentHash == hash && entry.PointID == string(qdrant.PointID(obj.ObjectID)) && entry.VectorSize == s.vectorSize {
			stats.Skipped++
			continue
		}
		pending = append(pending, obj)
		pendingHash[obj.ObjectID] = hash
	}
	stats.Embedded = len(pending)

	for start := 0; start < len(pending); start += batchSize {
		end := start + batchSize
		if end > len(pending) {
			end = len(pending)
		}
		batch := pending[start:end]

		points := make([]qdrant.Point, len(batch))
		errs := make([]error, len(batch))

		concurrency := DefaultEmbedConcurrency
		if concurrency > len(batch) {
			concurrency = len(batch)
		}
		sem := make(chan struct{}, concurrency)
		var wg sync.WaitGroup
		for i, obj := range batch {
			i, obj := i, obj
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				vector, err := s.embed(ctx, memoryText(obj))
				if err != nil {
					errs[i] = fmt.Errorf("embed memory object %s: %w", obj.ObjectID, err)
					return
				}
				points[i] = pointForObject(obj, vector)
			}()
		}
		wg.Wait()

		for _, err := range errs {
			if err != nil {
				return stats, err
			}
		}

		if err := s.vectors.Upsert(ctx, points); err != nil {
			return stats, fmt.Errorf("batch upsert %d points: %w", len(points), err)
		}

		if cache != nil {
			newEntries := make(map[string]EmbeddingCacheEntry, len(batch))
			for _, obj := range batch {
				newEntries[obj.ObjectID] = EmbeddingCacheEntry{
					ContentHash: pendingHash[obj.ObjectID],
					PointID:     string(qdrant.PointID(obj.ObjectID)),
					VectorSize:  s.vectorSize,
				}
			}
			if err := cache.Put(ctx, newEntries); err != nil {
				return stats, fmt.Errorf("persist embedding cache: %w", err)
			}
		}
	}

	return stats, nil
}

func (s *Service) SearchSemantic(ctx context.Context, q retrieve.Query) ([]retrieve.SearchResult, error) {
	if s == nil || s.vectors == nil || s.embedder == nil || q.Text == "" {
		return nil, nil
	}
	limit := q.Limit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	filter := qdrantFilter(q)
	queryVec, err := s.embed(ctx, q.Text)
	if err != nil {
		return nil, fmt.Errorf("embed search query: %w", err)
	}
	results, err := s.vectors.Search(ctx, queryVec, limit, filter)
	if err != nil {
		return nil, err
	}
	out := make([]retrieve.SearchResult, 0, len(results))
	for _, result := range results {
		payload := result.Payload
		objID := asString(payload["object_id"])
		sourceRefs := asStringSlice(payload["source_refs"])
		citationsList := make([]map[string]any, 0, len(sourceRefs)+1)
		if objID != "" {
			citationsList = append(citationsList, citations.Make("memory_object", "memory_objects/"+objID))
		}
		for _, ref := range sourceRefs {
			citationsList = append(citationsList, citations.Make("source_ref", ref))
		}
		payload["rank_score"] = result.Score
		if s.UsesHashFallback() {
			payload["semantic_score"] = nil
			payload["lexical_hash_score"] = result.Score
			payload["retrieval_source"] = s.RetrievalSourceLabel("vector_store")
		} else {
			payload["semantic_score"] = result.Score
			payload["retrieval_source"] = s.RetrievalSourceLabel("qdrant")
		}
		payload["citations"] = citationsList
		out = append(out, payload)
	}
	return out, nil
}

func memoryText(obj models.MemoryObject) string {
	return obj.Type + " " + obj.Classification + " " + obj.Scope + " " + obj.Content
}

// embed calls the configured embedder, preferring the context-aware/error-
// surfacing path for real providers. HashProvider (and any embedder not
// implementing embedderCtx) falls back to the plain Embed method, which
// cannot fail.
func (s *Service) embed(ctx context.Context, text string) ([]float32, error) {
	if ctxEmbedder, ok := s.embedder.(embedderCtx); ok {
		return ctxEmbedder.EmbedContext(ctx, text)
	}
	return s.embedder.Embed(text), nil
}

func qdrantFilter(q retrieve.Query) map[string]any {
	must := make([]map[string]any, 0)
	if q.Status != "" {
		must = append(must, matchFilter("status", q.Status))
	}
	if q.MinConfidence > 0 {
		must = append(must, map[string]any{"key": "confidence", "range": map[string]any{"gte": q.MinConfidence}})
	}
	if q.Agent != "" {
		must = append(must, matchFilter("agent", q.Agent))
	}
	if q.Workspace != "" {
		must = append(must, matchFilter("workspace", q.Workspace))
	}
	if len(must) == 0 {
		return nil
	}
	return map[string]any{"must": must}
}

func matchFilter(key, value string) map[string]any {
	return map[string]any{"key": key, "match": map[string]any{"value": value}}
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asStringSlice(v any) []string {
	switch typed := v.(type) {
	case []string:
		return typed
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return []string{}
	}
}
