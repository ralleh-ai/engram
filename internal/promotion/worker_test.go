package promotion

import (
	"context"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/workers"
)

type fakePromotionStore struct {
	obj                models.MemoryObject
	upsertState        string
	upsertReasons      []string
	upsertScore        float64
	setPromotedFor     string
	markCandidateState string
	markCandidateAt    string
}

func (f *fakePromotionStore) GetMemoryObject(_ context.Context, _ string) (models.MemoryObject, error) {
	return f.obj, nil
}

func (f *fakePromotionStore) UpsertPromotionCandidate(_ context.Context, _ string, score float64, reasons []string, state string, _ time.Time) error {
	f.upsertScore = score
	f.upsertReasons = reasons
	f.upsertState = state
	return nil
}

func (f *fakePromotionStore) SetMemoryPromotedAt(_ context.Context, objectID string, _ time.Time) error {
	f.setPromotedFor = objectID
	return nil
}

func (f *fakePromotionStore) MarkPromotionCandidateState(_ context.Context, _ string, state string, promotedAt string, _ time.Time) error {
	f.markCandidateState = state
	f.markCandidateAt = promotedAt
	return nil
}

type fakeEnqueuer struct {
	jobType string
	payload map[string]any
	key     string
}

func (f *fakeEnqueuer) EnqueueWorkerJob(_ context.Context, jobType string, payload map[string]any, idempotencyKey string, _ int) (int64, error) {
	f.jobType = jobType
	f.payload = payload
	f.key = idempotencyKey
	return 1, nil
}

func TestScoreHandlerEnqueuesConsolidation(t *testing.T) {
	store := &fakePromotionStore{obj: models.MemoryObject{
		ObjectID:   "mem-promo-1",
		Type:       "decision",
		Content:    "Persist promotion lifecycle with durable provenance",
		SourceRefs: []string{"adr:1", "spec:promotion"},
		Confidence: 0.95,
		Importance: 0.8,
		Status:     models.MemoryStatusAccepted,
	}}
	enq := &fakeEnqueuer{}
	h := NewScoreHandler(store, enq)

	err := h(context.Background(), workers.Job{Payload: map[string]any{"object_id": "mem-promo-1"}})
	if err != nil {
		t.Fatalf("score handler: %v", err)
	}
	if enq.jobType != JobTypeConsolidate {
		t.Fatalf("expected consolidate enqueue, got %q", enq.jobType)
	}
}

func TestScoreHandlerSuppressesNoisyMemory(t *testing.T) {
	store := &fakePromotionStore{obj: models.MemoryObject{
		ObjectID:   "mem-noisy-1",
		Type:       "conversation",
		Content:    "ok",
		Confidence: 0.2,
		Importance: 0.1,
		Status:     models.MemoryStatusAccepted,
	}}
	h := NewScoreHandler(store, nil)

	err := h(context.Background(), workers.Job{Payload: map[string]any{"object_id": "mem-noisy-1"}})
	if err != nil {
		t.Fatalf("score handler: %v", err)
	}
	if store.upsertState != "suppressed" {
		t.Fatalf("expected suppressed state, got %q", store.upsertState)
	}
}

func TestConsolidateHandlerMarksPromoted(t *testing.T) {
	store := &fakePromotionStore{obj: models.MemoryObject{
		ObjectID: "mem-promoted-1",
		Type:     "decision",
		Content:  "Durable memory",
	}}
	h := NewConsolidateHandler(store)

	err := h(context.Background(), workers.Job{Payload: map[string]any{"object_id": "mem-promoted-1"}})
	if err != nil {
		t.Fatalf("consolidate handler: %v", err)
	}
	if store.setPromotedFor != "mem-promoted-1" {
		t.Fatalf("expected promoted memory update, got %q", store.setPromotedFor)
	}
	if store.markCandidateState != "promoted" {
		t.Fatalf("expected candidate promoted state, got %q", store.markCandidateState)
	}
}
