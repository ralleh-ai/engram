package promotion

import (
	"context"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
)

type fakeStore struct {
	objectID string
	score    float64
	reasons  []string
	state    string
	called   bool
}

func (f *fakeStore) UpsertPromotionCandidate(_ context.Context, objectID string, score float64, reasons []string, state string, _ time.Time) error {
	f.objectID = objectID
	f.score = score
	f.reasons = reasons
	f.state = state
	f.called = true
	return nil
}

func TestScoreAndConsiderQueuesCandidate(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)

	obj := models.MemoryObject{
		ObjectID:   "mem-42",
		Type:       "decision",
		SourceRefs: []string{"adr:0042", "chat:abc"},
		Confidence: 0.9,
		Importance: 0.8,
		Status:     models.MemoryStatusAccepted,
		Visibility: "workspace",
		CreatedAt:  time.Now().UTC().Format(time.RFC3339),
		UpdatedAt:  time.Now().UTC().Format(time.RFC3339),
	}

	score, reasons, queued, err := svc.Consider(context.Background(), obj)
	if err != nil {
		t.Fatalf("consider: %v", err)
	}
	if !queued {
		t.Fatalf("expected candidate to queue, score=%v reasons=%v", score, reasons)
	}
	if !store.called || store.objectID != "mem-42" || store.state != "queued" {
		t.Fatalf("expected candidate upsert call, got called=%v object=%q state=%q", store.called, store.objectID, store.state)
	}
}

func TestScoreLowConfidenceDoesNotQueue(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)

	obj := models.MemoryObject{
		ObjectID:   "mem-low",
		Type:       "conversation",
		SourceRefs: []string{"chat:1"},
		Confidence: 0.2,
		Importance: 0.1,
		Status:     models.MemoryStatusAccepted,
	}

	score, _, queued, err := svc.Consider(context.Background(), obj)
	if err != nil {
		t.Fatalf("consider: %v", err)
	}
	if queued {
		t.Fatalf("expected low score candidate not to queue, score=%v", score)
	}
	if store.called {
		t.Fatal("did not expect upsert call")
	}
}
