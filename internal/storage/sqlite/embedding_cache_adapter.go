package sqlite

import (
	"context"

	"github.com/ralleh-ai/ralleh-memory/internal/index"
)

// EmbeddingCacheStore adapts *Store to the index.EmbeddingCache interface
// used by index.Service.IndexMemories, backed by the embedding_cache table
// (see internal/migrations/0011_embedding_cache.sql).
type EmbeddingCacheStore struct {
	store *Store
}

// NewEmbeddingCacheStore wraps store as an index.EmbeddingCache.
func NewEmbeddingCacheStore(store *Store) *EmbeddingCacheStore {
	return &EmbeddingCacheStore{store: store}
}

func (c *EmbeddingCacheStore) Get(ctx context.Context, objectIDs []string) (map[string]index.EmbeddingCacheEntry, error) {
	all, err := c.store.GetEmbeddingCache(ctx)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]struct{}, len(objectIDs))
	for _, id := range objectIDs {
		wanted[id] = struct{}{}
	}
	out := make(map[string]index.EmbeddingCacheEntry, len(objectIDs))
	for id, entry := range all {
		if _, ok := wanted[id]; !ok {
			continue
		}
		out[id] = index.EmbeddingCacheEntry{
			ContentHash: entry.ContentHash,
			PointID:     entry.PointID,
			VectorSize:  entry.VectorSize,
		}
	}
	return out, nil
}

func (c *EmbeddingCacheStore) Put(ctx context.Context, entries map[string]index.EmbeddingCacheEntry) error {
	if len(entries) == 0 {
		return nil
	}
	rows := make([]EmbeddingCacheEntry, 0, len(entries))
	for objectID, entry := range entries {
		rows = append(rows, EmbeddingCacheEntry{
			ObjectID:    objectID,
			ContentHash: entry.ContentHash,
			PointID:     entry.PointID,
			VectorSize:  entry.VectorSize,
		})
	}
	return c.store.UpsertEmbeddingCache(ctx, rows)
}
