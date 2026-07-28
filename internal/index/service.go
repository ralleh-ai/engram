package index

import (
	"context"
	"fmt"

	"github.com/ralleh-ai/ralleh-memory/internal/citations"
	"github.com/ralleh-ai/ralleh-memory/internal/embedding"
	"github.com/ralleh-ai/ralleh-memory/internal/longterm"
	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
	"github.com/ralleh-ai/ralleh-memory/internal/storage/qdrant"
)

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
	point := qdrant.Point{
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
	return s.vectors.Upsert(ctx, []qdrant.Point{point})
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
