package sqlite

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// EmbeddingCacheEntry mirrors one row of the embedding_cache table (see
// internal/migrations/0011_embedding_cache.sql). It records the content
// hash that was embedded/upserted for an object_id and the deterministic
// Qdrant point_id that content hash produced, so reindex can decide whether
// re-embedding is necessary.
type EmbeddingCacheEntry struct {
	ObjectID    string
	ContentHash string
	PointID     string
	VectorSize  int
	UpdatedAt   string
}

// GetEmbeddingCache loads all cached embedding entries into a map keyed by
// object_id, for fast lookup during a reindex pass.
func (s *Store) GetEmbeddingCache(ctx context.Context) (map[string]EmbeddingCacheEntry, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("sqlite store is not initialized")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT object_id, content_hash, point_id, vector_size, updated_at
		FROM embedding_cache
	`)
	if err != nil {
		return nil, fmt.Errorf("list embedding cache: %w", err)
	}
	defer rows.Close()

	out := make(map[string]EmbeddingCacheEntry)
	for rows.Next() {
		var entry EmbeddingCacheEntry
		if err := rows.Scan(&entry.ObjectID, &entry.ContentHash, &entry.PointID, &entry.VectorSize, &entry.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan embedding cache row: %w", err)
		}
		out[entry.ObjectID] = entry
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate embedding cache: %w", err)
	}
	return out, nil
}

// UpsertEmbeddingCache records (or updates) the content hash and point id
// that were embedded/upserted for a batch of object_ids in a single
// transaction, so a repeat reindex run can skip unchanged objects.
func (s *Store) UpsertEmbeddingCache(ctx context.Context, entries []EmbeddingCacheEntry) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("sqlite store is not initialized")
	}
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin embedding cache tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO embedding_cache (object_id, content_hash, point_id, vector_size, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(object_id) DO UPDATE SET
			content_hash = excluded.content_hash,
			point_id = excluded.point_id,
			vector_size = excluded.vector_size,
			updated_at = excluded.updated_at
	`)
	if err != nil {
		return fmt.Errorf("prepare embedding cache upsert: %w", err)
	}
	defer stmt.Close()

	now := time.Now().UTC().Format(time.RFC3339)
	for _, entry := range entries {
		updatedAt := strings.TrimSpace(entry.UpdatedAt)
		if updatedAt == "" {
			updatedAt = now
		}
		if _, err := stmt.ExecContext(ctx, entry.ObjectID, entry.ContentHash, entry.PointID, entry.VectorSize, updatedAt); err != nil {
			return fmt.Errorf("upsert embedding cache entry %s: %w", entry.ObjectID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit embedding cache tx: %w", err)
	}
	return nil
}
