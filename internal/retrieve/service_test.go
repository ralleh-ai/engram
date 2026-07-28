package retrieve

import (
	"context"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
)

type fakeMemorySearcher struct {
	results    []map[string]any
	nextCursor string
	byID       map[string]models.MemoryObject
	graph      GraphResponse
}

func (f fakeMemorySearcher) SearchMemoryObjects(ctx context.Context, q Query) ([]map[string]any, string, error) {
	_ = ctx
	_ = q
	return f.results, f.nextCursor, nil
}

func (f fakeMemorySearcher) GetMemoryObject(ctx context.Context, objectID string) (models.MemoryObject, error) {
	_ = ctx
	if obj, ok := f.byID[objectID]; ok {
		return obj, nil
	}
	return models.MemoryObject{}, context.Canceled
}

func (f fakeMemorySearcher) Graph(ctx context.Context, objectID string, depth, limit int) (GraphResponse, error) {
	_ = ctx
	_ = objectID
	_ = depth
	_ = limit
	return f.graph, nil
}

type fakeSemanticSearcher struct {
	results []map[string]any
}

func (f fakeSemanticSearcher) SearchSemantic(ctx context.Context, q Query) ([]map[string]any, error) {
	_ = ctx
	_ = q
	return f.results, nil
}

type fakeEventSearcher struct {
	results []map[string]any
}

func (f fakeEventSearcher) SearchEvents(ctx context.Context, query string, limit int) ([]map[string]any, error) {
	_ = ctx
	_ = query
	if limit < len(f.results) {
		return f.results[:limit], nil
	}
	return f.results, nil
}

type fakeLatencyRecorder struct {
	count int
	last  time.Duration
}

func (f *fakeLatencyRecorder) RecordLatency(_ context.Context, _ string, latency time.Duration) {
	f.count++
	f.last = latency
}

func TestSearchDeduplicatesSemanticAndSQLiteMemory(t *testing.T) {
	svc := NewService(
		fakeMemorySearcher{results: []map[string]any{{"object_id": "mem-1", "content": "sqlite duplicate"}, {"object_id": "mem-2", "content": "sqlite unique"}}},
		nil,
		fakeSemanticSearcher{results: []map[string]any{{"object_id": "mem-1", "content": "semantic hit", "retrieval_source": "qdrant", "rank_score": 0.9}}},
	)
	resp, err := svc.Search(context.Background(), Query{Text: "semantic", Limit: 5})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(resp.Results) != 2 {
		t.Fatalf("expected semantic mem-1 plus sqlite mem-2, got %d: %+v", len(resp.Results), resp.Results)
	}
	if resp.Results[0]["retrieval_source"] != "qdrant" {
		t.Fatalf("expected qdrant result first, got %+v", resp.Results[0])
	}
}

func TestSearchIncludesEventsAndScores(t *testing.T) {
	svc := NewService(
		fakeMemorySearcher{results: []map[string]any{{
			"object_id":   "mem-1",
			"content":     "Use Go for Ralleh Memory",
			"status":      "accepted",
			"confidence":  0.9,
			"citations":   []map[string]any{{"kind": "memory_object", "path": "memory_objects/mem-1"}},
			"type":        "decision",
			"updated_at":  "2026-05-23T00:00:00Z",
			"source_refs": []string{"adr:0009"},
		}}, nextCursor: "5"},
		fakeEventSearcher{results: []map[string]any{{
			"event_id":       "evt-1",
			"event_type":     "task.completed",
			"environment_id": "client-a",
		}}},
	)

	resp, err := svc.Search(context.Background(), Query{Text: "go", Limit: 10, IncludeEvents: true})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(resp.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(resp.Results))
	}
	if resp.NextCursor != "5" {
		t.Fatalf("expected next cursor 5, got %s", resp.NextCursor)
	}
	if _, ok := resp.Results[0]["rank_score"]; !ok {
		t.Fatal("expected rank_score for memory result")
	}
	if src := resp.Results[1]["retrieval_source"]; src != "ingested_events" {
		t.Fatalf("expected ingested_events source, got %v", src)
	}
	if _, ok := resp.Results[1]["citations"]; !ok {
		t.Fatal("expected citations on event result")
	}
}

func TestSearchRecordsLatency(t *testing.T) {
	recorder := &fakeLatencyRecorder{}
	svc := NewService(fakeMemorySearcher{results: []map[string]any{}}, nil)
	svc.SetLatencyRecorder(recorder)

	if _, err := svc.Search(context.Background(), Query{Limit: 1}); err != nil {
		t.Fatalf("search: %v", err)
	}
	if recorder.count != 1 {
		t.Fatalf("expected one latency record, got %d", recorder.count)
	}
	if recorder.last < 0 {
		t.Fatalf("expected non-negative latency, got %v", recorder.last)
	}
}

func TestRelatedPrefersGraphNeighborsWhenAvailable(t *testing.T) {
	mem := fakeMemorySearcher{graph: GraphResponse{Nodes: []SearchResult{
		{"object_id": "mem-1", "content": "source"},
		{"object_id": "mem-2", "content": "neighbor"},
	}}}
	svc := NewService(mem, nil)

	resp, err := svc.Related(context.Background(), Query{ObjectID: "mem-1", Limit: 5})
	if err != nil {
		t.Fatalf("related: %v", err)
	}
	if len(resp.Results) != 1 {
		t.Fatalf("expected one graph neighbor, got %d", len(resp.Results))
	}
	if resp.Results[0]["object_id"] != "mem-2" {
		t.Fatalf("expected mem-2 related result, got %+v", resp.Results[0])
	}
	if resp.Results[0]["retrieval_source"] != "memory_graph_related" {
		t.Fatalf("expected memory_graph_related retrieval source, got %+v", resp.Results[0])
	}
}

func TestRelatedUsesObjectContextAndExcludesSelf(t *testing.T) {
	mem := fakeMemorySearcher{
		results: []map[string]any{
			{"object_id": "mem-1", "content": "original"},
			{"object_id": "mem-2", "content": "related"},
		},
		byID: map[string]models.MemoryObject{
			"mem-1": {ObjectID: "mem-1", Type: "decision", Classification: "product", Content: "Use Go", Agent: "alice", Workspace: "ws-1"},
		},
	}
	svc := NewService(mem, nil)

	resp, err := svc.Related(context.Background(), Query{ObjectID: "mem-1", Limit: 5})
	if err != nil {
		t.Fatalf("related: %v", err)
	}
	if len(resp.Results) != 1 {
		t.Fatalf("expected one related result, got %d", len(resp.Results))
	}
	if resp.Results[0]["object_id"] != "mem-2" {
		t.Fatalf("expected mem-2 related result, got %+v", resp.Results[0])
	}
	if resp.Results[0]["retrieval_source"] != "memory_related" {
		t.Fatalf("expected memory_related retrieval source, got %+v", resp.Results[0])
	}
}

func TestRelatedUsesGraphNeighborsWhenAvailable(t *testing.T) {
	mem := fakeMemorySearcher{
		graph: GraphResponse{Nodes: []map[string]any{{"object_id": "mem-1"}, {"object_id": "mem-9", "content": "via graph"}}},
	}
	svc := NewService(mem, nil)

	resp, err := svc.Related(context.Background(), Query{ObjectID: "mem-1", Limit: 5})
	if err != nil {
		t.Fatalf("related: %v", err)
	}
	if len(resp.Results) != 1 {
		t.Fatalf("expected one graph-related result, got %d", len(resp.Results))
	}
	if resp.Results[0]["retrieval_source"] != "memory_graph_related" {
		t.Fatalf("expected memory_graph_related retrieval source, got %+v", resp.Results[0])
	}
}

func TestGraphDelegatesToGraphStore(t *testing.T) {
	svc := NewService(fakeMemorySearcher{graph: GraphResponse{Nodes: []map[string]any{{"object_id": "mem-1"}}}}, nil)
	resp, err := svc.Graph(context.Background(), Query{ObjectID: "mem-1", Limit: 5}, 2)
	if err != nil {
		t.Fatalf("graph: %v", err)
	}
	if len(resp.Nodes) != 1 {
		t.Fatalf("expected one node, got %+v", resp)
	}
}

func TestConceptsAggregatesWithCitations(t *testing.T) {
	svc := NewService(fakeMemorySearcher{results: []map[string]any{
		{"object_id": "mem-1", "classification": "product", "type": "decision", "confidence": 0.9},
		{"object_id": "mem-2", "classification": "product", "type": "concept", "confidence": 0.8},
		{"object_id": "mem-3", "classification": "ops", "type": "concept", "confidence": 0.7},
	}}, nil)

	resp, err := svc.Concepts(context.Background(), Query{Limit: 1})
	if err != nil {
		t.Fatalf("concepts: %v", err)
	}
	if len(resp.Concepts) != 1 {
		t.Fatalf("expected one concept in first page, got %d", len(resp.Concepts))
	}
	if resp.Concepts[0]["concept"] != "product" {
		t.Fatalf("expected top concept product, got %+v", resp.Concepts[0])
	}
	if resp.NextCursor == "" {
		t.Fatalf("expected next cursor for concepts pagination")
	}
	if _, ok := resp.Concepts[0]["citations"].([]map[string]any); !ok {
		t.Fatalf("expected citations on concept result, got %T", resp.Concepts[0]["citations"])
	}
}

func TestGraphRequiresObjectID(t *testing.T) {
	svc := NewService(fakeMemorySearcher{}, nil)
	_, err := svc.Graph(context.Background(), Query{}, 1)
	if err == nil {
		t.Fatal("expected object_id validation error")
	}
}

func TestTimelineCombinesMemoryAndEvents(t *testing.T) {
	svc := NewService(
		fakeMemorySearcher{results: []map[string]any{{
			"object_id":  "mem-1",
			"updated_at": "2026-05-24T10:00:00Z",
			"content":    "memory item",
			"citations":  []map[string]any{{"kind": "memory_object", "path": "memory_objects/mem-1"}},
		}}},
		fakeEventSearcher{results: []map[string]any{{
			"event_id":       "evt-1",
			"event_type":     "task.completed",
			"environment_id": "env",
			"occurred_at":    "2026-05-24T11:00:00Z",
		}}},
	)

	resp, err := svc.Timeline(context.Background(), Query{Text: "task", Limit: 5, IncludeEvents: true}, "desc")
	if err != nil {
		t.Fatalf("timeline: %v", err)
	}
	if len(resp.Entries) != 2 {
		t.Fatalf("expected two timeline entries, got %d", len(resp.Entries))
	}
	if resp.Entries[0]["kind"] != "event" {
		t.Fatalf("expected event first by desc timestamp, got %+v", resp.Entries[0])
	}
	if _, ok := resp.Entries[0]["citations"]; !ok {
		t.Fatalf("expected event citations in timeline")
	}
}

// fakeReranker records the query/candidates it was called with and returns a
// configurable reordered slice or error.
type fakeReranker struct {
	called   bool
	gotQuery string
	gotCount int
	reorder  func([]SearchResult) []SearchResult
	err      error
}

func (f *fakeReranker) Rerank(_ context.Context, query string, candidates []SearchResult) ([]SearchResult, error) {
	f.called = true
	f.gotQuery = query
	f.gotCount = len(candidates)
	if f.err != nil {
		return candidates, f.err
	}
	if f.reorder != nil {
		return f.reorder(candidates), nil
	}
	return candidates, nil
}

func TestSearchRerankChangesOrder(t *testing.T) {
	svc := NewService(
		fakeMemorySearcher{results: []map[string]any{
			{"object_id": "mem-1", "content": "first"},
			{"object_id": "mem-2", "content": "second"},
		}},
		nil,
	)
	reranker := &fakeReranker{
		reorder: func(in []SearchResult) []SearchResult {
			// Reverse order.
			out := make([]SearchResult, len(in))
			for i, r := range in {
				out[len(in)-1-i] = r
			}
			return out
		},
	}
	svc.SetReranker(reranker)

	resp, err := svc.Search(context.Background(), Query{Text: "find", Limit: 5})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !reranker.called {
		t.Fatalf("expected reranker to be called")
	}
	if reranker.gotQuery != "find" {
		t.Fatalf("expected query 'find', got %q", reranker.gotQuery)
	}
	if len(resp.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(resp.Results))
	}
	if resp.Results[0]["object_id"] != "mem-2" {
		t.Fatalf("expected reversed order (mem-2 first), got %v", resp.Results[0]["object_id"])
	}
	if resp.Results[0]["rank_source"] != "hybrid" {
		t.Fatalf("expected rank_source=hybrid on reranked result, got %v", resp.Results[0]["rank_source"])
	}
}

func TestSearchNoRerankerIsPassthrough(t *testing.T) {
	svc := NewService(
		fakeMemorySearcher{results: []map[string]any{
			{"object_id": "mem-1", "content": "first"},
			{"object_id": "mem-2", "content": "second"},
		}},
		nil,
	)
	// No SetReranker call: default no-op passthrough behavior.
	resp, err := svc.Search(context.Background(), Query{Text: "find", Limit: 5})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if resp.Results[0]["object_id"] != "mem-1" {
		t.Fatalf("expected original order preserved, got %v", resp.Results[0]["object_id"])
	}
	if _, ok := resp.Results[0]["rank_source"]; ok {
		t.Fatalf("expected no rank_source field when reranker is not configured, got %v", resp.Results[0]["rank_source"])
	}
}

func TestSearchRerankErrorDegradesGracefully(t *testing.T) {
	svc := NewService(
		fakeMemorySearcher{results: []map[string]any{
			{"object_id": "mem-1", "content": "first"},
			{"object_id": "mem-2", "content": "second"},
		}},
		nil,
	)
	reranker := &fakeReranker{err: context.DeadlineExceeded}
	svc.SetReranker(reranker)

	resp, err := svc.Search(context.Background(), Query{Text: "find", Limit: 5})
	if err != nil {
		t.Fatalf("expected search to succeed despite rerank failure, got err: %v", err)
	}
	if !reranker.called {
		t.Fatalf("expected reranker to be called")
	}
	if len(resp.Results) != 2 {
		t.Fatalf("expected 2 results (pre-rerank ordering preserved), got %d", len(resp.Results))
	}
	if resp.Results[0]["object_id"] != "mem-1" {
		t.Fatalf("expected pre-rerank order preserved on failure, got %v", resp.Results[0]["object_id"])
	}
	if resp.Results[0]["rank_source"] != "hybrid_degraded_rerank_failed" {
		t.Fatalf("expected degraded rank_source marker, got %v", resp.Results[0]["rank_source"])
	}
	if _, ok := resp.Results[0]["rerank_error"]; !ok {
		t.Fatalf("expected rerank_error diagnostic field on failure")
	}
}
