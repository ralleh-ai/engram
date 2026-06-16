package curate

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/promotion"
	"github.com/ralleh-ai/ralleh-memory/internal/telemetry"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

type memoryCreator interface {
	CreateMemoryObject(ctx context.Context, m models.MemoryObject, env contracts.MutationEnvelope) (models.MemoryObject, error)
}

type memoryIndexer interface {
	IndexMemory(ctx context.Context, obj models.MemoryObject) error
}

type relationshipWriter interface {
	UpsertMemoryRelationship(ctx context.Context, rel models.MemoryRelationship, env contracts.MutationEnvelope) (models.MemoryRelationship, error)
}

type workerEnqueuer interface {
	EnqueueWorkerJob(ctx context.Context, jobType string, payload map[string]any, idempotencyKey string, maxAttempts int) (int64, error)
}

type Service struct {
	store   memoryCreator
	indexer memoryIndexer
	graph   relationshipWriter
	jobs    workerEnqueuer
	now     func() time.Time
}

func NewService(store memoryCreator, indexers ...memoryIndexer) *Service {
	svc := &Service{store: store, now: time.Now}
	if len(indexers) > 0 {
		svc.indexer = indexers[0]
	}
	if g, ok := store.(relationshipWriter); ok {
		svc.graph = g
	}
	if jobs, ok := store.(workerEnqueuer); ok {
		svc.jobs = jobs
	}
	return svc
}

func (s *Service) Curate(ctx context.Context, req contracts.MemoryWriteRequest) (out models.MemoryObject, err error) {
	start := time.Now()
	ctx, span := telemetry.Start(ctx, "store.curate")
	defer func() {
		telemetry.Observe("store", start, err)
		telemetry.End(span, err)
	}()

	if s == nil || s.store == nil {
		return models.MemoryObject{}, fmt.Errorf("curate service is not initialized")
	}

	now := s.now()
	obj := models.MemoryObject{
		ObjectID:       strings.TrimSpace(req.ObjectID),
		Type:           req.Type,
		SchemaVer:      req.SchemaVersion,
		Content:        req.Content,
		SourceRefs:     req.SourceRefs,
		Confidence:     req.Confidence,
		Classification: req.Classification,
		Scope:          req.Scope,
		Visibility:     req.Visibility,
		Agent:          req.Agent,
		Workspace:      req.Workspace,
		Importance:     req.Importance,
		TTLSeconds:     req.TTLSeconds,
		Status:         models.MemoryStatusAccepted,
		CreatedAt:      now.UTC().Format(time.RFC3339),
		UpdatedAt:      now.UTC().Format(time.RFC3339),
	}
	if obj.ObjectID == "" {
		obj.ObjectID = fmt.Sprintf("mem-%d", now.UTC().UnixNano())
	}
	if err := obj.NormalizeAndValidate(now); err != nil {
		return models.MemoryObject{}, err
	}

	env := req.Envelope
	env = env.WithDefaults(contracts.MutationEnvelope{
		ActorID:    "system",
		MutationID: fmt.Sprintf("mut-%d", now.UTC().UnixNano()),
		Signature:  "unsigned",
	})
	if err := env.Validate(); err != nil {
		return models.MemoryObject{}, err
	}

	created, err := s.store.CreateMemoryObject(ctx, obj, env)
	if err != nil {
		return models.MemoryObject{}, err
	}
	if s.indexer != nil {
		if err := s.indexer.IndexMemory(ctx, created); err != nil {
			return models.MemoryObject{}, fmt.Errorf("index memory object: %w", err)
		}
	}
	if s.graph != nil && len(req.Relationships) > 0 {
		for _, in := range req.Relationships {
			rel := models.MemoryRelationship{
				SourceObjectID: created.ObjectID,
				TargetObjectID: in.TargetID,
				Relation:       in.Relation,
				Confidence:     in.Confidence,
				SourceRefs:     in.SourceRefs,
			}
			if _, err := s.graph.UpsertMemoryRelationship(ctx, rel, env); err != nil {
				return models.MemoryObject{}, fmt.Errorf("upsert memory relationship: %w", err)
			}
		}
	}

	if s.jobs != nil {
		idempotencyKey := fmt.Sprintf("promotion-score:%s:%s", created.ObjectID, created.ProvenanceHash)
		if _, err := s.jobs.EnqueueWorkerJob(ctx, promotion.JobTypeScore, map[string]any{
			"object_id": created.ObjectID,
		}, idempotencyKey, 5); err != nil {
			return models.MemoryObject{}, fmt.Errorf("enqueue promotion scoring: %w", err)
		}
	}
	return created, nil
}
