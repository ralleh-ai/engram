package retrieve

import (
	"context"
	"fmt"
	"testing"
)

type benchMemorySearcher struct {
	results []SearchResult
}

func (m *benchMemorySearcher) SearchMemoryObjects(_ context.Context, _ Query) ([]SearchResult, string, error) {
	out := make([]SearchResult, len(m.results))
	copy(out, m.results)
	return out, "", nil
}

type benchEventSearcher struct{}

func (benchEventSearcher) SearchEvents(_ context.Context, _ string, _ int) ([]SearchResult, error) {
	return nil, nil
}

func BenchmarkServiceSearchLatency(b *testing.B) {
	results := make([]SearchResult, 0, 1000)
	for i := 0; i < cap(results); i++ {
		results = append(results, SearchResult{
			"object_id":     fmt.Sprintf("mem-%04d", i),
			"content":       "decision memory for retrieval benchmark",
			"confidence":    0.81,
			"importance":    0.78,
			"updated_at":    "2026-06-16T00:00:00Z",
			"retrieval_type": "memory",
		})
	}

	svc := NewService(&benchMemorySearcher{results: results}, benchEventSearcher{})
	q := Query{Text: "decision retrieval", Limit: 50}
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		resp, err := svc.Search(ctx, q)
		if err != nil {
			b.Fatalf("search failed: %v", err)
		}
		if len(resp.Results) == 0 {
			b.Fatalf("expected non-empty results")
		}
	}
}
