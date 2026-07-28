package sqlite

import (
	"context"
	"path/filepath"
	"testing"
)

// TestApplyMigrationsCreatesEmbeddingCacheTable verifies that a fresh
// database gets the embedding_cache table (see
// internal/migrations/0011_embedding_cache.sql) after ApplyMigrations, and
// that Get/Upsert round-trip correctly through it.
func TestApplyMigrationsCreatesEmbeddingCacheTable(t *testing.T) {
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	ctx := context.Background()

	// Fresh DB: no cached entries yet.
	entries, err := store.GetEmbeddingCache(ctx)
	if err != nil {
		t.Fatalf("get embedding cache (empty): %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no cached entries on fresh db, got %d", len(entries))
	}

	// Insert.
	if err := store.UpsertEmbeddingCache(ctx, []EmbeddingCacheEntry{
		{ObjectID: "mem-1", ContentHash: "hash-a", PointID: "mem-1", VectorSize: 16},
		{ObjectID: "mem-2", ContentHash: "hash-b", PointID: "mem-2", VectorSize: 16},
	}); err != nil {
		t.Fatalf("upsert embedding cache: %v", err)
	}

	entries, err = store.GetEmbeddingCache(ctx)
	if err != nil {
		t.Fatalf("get embedding cache: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 cached entries, got %d", len(entries))
	}
	if entries["mem-1"].ContentHash != "hash-a" {
		t.Fatalf("unexpected content hash for mem-1: %+v", entries["mem-1"])
	}

	// Update (same object_id, new hash) should overwrite, not duplicate.
	if err := store.UpsertEmbeddingCache(ctx, []EmbeddingCacheEntry{
		{ObjectID: "mem-1", ContentHash: "hash-a-updated", PointID: "mem-1", VectorSize: 16},
	}); err != nil {
		t.Fatalf("upsert embedding cache (update): %v", err)
	}

	entries, err = store.GetEmbeddingCache(ctx)
	if err != nil {
		t.Fatalf("get embedding cache (after update): %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected still 2 cached entries after update, got %d", len(entries))
	}
	if entries["mem-1"].ContentHash != "hash-a-updated" {
		t.Fatalf("expected updated content hash, got %+v", entries["mem-1"])
	}
}

func TestUpsertEmbeddingCacheEmptyIsNoop(t *testing.T) {
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	if err := store.UpsertEmbeddingCache(context.Background(), nil); err != nil {
		t.Fatalf("expected nil error for empty upsert, got %v", err)
	}
}
