package promotion

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/workers"
)

const (
	JobTypeScore       = "promotion_score"
	JobTypeConsolidate = "promotion_consolidate"
)

type scoreStore interface {
	GetMemoryObject(ctx context.Context, objectID string) (models.MemoryObject, error)
	UpsertPromotionCandidate(ctx context.Context, objectID string, score float64, reasons []string, state string, now time.Time) error
}

type promotionJobEnqueuer interface {
	EnqueueWorkerJob(ctx context.Context, jobType string, payload map[string]any, idempotencyKey string, maxAttempts int) (int64, error)
}

type consolidateStore interface {
	GetMemoryObject(ctx context.Context, objectID string) (models.MemoryObject, error)
	SetMemoryPromotedAt(ctx context.Context, objectID string, promotedAt time.Time) error
	MarkPromotionCandidateState(ctx context.Context, objectID, state string, promotedAt string, now time.Time) error
}

func NewScoreHandler(store scoreStore, enqueue promotionJobEnqueuer) workers.Handler {
	promoter := NewService(store)
	return func(ctx context.Context, job workers.Job) error {
		objectID, err := objectIDFromPayload(job.Payload)
		if err != nil {
			return err
		}
		obj, err := store.GetMemoryObject(ctx, objectID)
		if err != nil {
			return fmt.Errorf("load memory object: %w", err)
		}

		if reason, suppressed := suppressionReason(obj); suppressed {
			return store.UpsertPromotionCandidate(ctx, objectID, 0, []string{"suppressed", reason}, "suppressed", time.Now().UTC())
		}

		score, reasons, queued, err := promoter.Consider(ctx, obj)
		if err != nil {
			return err
		}
		if !queued {
			reasons = append(reasons, "below_promotion_threshold")
			return store.UpsertPromotionCandidate(ctx, objectID, score, reasons, "rejected", time.Now().UTC())
		}
		if enqueue == nil {
			return nil
		}
		idempotencyKey := fmt.Sprintf("promotion-consolidate:%s:%s", obj.ObjectID, obj.ProvenanceHash)
		_, err = enqueue.EnqueueWorkerJob(ctx, JobTypeConsolidate, map[string]any{"object_id": obj.ObjectID}, idempotencyKey, 5)
		return err
	}
}

func NewConsolidateHandler(store consolidateStore) workers.Handler {
	return func(ctx context.Context, job workers.Job) error {
		objectID, err := objectIDFromPayload(job.Payload)
		if err != nil {
			return err
		}
		obj, err := store.GetMemoryObject(ctx, objectID)
		if err != nil {
			return fmt.Errorf("load memory object: %w", err)
		}
		if strings.TrimSpace(obj.PromotedAt) != "" {
			return nil
		}
		now := time.Now().UTC()
		if err := store.SetMemoryPromotedAt(ctx, objectID, now); err != nil {
			return err
		}
		return store.MarkPromotionCandidateState(ctx, objectID, "promoted", now.Format(time.RFC3339), now)
	}
}

func objectIDFromPayload(payload map[string]any) (string, error) {
	objectID := strings.TrimSpace(asString(payload["object_id"]))
	if objectID == "" {
		return "", fmt.Errorf("worker payload requires object_id")
	}
	return objectID, nil
}

func asString(v any) string {
	switch typed := v.(type) {
	case string:
		return typed
	default:
		return ""
	}
}

func suppressionReason(obj models.MemoryObject) (string, bool) {
	t := strings.ToLower(strings.TrimSpace(obj.Type))
	if t == "conversation" && (obj.Confidence < 0.6 || obj.Importance < 0.4) {
		return "low-signal-conversation", true
	}
	if len(strings.Fields(strings.TrimSpace(obj.Content))) < 4 {
		return "content-too-short", true
	}
	return "", false
}
