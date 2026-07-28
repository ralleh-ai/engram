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

type fakeFlagStore struct {
	fakeStore
	flags []models.ConsolidationFlag
}

func (f *fakeFlagStore) UpsertConsolidationFlag(_ context.Context, flag models.ConsolidationFlag) error {
	for i, existing := range f.flags {
		if existing.FlagType == flag.FlagType && existing.PrimaryObjectID == flag.PrimaryObjectID && existing.RelatedObjectID == flag.RelatedObjectID {
			f.flags[i] = flag
			return nil
		}
	}
	f.flags = append(f.flags, flag)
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

func TestRunCycleWithFlagStoreCreatesDuplicateAndContradictionFlags(t *testing.T) {
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	fresh := now.AddDate(0, 0, -2).Format(time.RFC3339)

	store := &fakeFlagStore{fakeStore: fakeStore{items: []models.MemoryObject{
		{ObjectID: "dup-a", Type: "fact", Scope: "team-x", Content: "the deploy pipeline requires manual approval before production release", Classification: "ops", Status: models.MemoryStatusAccepted, Confidence: 0.85, Importance: 0.6, UpdatedAt: fresh, CreatedAt: fresh},
		{ObjectID: "dup-b", Type: "fact", Scope: "team-x", Content: "the deploy pipeline requires manual approval before production release", Classification: "ops", Status: models.MemoryStatusAccepted, Confidence: 0.8, Importance: 0.6, UpdatedAt: fresh, CreatedAt: fresh},
		{ObjectID: "contra-a", Type: "decision", Scope: "team-y", Content: "the api gateway rate limiter feature is enabled and actively enforced across every production region", Classification: "ops", Status: models.MemoryStatusAccepted, Confidence: 0.9, Importance: 0.6, UpdatedAt: fresh, CreatedAt: fresh},
		{ObjectID: "contra-b", Type: "decision", Scope: "team-y", Content: "the api gateway rate limiter is not enabled anywhere right now", Classification: "ops", Status: models.MemoryStatusAccepted, Confidence: 0.4, Importance: 0.6, UpdatedAt: fresh, CreatedAt: fresh},
	}}}
	idx := &fakeIndexer{}
	svc := NewService(store, idx)

	rep, err := svc.RunCycle(context.Background(), Options{Now: now, Limit: 100, ClusterMinSize: 100, StaleDays: 9999, ApplyRetirement: false})
	if err != nil {
		t.Fatalf("run cycle: %v", err)
	}
	if rep.FlagsCreated == 0 {
		t.Fatalf("expected at least one consolidation flag created, got report=%+v", rep)
	}
	if len(store.flags) != rep.FlagsCreated {
		t.Fatalf("expected %d persisted flags, store has %d", rep.FlagsCreated, len(store.flags))
	}

	var sawDuplicate, sawContradiction bool
	for _, f := range store.flags {
		switch f.FlagType {
		case models.ConsolidationFlagDuplicate:
			sawDuplicate = true
			if f.Status != models.ConsolidationFlagPendingReview {
				t.Fatalf("expected duplicate flag to start pending_review, got %q", f.Status)
			}
		case models.ConsolidationFlagContradiction:
			sawContradiction = true
		}
	}
	if !sawDuplicate {
		t.Fatalf("expected a duplicate flag for the near-identical dup-a/dup-b pair, flags=%+v", store.flags)
	}
	if !sawContradiction {
		t.Fatalf("expected a contradiction flag for the negated contra-a/contra-b pair, flags=%+v", store.flags)
	}
}

func TestRunCycleWithoutFlagStoreSupportSkipsFlaggingSilently(t *testing.T) {
	// fakeStore (not fakeFlagStore) does not implement consolidationFlagWriter;
	// RunCycle must not fail or panic, and FlagsCreated stays zero.
	now := time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)
	fresh := now.AddDate(0, 0, -2).Format(time.RFC3339)
	store := &fakeStore{items: []models.MemoryObject{
		{ObjectID: "dup-a", Type: "fact", Scope: "team-x", Content: "the deploy pipeline requires manual approval before production release", Classification: "ops", Status: models.MemoryStatusAccepted, Confidence: 0.85, Importance: 0.6, UpdatedAt: fresh, CreatedAt: fresh},
		{ObjectID: "dup-b", Type: "fact", Scope: "team-x", Content: "the deploy pipeline requires manual approval before production release", Classification: "ops", Status: models.MemoryStatusAccepted, Confidence: 0.8, Importance: 0.6, UpdatedAt: fresh, CreatedAt: fresh},
	}}
	svc := NewService(store, &fakeIndexer{})

	rep, err := svc.RunCycle(context.Background(), Options{Now: now, Limit: 100, ClusterMinSize: 100, StaleDays: 9999, ApplyRetirement: false})
	if err != nil {
		t.Fatalf("run cycle: %v", err)
	}
	if rep.FlagsCreated != 0 {
		t.Fatalf("expected zero flags created without flag store support, got %d", rep.FlagsCreated)
	}
}

func TestDetectDuplicatesAndContradictionsUnit(t *testing.T) {
	objs := []models.MemoryObject{
		{ObjectID: "d1", Type: "fact", Scope: "s1", Content: "the nightly backup job runs at midnight utc every day", Confidence: 0.8},
		{ObjectID: "d2", Type: "fact", Scope: "s1", Content: "the nightly backup job runs at midnight utc every day", Confidence: 0.75},
		{ObjectID: "u1", Type: "fact", Scope: "s1", Content: "completely unrelated content about a totally different topic entirely", Confidence: 0.5},
	}
	flags := detectDuplicatesAndContradictions(objs)
	if len(flags) != 1 {
		t.Fatalf("expected exactly 1 duplicate flag (d1/d2), got %d: %+v", len(flags), flags)
	}
	f := flags[0]
	if f.FlagType != models.ConsolidationFlagDuplicate {
		t.Fatalf("expected duplicate flag type, got %q", f.FlagType)
	}
	if f.PrimaryObjectID != "d1" || f.RelatedObjectID != "d2" {
		t.Fatalf("expected canonical pair ordering d1/d2, got %s/%s", f.PrimaryObjectID, f.RelatedObjectID)
	}
	if f.SimilarityScore < duplicateSimilarityThreshold {
		t.Fatalf("expected similarity score >= threshold, got %f", f.SimilarityScore)
	}
}

func TestDetectDuplicatesAndContradictionsSkipsShortContent(t *testing.T) {
	objs := []models.MemoryObject{
		{ObjectID: "short-a", Type: "fact", Scope: "s1", Content: "ok", Confidence: 0.5},
		{ObjectID: "short-b", Type: "fact", Scope: "s1", Content: "ok", Confidence: 0.5},
	}
	flags := detectDuplicatesAndContradictions(objs)
	if len(flags) != 0 {
		t.Fatalf("expected no flags for very short content below dedupMinTokens, got %+v", flags)
	}
}

func TestPersistFlagsCountsErrorsAndSkipsNilWriter(t *testing.T) {
	flags := []models.ConsolidationFlag{
		{ID: "f1", FlagType: models.ConsolidationFlagDuplicate, PrimaryObjectID: "a", RelatedObjectID: "b"},
	}
	created, errs := persistFlags(context.Background(), nil, flags, "2026-06-16T00:00:00Z")
	if created != 0 || len(errs) != 0 {
		t.Fatalf("expected no-op for nil writer, got created=%d errs=%v", created, errs)
	}

	fw := &fakeFlagStore{}
	created, errs = persistFlags(context.Background(), fw, flags, "2026-06-16T00:00:00Z")
	if created != 1 || len(errs) != 0 {
		t.Fatalf("expected 1 flag created with no errors, got created=%d errs=%v", created, errs)
	}
	if len(fw.flags) != 1 || fw.flags[0].CreatedAt != "2026-06-16T00:00:00Z" {
		t.Fatalf("unexpected persisted flag: %+v", fw.flags)
	}
}
