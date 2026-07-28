package index

import (
	"context"
	"fmt"
	"testing"

	"github.com/ralleh-ai/ralleh-memory/internal/embedding"
	"github.com/ralleh-ai/ralleh-memory/internal/models"
)

// seedReindexCorpus builds n memory objects with varied content, for use by
// BenchmarkIndexMemoriesReindex at different corpus sizes. This exercises
// the batched-embed + batched-upsert + content-hash-cache path added for
// Milestone 10.4, without requiring a live Qdrant instance: fakeVectorStore
// implements the same qdrant.VectorStore-shaped interface Service.vectors
// expects, so IndexMemories' real batching/caching logic runs exactly as it
// would against Qdrant, only the network upsert call itself is faked.
func seedReindexCorpus(n int) []models.MemoryObject {
	topics := []string{
		"deployment pipeline", "database migration", "vector search relevance",
		"rate limiter hardening", "hash chain integrity", "operator runbook",
		"quality SLO report", "worker retry backoff", "graph traversal depth",
		"promotion candidate scoring",
	}
	objects := make([]models.MemoryObject, 0, n)
	for i := 0; i < n; i++ {
		objects = append(objects, testMemoryObject(
			fmt.Sprintf("reindex-bench-%06d", i),
			fmt.Sprintf("Note %d about %s and related operational considerations for the ralleh memory service", i, topics[i%len(topics)]),
		))
	}
	return objects
}

// BenchmarkIndexMemoriesReindex measures IndexMemories latency at
// increasing corpus sizes, both cold (no cache, everything re-embedded) and
// warm (cache pre-populated from a prior run, everything skipped except
// nothing changed). This approximates the real rmemctl reindex speedup:
// repeat reindex runs over an unchanged corpus should do effectively zero
// embedding/upsert work once the embedding_cache is warm.
func BenchmarkIndexMemoriesReindex(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		n := n
		objects := seedReindexCorpus(n)

		b.Run(fmt.Sprintf("cold_corpus_%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				vectors := &fakeVectorStore{}
				svc := NewService(vectors, embedding.NewHashProvider(16), 16)
				cache := newFakeEmbeddingCache()
				b.StartTimer()

				stats, err := svc.IndexMemories(context.Background(), objects, cache, DefaultBatchSize)
				if err != nil {
					b.Fatalf("index memories (cold): %v", err)
				}
				if stats.Embedded != n {
					b.Fatalf("expected all %d objects embedded on cold cache, got %d", n, stats.Embedded)
				}
			}
		})

		b.Run(fmt.Sprintf("warm_corpus_%d", n), func(b *testing.B) {
			// Warm the cache once, outside the timed loop, matching what a
			// second `rmemctl reindex` run over an unchanged corpus sees.
			vectors := &fakeVectorStore{}
			svc := NewService(vectors, embedding.NewHashProvider(16), 16)
			cache := newFakeEmbeddingCache()
			if _, err := svc.IndexMemories(context.Background(), objects, cache, DefaultBatchSize); err != nil {
				b.Fatalf("warm cache seed run: %v", err)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				stats, err := svc.IndexMemories(context.Background(), objects, cache, DefaultBatchSize)
				if err != nil {
					b.Fatalf("index memories (warm): %v", err)
				}
				if stats.Skipped != n {
					b.Fatalf("expected all %d objects skipped on warm cache, got %d skipped (embedded=%d)", n, stats.Skipped, stats.Embedded)
				}
			}
		})
	}
}
