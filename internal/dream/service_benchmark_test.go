package dream

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

type benchDreamStore struct {
	items []models.MemoryObject
}

func (s *benchDreamStore) ListMemoryObjects(_ context.Context, _ int) ([]models.MemoryObject, error) {
	out := make([]models.MemoryObject, len(s.items))
	copy(out, s.items)
	return out, nil
}

func (s *benchDreamStore) CreateMemoryObject(_ context.Context, m models.MemoryObject, _ contracts.MutationEnvelope) (models.MemoryObject, error) {
	return m, nil
}

func (s *benchDreamStore) DeprecateMemoryObject(_ context.Context, objectID, _ string, _ contracts.MutationEnvelope) (models.MemoryObject, error) {
	return models.MemoryObject{ObjectID: objectID}, nil
}

func (s *benchDreamStore) UpsertMemoryRelationship(_ context.Context, _ models.MemoryRelationship, _ contracts.MutationEnvelope) (models.MemoryRelationship, error) {
	return models.MemoryRelationship{}, nil
}

func BenchmarkRunCycleDuration(b *testing.B) {
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	items := make([]models.MemoryObject, 0, 500)
	for i := 0; i < cap(items); i++ {
		items = append(items, models.MemoryObject{
			ObjectID:       fmt.Sprintf("mem-%04d", i),
			Type:           "decision",
			Content:        "Dream cycle benchmark content for clustering and synthesis",
			Classification: fmt.Sprintf("cluster-%02d", i%20),
			Status:         models.MemoryStatusAccepted,
			Confidence:     0.75,
			Importance:     0.7,
			CreatedAt:      now.Add(-24 * time.Hour).Format(time.RFC3339),
			UpdatedAt:      now.Add(-1 * time.Hour).Format(time.RFC3339),
			Workspace:      "w1",
		})
	}

	svc := NewService(&benchDreamStore{items: items})
	opts := Options{Now: now, Limit: len(items), ClusterMinSize: 3, StaleDays: 45, ApplyRetirement: false}
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		rep, err := svc.RunCycle(ctx, opts)
		if err != nil {
			b.Fatalf("run cycle failed: %v", err)
		}
		if rep.Scanned == 0 {
			b.Fatalf("expected scanned memories")
		}
	}
}
