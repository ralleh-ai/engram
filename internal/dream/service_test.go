package dream

import (
	"context"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/workers"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

type fakeStore struct {
	items      []models.MemoryObject
	created    []models.MemoryObject
	deprecated []string
	relCount   int
}

func (f *fakeStore) ListMemoryObjects(_ context.Context, _ int) ([]models.MemoryObject, error) {
	return append([]models.MemoryObject(nil), f.items...), nil
}

func (f *fakeStore) CreateMemoryObject(_ context.Context, m models.MemoryObject, _ contracts.MutationEnvelope) (models.MemoryObject, error) {
	f.created = append(f.created, m)
	return m, nil
}

func (f *fakeStore) DeprecateMemoryObject(_ context.Context, objectID, _ string, _ contracts.MutationEnvelope) (models.MemoryObject, error) {
	f.deprecated = append(f.deprecated, objectID)
	return models.MemoryObject{ObjectID: objectID}, nil
}

func (f *fakeStore) UpsertMemoryRelationship(_ context.Context, _ models.MemoryRelationship, _ contracts.MutationEnvelope) (models.MemoryRelationship, error) {
	f.relCount++
	return models.MemoryRelationship{}, nil
}

type fakeIndexer struct{ indexed int }

func (f *fakeIndexer) IndexMemory(_ context.Context, _ models.MemoryObject) error {
	f.indexed++
	return nil
}

func TestRunCycleCreatesSummaryConceptRelationshipsAndRetires(t *testing.T) {
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -80).Format(time.RFC3339)
	fresh := now.AddDate(0, 0, -2).Format(time.RFC3339)

	store := &fakeStore{items: []models.MemoryObject{
		{ObjectID: "m1", Type: "decision", Content: "Adopt vector-based recall for agent memory search", Classification: "architecture", Status: models.MemoryStatusAccepted, Confidence: 0.9, Importance: 0.9, UpdatedAt: fresh, CreatedAt: fresh, Workspace: "w1"},
		{ObjectID: "m2", Type: "fact", Content: "Graph edges improve related lookup quality for object-centric recall", Classification: "architecture", Status: models.MemoryStatusAccepted, Confidence: 0.8, Importance: 0.7, UpdatedAt: fresh, CreatedAt: fresh, Workspace: "w1"},
		{ObjectID: "m3", Type: "conversation", Content: "ok", Classification: "architecture", Status: models.MemoryStatusAccepted, Confidence: 0.2, Importance: 0.2, UpdatedAt: old, CreatedAt: old, Workspace: "w1"},
	}}
	idx := &fakeIndexer{}
	svc := NewService(store, idx)

	rep, err := svc.RunCycle(context.Background(), Options{Now: now, Limit: 100, ClusterMinSize: 2, StaleDays: 45, ApplyRetirement: true})
	if err != nil {
		t.Fatalf("run cycle: %v", err)
	}
	if rep.SummariesCreated != 1 || rep.ConceptsCreated != 1 {
		t.Fatalf("unexpected dream creation report: %+v", rep)
	}
	if rep.RelationshipsUpsert == 0 {
		t.Fatalf("expected relationships to be upserted, got %+v", rep)
	}
	if rep.Retired != 1 || len(store.deprecated) != 1 || store.deprecated[0] != "m3" {
		t.Fatalf("expected stale memory retirement, got report=%+v deprecated=%v", rep, store.deprecated)
	}
	if idx.indexed != 2 {
		t.Fatalf("expected embedding refresh for generated objects, got %d", idx.indexed)
	}
}

func TestWorkerHandlerRunsCycle(t *testing.T) {
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{items: []models.MemoryObject{
		{ObjectID: "a1", Type: "decision", Content: "alpha concept for clustering", Classification: "ops", Status: models.MemoryStatusAccepted, Confidence: 0.8, Importance: 0.8, UpdatedAt: now.Format(time.RFC3339), CreatedAt: now.Format(time.RFC3339)},
		{ObjectID: "a2", Type: "fact", Content: "beta concept for clustering", Classification: "ops", Status: models.MemoryStatusAccepted, Confidence: 0.7, Importance: 0.7, UpdatedAt: now.Format(time.RFC3339), CreatedAt: now.Format(time.RFC3339)},
	}}
	svc := NewService(store)
	h := NewWorkerHandler(svc, Options{Now: now, Limit: 50, ClusterMinSize: 2, ApplyRetirement: false})
	if err := h(context.Background(), workers.Job{Type: JobTypeCycle}); err != nil {
		t.Fatalf("worker dream cycle: %v", err)
	}
	if len(store.created) == 0 {
		t.Fatal("expected dream worker to create synthesized memories")
	}
}
