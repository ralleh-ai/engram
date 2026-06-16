package curate

import (
	"context"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

type fakeCreator struct {
	lastObj        models.MemoryObject
	lastEnv        contracts.MutationEnvelope
	rels           []models.MemoryRelationship
	enqueueType    string
	enqueuePayload map[string]any
	enqueueKey     string
}

func (f *fakeCreator) CreateMemoryObject(ctx context.Context, m models.MemoryObject, env contracts.MutationEnvelope) (models.MemoryObject, error) {
	_ = ctx
	f.lastObj = m
	f.lastEnv = env
	return m, nil
}

func (f *fakeCreator) UpsertMemoryRelationship(ctx context.Context, rel models.MemoryRelationship, env contracts.MutationEnvelope) (models.MemoryRelationship, error) {
	_ = ctx
	_ = env
	f.rels = append(f.rels, rel)
	return rel, nil
}

func (f *fakeCreator) EnqueueWorkerJob(_ context.Context, jobType string, payload map[string]any, idempotencyKey string, _ int) (int64, error) {
	f.enqueueType = jobType
	f.enqueuePayload = payload
	f.enqueueKey = idempotencyKey
	return 1, nil
}

func TestCurateAppliesEnvelopeDefaults(t *testing.T) {
	store := &fakeCreator{}
	svc := NewService(store)
	svc.now = func() time.Time {
		return time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC)
	}

	_, err := svc.Curate(context.Background(), contracts.MemoryWriteRequest{
		ObjectID:   "mem-curate-1",
		Type:       "summary",
		Content:    "Summarized sprint outcomes",
		SourceRefs: []string{"spec:curate-default-envelope"},
		Confidence: 0.8,
		Scope:      "local",
		Visibility: "workspace",
		Envelope:   contracts.MutationEnvelope{},
	})
	if err != nil {
		t.Fatalf("curate returned error: %v", err)
	}

	if store.lastEnv.ActorID != "system" {
		t.Fatalf("expected default actor_id system, got %q", store.lastEnv.ActorID)
	}
	if store.lastEnv.Signature != "unsigned" {
		t.Fatalf("expected default signature unsigned, got %q", store.lastEnv.Signature)
	}
	if store.lastEnv.MutationID == "" {
		t.Fatal("expected generated mutation_id")
	}
}

func TestCurateNormalizesLegacyTypeAlias(t *testing.T) {
	store := &fakeCreator{}
	svc := NewService(store)

	_, err := svc.Curate(context.Background(), contracts.MemoryWriteRequest{
		ObjectID:   "mem-curate-2",
		Type:       "project-context",
		Content:    "Client beta repository baseline",
		SourceRefs: []string{"doc:baseline"},
	})
	if err != nil {
		t.Fatalf("curate returned error: %v", err)
	}
	if store.lastObj.Type != "project_context" {
		t.Fatalf("expected project-context alias to normalize to project_context, got %q", store.lastObj.Type)
	}
}

func TestCurateEnqueuesPromotionScoringJob(t *testing.T) {
	store := &fakeCreator{}
	svc := NewService(store)

	obj, err := svc.Curate(context.Background(), contracts.MemoryWriteRequest{
		ObjectID:   "mem-curate-promote-1",
		Type:       "decision",
		Content:    "Prefer explicit promotion lifecycle",
		SourceRefs: []string{"spec:promotion"},
		Confidence: 0.9,
		Envelope:   contracts.MutationEnvelope{ActorID: "tester", MutationID: "mut-curate-promote", Signature: "sig"},
	})
	if err != nil {
		t.Fatalf("curate returned error: %v", err)
	}
	if store.enqueueType != "promotion_score" {
		t.Fatalf("expected promotion_score job type, got %q", store.enqueueType)
	}
	if store.enqueuePayload["object_id"] != obj.ObjectID {
		t.Fatalf("expected payload object_id %q, got %+v", obj.ObjectID, store.enqueuePayload)
	}
	if store.enqueueKey == "" {
		t.Fatal("expected idempotency key")
	}
}

func TestCuratePersistsRelationshipsWhenProvided(t *testing.T) {
	store := &fakeCreator{}
	svc := NewService(store)

	_, err := svc.Curate(context.Background(), contracts.MemoryWriteRequest{
		ObjectID:   "mem-curate-3",
		Type:       "summary",
		Content:    "Summarizes previous decisions",
		SourceRefs: []string{"spec:graph-links"},
		Envelope:   contracts.MutationEnvelope{ActorID: "tester", MutationID: "mut-curate-rel", Signature: "sig"},
		Relationships: []contracts.Relationship{{
			TargetID:   "mem-prior-1",
			Relation:   "SUMMARIZES",
			Confidence: 0.9,
			SourceRefs: []string{"spec:graph-links"},
		}},
	})
	if err != nil {
		t.Fatalf("curate returned error: %v", err)
	}
	if len(store.rels) != 1 {
		t.Fatalf("expected one relationship write, got %d", len(store.rels))
	}
	if store.rels[0].Relation != models.RelationSummarizes {
		t.Fatalf("expected relation %s, got %s", models.RelationSummarizes, store.rels[0].Relation)
	}
}
