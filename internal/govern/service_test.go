package govern

import (
	"context"
	"fmt"
	"testing"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

type fakeStore struct {
	obj models.MemoryObject
	rels []models.MemoryRelationship
}

func (f fakeStore) GetMemoryObject(ctx context.Context, objectID string) (models.MemoryObject, error) {
	_ = ctx
	if f.obj.ObjectID == "" || f.obj.ObjectID != objectID {
		return models.MemoryObject{}, fmt.Errorf("memory object not found: %s", objectID)
	}
	return f.obj, nil
}

func (f fakeStore) CorrectMemoryObject(ctx context.Context, objectID, content, reason string, sourceRefs []string, env contracts.MutationEnvelope) (models.MemoryObject, error) {
	_ = ctx
	_ = reason
	_ = sourceRefs
	_ = env
	obj := f.obj
	obj.ObjectID = objectID
	obj.Content = content
	return obj, nil
}

func (f fakeStore) DeprecateMemoryObject(ctx context.Context, objectID, reason string, env contracts.MutationEnvelope) (models.MemoryObject, error) {
	_ = ctx
	_ = reason
	_ = env
	obj := f.obj
	obj.ObjectID = objectID
	obj.Status = models.MemoryStatusDeprecated
	return obj, nil
}

func (f fakeStore) ListMemoryObjectEvents(ctx context.Context, objectID, action string, beforeID, limit int) ([]map[string]any, error) {
	_ = ctx
	_ = beforeID
	_ = limit
	return []map[string]any{{"object_id": objectID, "action": action}}, nil
}

func (f fakeStore) UpsertMemoryRelationship(ctx context.Context, rel models.MemoryRelationship, env contracts.MutationEnvelope) (models.MemoryRelationship, error) {
	_ = ctx
	_ = env
	return rel, nil
}

func TestReasonQualityGuard(t *testing.T) {
	svc := NewService(fakeStore{obj: models.MemoryObject{ObjectID: "mem-1", Confidence: 0.5, SourceRefs: []string{"adr:0009"}}})
	if _, err := svc.Correct(context.Background(), "mem-1", contracts.MemoryCorrectRequest{Content: "x", Reason: "fix"}); err == nil {
		t.Fatal("expected reason quality error")
	}
	if _, err := svc.Deprecate(context.Background(), "mem-1", contracts.MemoryDeprecateRequest{Reason: "obsolete due to revised policy", Envelope: contracts.MutationEnvelope{ActorID: "isbe", MutationID: "mut-1", Signature: "sig"}}); err != nil {
		t.Fatalf("unexpected deprecate error: %v", err)
	}
}

func TestHighConfidenceRequiresForce(t *testing.T) {
	svc := NewService(fakeStore{obj: models.MemoryObject{ObjectID: "mem-1", Confidence: 0.95, SourceRefs: []string{"adr:0009"}}})

	if _, err := svc.Correct(context.Background(), "mem-1", contracts.MemoryCorrectRequest{
		Content:    "refined",
		Reason:     "Clarify architecture decisions",
		SourceRefs: []string{"adr:0010"},
		Envelope:   contracts.MutationEnvelope{ActorID: "isbe", MutationID: "mut-1", Signature: "sig"},
	}); err == nil {
		t.Fatal("expected high-confidence force requirement")
	}

	if _, err := svc.Deprecate(context.Background(), "mem-1", contracts.MemoryDeprecateRequest{
		Reason:   "Deprecated by policy revision",
		Envelope: contracts.MutationEnvelope{ActorID: "isbe", MutationID: "mut-2", Signature: "sig"},
	}); err == nil {
		t.Fatal("expected high-confidence force requirement on deprecate")
	}

	if _, err := svc.Correct(context.Background(), "mem-1", contracts.MemoryCorrectRequest{
		Content:    "refined",
		Reason:     "Clarify architecture decisions",
		SourceRefs: []string{"adr:0010"},
		Force:      true,
		Envelope:   contracts.MutationEnvelope{ActorID: "isbe", MutationID: "mut-3", Signature: "sig"},
	}); err != nil {
		t.Fatalf("unexpected force-correct error: %v", err)
	}
}

func TestEnvelopeRequired(t *testing.T) {
	svc := NewService(fakeStore{obj: models.MemoryObject{ObjectID: "mem-1", Confidence: 0.5, SourceRefs: []string{"adr:0009"}}})
	_, err := svc.Correct(context.Background(), "mem-1", contracts.MemoryCorrectRequest{
		Content: "refined",
		Reason:  "Clarify architecture decisions",
		Force:   true,
	})
	if err == nil {
		t.Fatal("expected missing envelope error")
	}
}

func TestHistory(t *testing.T) {
	svc := NewService(fakeStore{obj: models.MemoryObject{ObjectID: "mem-1", Confidence: 0.5, SourceRefs: []string{"adr:0009"}}})
	events, err := svc.History(context.Background(), "mem-1", contracts.MemoryHistoryRequest{Action: "corrected", Limit: 10})
	if err != nil {
		t.Fatalf("history error: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected one event, got %d", len(events))
	}
}

type fakeStoreWithGraph struct {
	fakeStore
	lastRel models.MemoryRelationship
}

func (f *fakeStoreWithGraph) UpsertMemoryRelationship(ctx context.Context, rel models.MemoryRelationship, env contracts.MutationEnvelope) (models.MemoryRelationship, error) {
	_ = ctx
	_ = env
	f.lastRel = rel
	return rel, nil
}

func TestCorrectPersistsRelationshipsWhenProvided(t *testing.T) {
	store := &fakeStoreWithGraph{fakeStore: fakeStore{obj: models.MemoryObject{ObjectID: "mem-1", Confidence: 0.5, SourceRefs: []string{"adr:0009"}}}}
	svc := NewService(store)
	_, err := svc.Correct(context.Background(), "mem-1", contracts.MemoryCorrectRequest{
		Content: "refined",
		Reason:  "Clarify architecture decisions",
		Force:   true,
		Relationships: []contracts.Relationship{{
			TargetID: "mem-2",
			Relation: "CORRECTS",
		}},
		Envelope: contracts.MutationEnvelope{ActorID: "isbe", MutationID: "mut-3", Signature: "sig"},
	})
	if err != nil {
		t.Fatalf("unexpected correct error: %v", err)
	}
	if store.lastRel.Relation != models.RelationCorrects {
		t.Fatalf("expected relation %s, got %s", models.RelationCorrects, store.lastRel.Relation)
	}
}
