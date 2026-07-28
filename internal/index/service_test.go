package index

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/embedding"
	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
	"github.com/ralleh-ai/ralleh-memory/internal/storage/qdrant"
)

type fakeVectorStore struct {
	ensured int
	upserts []qdrant.Point
	search  []qdrant.SearchResult
	filter  map[string]any
}

func (f *fakeVectorStore) EnsureCollection(context.Context, int) error {
	f.ensured++
	return nil
}

func (f *fakeVectorStore) Upsert(_ context.Context, points []qdrant.Point) error {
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
