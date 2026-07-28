package index

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/embedding"
	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
	"github.com/ralleh-ai/ralleh-memory/internal/storage/qdrant"
)

type fakeVectorStore struct {
	ensured     int
	upserts     []qdrant.Point
	upsertCalls int
	search      []qdrant.SearchResult
	filter      map[string]any
}

func (f *fakeVectorStore) EnsureCollection(context.Context, int) error {
	f.ensured++
	return nil
}

func (f *fakeVectorStore) Upsert(_ context.Context, points []qdrant.Point) error {
	f.upsertCalls++
	f.upserts = append(f.upserts, points...)
	return nil
}

func (f *fakeVectorStore) Search(_ context.Context, _ []float32, _ int, filter map[string]any) ([]qdrant.SearchResult, error) {
	f.filter = filter
	return f.search, nil
}

func TestServiceIndexMemory(t *testing.T) {
	vectors := &fakeVectorStore{}
	svc := NewService(vectors, embedding.NewHashProvider(16), 16)
	if err := svc.Ensure(context.Background()); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if vectors.ensured != 1 {
		t.Fatalf("expected ensure call")
	}
	obj := models.MemoryObject{ObjectID: "mem-1", Type: "decision", Content: "Use semantic search", SourceRefs: []string{"spec:index"}, Confidence: 0.8, Classification: "product"}
	if err := obj.NormalizeAndValidate(testNow()); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if err := svc.IndexMemory(context.Background(), obj); err != nil {
		t.Fatalf("index memory: %v", err)
	}
	if len(vectors.upserts) != 1 {
		t.Fatalf("expected one upsert, got %d", len(vectors.upserts))
	}
	if vectors.upserts[0].Payload["object_id"] != "mem-1" {
		t.Fatalf("unexpected payload: %+v", vectors.upserts[0].Payload)
	}
}

// fakeEmbeddingCache is an in-memory index.EmbeddingCache used to exercise
// IndexMemories' skip-unchanged-content behavior without a real database.
type fakeEmbeddingCache struct {
	entries map[string]EmbeddingCacheEntry
}

func newFakeEmbeddingCache() *fakeEmbeddingCache {
	return &fakeEmbeddingCache{entries: map[string]EmbeddingCacheEntry{}}
}

func (f *fakeEmbeddingCache) Get(_ context.Context, objectIDs []string) (map[string]EmbeddingCacheEntry, error) {
	out := make(map[string]EmbeddingCacheEntry, len(objectIDs))
	for _, id := range objectIDs {
		if entry, ok := f.entries[id]; ok {
			out[id] = entry
		}
	}
	return out, nil
}

func (f *fakeEmbeddingCache) Put(_ context.Context, entries map[string]EmbeddingCacheEntry) error {
	for id, entry := range entries {
		f.entries[id] = entry
	}
	return nil
}

func testMemoryObject(id, content string) models.MemoryObject {
	obj := models.MemoryObject{ObjectID: id, Type: "decision", Content: content, SourceRefs: []string{"spec:index"}, Confidence: 0.8, Classification: "product"}
	_ = obj.NormalizeAndValidate(testNow())
	return obj
}

func TestServiceIndexMemoriesBatchesAndUpsertsAll(t *testing.T) {
	vectors := &fakeVectorStore{}
	svc := NewService(vectors, embedding.NewHashProvider(16), 16)

	objects := make([]models.MemoryObject, 0, 10)
	for i := 0; i < 10; i++ {
		objects = append(objects, testMemoryObject(fmt.Sprintf("mem-%d", i), fmt.Sprintf("content %d", i)))
	}

	stats, err := svc.IndexMemories(context.Background(), objects, nil, 3)
	if err != nil {
		t.Fatalf("index memories: %v", err)
	}
	if stats.Total != 10 || stats.Embedded != 10 || stats.Skipped != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if len(vectors.upserts) != 10 {
		t.Fatalf("expected 10 total upserted points, got %d", len(vectors.upserts))
	}
	// batchSize=3 over 10 objects means 4 Upsert calls (3,3,3,1) rather
	// than one call per object.
	if vectors.upsertCalls != 4 {
		t.Fatalf("expected 4 batched upsert calls, got %d", vectors.upsertCalls)
	}
}

func TestServiceIndexMemoriesSkipsUnchangedCachedContent(t *testing.T) {
	vectors := &fakeVectorStore{}
	svc := NewService(vectors, embedding.NewHashProvider(16), 16)
	cache := newFakeEmbeddingCache()

	objects := []models.MemoryObject{
		testMemoryObject("mem-1", "alpha"),
		testMemoryObject("mem-2", "beta"),
	}

	// First run: cold cache, both objects embedded and upserted.
	stats, err := svc.IndexMemories(context.Background(), objects, cache, 10)
	if err != nil {
		t.Fatalf("index memories (cold): %v", err)
	}
	if stats.Embedded != 2 || stats.Skipped != 0 {
		t.Fatalf("unexpected cold-cache stats: %+v", stats)
	}

	// Second run, unchanged content: both objects skipped.
	vectors.upsertCalls = 0
	stats, err = svc.IndexMemories(context.Background(), objects, cache, 10)
	if err != nil {
		t.Fatalf("index memories (warm): %v", err)
	}
	if stats.Embedded != 0 || stats.Skipped != 2 {
		t.Fatalf("unexpected warm-cache stats: %+v", stats)
	}
	if vectors.upsertCalls != 0 {
		t.Fatalf("expected no upsert calls when cache is fully warm, got %d", vectors.upsertCalls)
	}

	// Change one object's content: only that one should be re-embedded.
	objects[0] = testMemoryObject("mem-1", "alpha-changed")
	stats, err = svc.IndexMemories(context.Background(), objects, cache, 10)
	if err != nil {
		t.Fatalf("index memories (partial change): %v", err)
	}
	if stats.Embedded != 1 || stats.Skipped != 1 {
		t.Fatalf("unexpected partial-change stats: %+v", stats)
	}
}

func TestServiceIndexMemoriesEmptyIsNoop(t *testing.T) {
	vectors := &fakeVectorStore{}
	svc := NewService(vectors, embedding.NewHashProvider(16), 16)
	stats, err := svc.IndexMemories(context.Background(), nil, nil, 0)
	if err != nil {
		t.Fatalf("index memories (empty): %v", err)
	}
	if stats.Total != 0 || stats.Embedded != 0 || stats.Skipped != 0 {
		t.Fatalf("expected zero stats for empty input, got %+v", stats)
	}
	if len(vectors.upserts) != 0 {
		t.Fatalf("expected no upserts for empty input")
	}
}

func TestServiceSearchSemantic(t *testing.T) {
	vectors := &fakeVectorStore{search: []qdrant.SearchResult{{
		ID:    qdrant.PointID("mem-1"),
		Score: 0.75,
		Payload: map[string]any{
			"object_id":   "mem-1",
			"content":     "Semantic search result",
			"source_refs": []any{"spec:index"},
			"confidence":  0.8,
			"status":      "accepted",
		},
	}}}
	svc := NewService(vectors, embedding.NewHashProvider(16), 16)
	results, err := svc.SearchSemantic(context.Background(), retrieve.Query{Text: "semantic", Status: "accepted", MinConfidence: 0.7, Agent: "agent-a", Workspace: "ws-a", Limit: 5})
	if err != nil {
		t.Fatalf("search semantic: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected one result, got %d", len(results))
	}
	if results[0]["retrieval_source"] != "vector_store_hash_fallback" {
		t.Fatalf("expected vector_store_hash_fallback retrieval source, got %+v", results[0])
	}
	if _, ok := results[0]["citations"].([]map[string]any); !ok {
		t.Fatalf("expected citations, got %T", results[0]["citations"])
	}
	if vectors.filter == nil {
		t.Fatalf("expected qdrant filter to be populated")
	}
}

// fakeSemanticEmbedder simulates a real (non-hash) semantic embedding
// provider that does not implement hashFallbackDetector.
type fakeSemanticEmbedder struct{}

func (fakeSemanticEmbedder) Embed(text string) []float32 { return make([]float32, 16) }

func TestHashProviderResultsNeverTaggedSemantic(t *testing.T) {
	vectors := &fakeVectorStore{search: []qdrant.SearchResult{{
		ID:      qdrant.PointID("mem-1"),
		Score:   0.5,
		Payload: map[string]any{"object_id": "mem-1", "content": "hashed bag of words"},
	}}}

	// Hash-fallback embedder: must never be tagged as semantic.
	hashSvc := NewService(vectors, embedding.NewHashProvider(16), 16)
	if !hashSvc.UsesHashFallback() {
		t.Fatalf("expected hash fallback to be detected")
	}
	hashResults, err := hashSvc.SearchSemantic(context.Background(), retrieve.Query{Text: "anything"})
	if err != nil {
		t.Fatalf("search semantic: %v", err)
	}
	for _, r := range hashResults {
		if src, _ := r["retrieval_source"].(string); strings.Contains(src, "semantic") {
			t.Fatalf("hash-provider result must never be tagged semantic, got retrieval_source=%q", src)
		}
		if src, _ := r["retrieval_source"].(string); !strings.Contains(src, "hash_fallback") {
			t.Fatalf("expected retrieval_source to disclose hash fallback, got %q", src)
		}
		if r["semantic_score"] != nil {
			t.Fatalf("hash-provider result must not set semantic_score, got %+v", r["semantic_score"])
		}
	}

	// Real (non-hash) embedder: allowed to be tagged with plain store label
	// (no "_hash_fallback" suffix), and semantic_score is populated.
	realSvc := NewService(vectors, fakeSemanticEmbedder{}, 16)
	if realSvc.UsesHashFallback() {
		t.Fatalf("real embedder must not be detected as hash fallback")
	}
	realResults, err := realSvc.SearchSemantic(context.Background(), retrieve.Query{Text: "anything"})
	if err != nil {
		t.Fatalf("search semantic: %v", err)
	}
	for _, r := range realResults {
		if src, _ := r["retrieval_source"].(string); strings.Contains(src, "hash_fallback") {
			t.Fatalf("real embedder result must not be tagged hash_fallback, got retrieval_source=%q", src)
		}
		if r["semantic_score"] == nil {
			t.Fatalf("real embedder result should populate semantic_score")
		}
	}
}

func testNow() time.Time { return time.Date(2026, 5, 23, 18, 30, 0, 0, time.UTC) }
