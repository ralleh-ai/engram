package promotion

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/telemetry"
)

type candidateWriter interface {
	UpsertPromotionCandidate(ctx context.Context, objectID string, score float64, reasons []string, state string, now time.Time) error
}

type Service struct {
	store candidateWriter
	now   func() time.Time
}

func NewService(store candidateWriter) *Service {
	return &Service{store: store, now: time.Now}
}

func (s *Service) Consider(ctx context.Context, obj models.MemoryObject) (score float64, reasons []string, queued bool, err error) {
	start := time.Now()
	ctx, span := telemetry.Start(ctx, "promotion.consider")
	defer func() {
		telemetry.Observe("promote", start, err)
		telemetry.End(span, err)
	}()

	if s == nil || s.store == nil {
		return 0, nil, false, fmt.Errorf("promotion service is not initialized")
	}
	score, reasons = Score(obj)
	if score < 0.55 {
		return score, reasons, false, nil
	}
	if err := s.store.UpsertPromotionCandidate(ctx, obj.ObjectID, score, reasons, "queued", s.now()); err != nil {
		return score, reasons, false, err
	}
	return score, reasons, true, nil
}

func Score(obj models.MemoryObject) (float64, []string) {
	score := 0.0
	reasons := make([]string, 0, 6)

	if obj.Confidence > 0 {
		score += obj.Confidence * 0.45
	}
	if obj.Importance > 0 {
		score += obj.Importance * 0.30
	}

	if len(obj.SourceRefs) >= 2 {
		score += 0.15
		reasons = append(reasons, "multiple_citations")
	} else if len(obj.SourceRefs) == 1 {
		score += 0.05
		reasons = append(reasons, "single_citation")
	}

	switch strings.ToLower(strings.TrimSpace(obj.Type)) {
	case "decision", "fact", "procedure", "correction":
		score += 0.15
		reasons = append(reasons, "durable_memory_type")
	case "summary", "conversation":
		score += 0.05
		reasons = append(reasons, "contextual_memory_type")
	}

	if strings.EqualFold(strings.TrimSpace(obj.Status), models.MemoryStatusAccepted) {
		score += 0.05
		reasons = append(reasons, "accepted_status")
	}

	if score > 1 {
		score = 1
	}
	if score < 0 {
		score = 0
	}
	return score, reasons
}
