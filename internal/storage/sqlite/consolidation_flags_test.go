package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

// TestApplyMigrationsCreatesConsolidationFlagsTable verifies that a fresh
// database gets the memory_consolidation_flags table (see
// internal/migrations/0012_memory_consolidation_flags.sql) after
// ApplyMigrations, and that UpsertConsolidationFlag/ConsolidationFlagCount
// round-trip correctly through it, including upsert-on-conflict semantics.
func TestApplyMigrationsCreatesConsolidationFlagsTable(t *testing.T) {
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	ctx := context.Background()

	// Fresh DB: no flags yet.
	count, err := store.ConsolidationFlagCount(ctx, "")
	if err != nil {
		t.Fatalf("count consolidation flags (empty): %v", err)
	}
	if count != 0 {
		t.Fatalf("expected zero flags on fresh db, got %d", count)
	}

	// Consolidation flags reference memory_objects via foreign keys, so
	// create the referenced objects first.
	env := contracts.MutationEnvelope{ActorID: "tester", MutationID: "mut-1", Signature: "sig-1"}
	objA := models.MemoryObject{ObjectID: "obj-a", Type: "fact", Content: "alpha content for dedup test", SourceRefs: []string{"doc:1"}, Confidence: 0.8, Classification: "operations"}
	objB := models.MemoryObject{ObjectID: "obj-b", Type: "fact", Content: "beta content for dedup test", SourceRefs: []string{"doc:2"}, Confidence: 0.7, Classification: "operations"}
	if err := objA.NormalizeAndValidate(time.Now().UTC()); err != nil {
		t.Fatalf("normalize obj-a: %v", err)
	}
	if err := objB.NormalizeAndValidate(time.Now().UTC()); err != nil {
		t.Fatalf("normalize obj-b: %v", err)
	}
	if _, err := store.CreateMemoryObject(ctx, objA, env); err != nil {
		t.Fatalf("create obj-a: %v", err)
	}
	envB := contracts.MutationEnvelope{ActorID: "tester", MutationID: "mut-2", Signature: "sig-2"}
	if _, err := store.CreateMemoryObject(ctx, objB, envB); err != nil {
		t.Fatalf("create obj-b: %v", err)
	}

	flag := models.ConsolidationFlag{
		ID:              "flag-duplicate-1",
		FlagType:        models.ConsolidationFlagDuplicate,
		PrimaryObjectID: "obj-a",
		RelatedObjectID: "obj-b",
		SimilarityScore: 0.9,
		Evidence:        map[string]any{"method": "jaccard_token_overlap"},
		Status:          models.ConsolidationFlagPendingReview,
		CreatedAt:       "2026-06-16T00:00:00Z",
		UpdatedAt:       "2026-06-16T00:00:00Z",
	}
	if err := store.UpsertConsolidationFlag(ctx, flag); err != nil {
		t.Fatalf("upsert consolidation flag: %v", err)
	}

	count, err = store.ConsolidationFlagCount(ctx, "")
	if err != nil {
		t.Fatalf("count consolidation flags: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 flag, got %d", count)
	}

	pendingCount, err := store.ConsolidationFlagCount(ctx, models.ConsolidationFlagPendingReview)
	if err != nil {
		t.Fatalf("count pending consolidation flags: %v", err)
	}
	if pendingCount != 1 {
		t.Fatalf("expected 1 pending_review flag, got %d", pendingCount)
	}

	// Re-upsert the same (flag_type, primary, related) pair: should
	// update in place, not create a second row.
	flag.SimilarityScore = 0.95
	if err := store.UpsertConsolidationFlag(ctx, flag); err != nil {
		t.Fatalf("re-upsert consolidation flag: %v", err)
	}
	count, err = store.ConsolidationFlagCount(ctx, "")
	if err != nil {
		t.Fatalf("count consolidation flags after re-upsert: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected still 1 flag after re-upsert (conflict update, not insert), got %d", count)
	}
}

func TestUpsertConsolidationFlagRequiresFields(t *testing.T) {
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	ctx := context.Background()
	if err := store.UpsertConsolidationFlag(ctx, models.ConsolidationFlag{}); err == nil {
		t.Fatal("expected error for empty consolidation flag")
	}
}
