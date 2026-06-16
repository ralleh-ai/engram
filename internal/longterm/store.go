package longterm

import (
	"context"

	"github.com/ralleh-ai/ralleh-memory/internal/storage/qdrant"
)

// Store is the long-term semantic storage abstraction used by index.Service.
// Implementations include qdrant and postgres+pgvector.
type Store interface {
	EnsureCollection(ctx context.Context, vectorSize int) error
	Upsert(ctx context.Context, points []qdrant.Point) error
	Search(ctx context.Context, vector []float32, limit int, filter map[string]any) ([]qdrant.SearchResult, error)
}
