package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
)

func BenchmarkGraphTraversal(b *testing.B) {
	ctx := context.Background()
	store, err := New(filepath.Join(b.TempDir(), "graph-bench.sqlite"))
	if err != nil {
		b.Fatalf("new store: %v", err)
	}
	b.Cleanup(func() { _ = store.Close() })
	if err := store.ApplyMigrations(); err != nil {
		b.Fatalf("apply migrations: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	for i := 0; i < 200; i++ {
		obj := models.MemoryObject{
			ObjectID:       fmt.Sprintf("mem-%03d", i),
			Type:           "fact",
			SchemaVer:      "v1",
			Content:        "graph traversal benchmark memory",
			SourceRefs:     []string{"doc:graph-benchmark"},
			Confidence:     0.8,
			Classification: "operations",
			Status:         models.MemoryStatusAccepted,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if _, err := store.CreateMemoryObject(ctx, obj, testEnv(fmt.Sprintf("mut-create-%03d", i))); err != nil {
			b.Fatalf("create memory object: %v", err)
		}
	}
	for i := 0; i < 800; i++ {
		src := fmt.Sprintf("mem-%03d", i%200)
		tgt := fmt.Sprintf("mem-%03d", (i+7)%200)
		rel := models.MemoryRelationship{SourceObjectID: src, Relation: models.RelationRelatesTo, TargetObjectID: tgt, Confidence: 0.7, SourceRefs: []string{"doc:graph-benchmark"}}
		if _, err := store.UpsertMemoryRelationship(ctx, rel, testEnv(fmt.Sprintf("mut-rel-%03d", i))); err != nil {
			b.Fatalf("upsert relationship: %v", err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		resp, err := store.Graph(ctx, "mem-000", 2, 200)
		if err != nil {
			b.Fatalf("graph query failed: %v", err)
		}
		if len(resp.Nodes) == 0 {
			b.Fatalf("expected graph nodes")
		}
	}
}
