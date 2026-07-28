package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
)

// seedSearchCorpus populates a fresh store with n memory objects containing
// varied free-text content, for use by BenchmarkSearchMemoryObjects at
// different corpus sizes.
func seedSearchCorpus(b *testing.B, n int) *Store {
	b.Helper()
	ctx := context.Background()
	store, err := New(filepath.Join(b.TempDir(), fmt.Sprintf("search-bench-%d.sqlite", n)))
	if err != nil {
		b.Fatalf("new store: %v", err)
	}
	b.Cleanup(func() { _ = store.Close() })
	if err := store.ApplyMigrations(); err != nil {
		b.Fatalf("apply migrations: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	topics := []string{
		"deployment pipeline", "database migration", "vector search relevance",
		"rate limiter hardening", "hash chain integrity", "operator runbook",
		"quality SLO report", "worker retry backoff", "graph traversal depth",
		"promotion candidate scoring",
	}
	for i := 0; i < n; i++ {
		obj := models.MemoryObject{
			ObjectID:       fmt.Sprintf("search-bench-%06d", i),
			Type:           "fact",
			SchemaVer:      "v1",
			Content:        fmt.Sprintf("Note %d about %s and related operational considerations for the ralleh memory service", i, topics[i%len(topics)]),
			SourceRefs:     []string{"doc:search-benchmark"},
			Confidence:     0.8,
			Classification: "operations",
			Status:         models.MemoryStatusAccepted,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if _, err := store.CreateMemoryObject(ctx, obj, testEnv(fmt.Sprintf("mut-search-bench-%06d", i))); err != nil {
			b.Fatalf("create memory object: %v", err)
		}
	}
	return store
}

// BenchmarkSearchMemoryObjects measures free-text search latency at
// increasing corpus sizes. This exercises the FTS5-backed index added in
// Milestone 9.3 (replacing the prior leading-wildcard LIKE '%text%' scan);
// compare against a pre-FTS5 checkout of this file's history to see the
// before/after improvement at each size.
func BenchmarkSearchMemoryObjects(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		n := n
		b.Run(fmt.Sprintf("corpus_%d", n), func(b *testing.B) {
			store := seedSearchCorpus(b, n)
			ctx := context.Background()

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				results, _, err := store.SearchMemoryObjects(ctx, retrieve.Query{Text: "vector search relevance", Limit: 20})
				if err != nil {
					b.Fatalf("search failed: %v", err)
				}
				if len(results) == 0 {
					b.Fatalf("expected at least one search hit")
				}
			}
		})
	}
}
