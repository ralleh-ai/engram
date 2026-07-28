package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
)

// UpsertConsolidationFlag persists a review-only dedup/contradiction flag
// produced by the dream/consolidation cycle. It never mutates
// memory_objects directly -- flags exist purely so an operator can review
// likely duplicates or contradictions and decide what (if anything) to do.
// Repeated dream cycles upsert the same row (keyed by flag_type + the
// canonical primary/related pair) rather than accumulating duplicate flag
// rows, while preserving the original created_at.
func (s *Store) UpsertConsolidationFlag(ctx context.Context, flag models.ConsolidationFlag) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("sqlite store is not initialized")
	}
	id := strings.TrimSpace(flag.ID)
	if id == "" {
		return fmt.Errorf("consolidation flag id is required")
	}
	flagType := strings.TrimSpace(string(flag.FlagType))
	if flagType == "" {
		return fmt.Errorf("consolidation flag_type is required")
	}
	primary := strings.TrimSpace(flag.PrimaryObjectID)
	related := strings.TrimSpace(flag.RelatedObjectID)
	if primary == "" || related == "" {
		return fmt.Errorf("consolidation flag requires primary_object_id and related_object_id")
	}
	status := strings.TrimSpace(flag.Status)
	if status == "" {
		status = models.ConsolidationFlagPendingReview
	}
	evidenceJSON := "{}"
	if flag.Evidence != nil {
		b, err := json.Marshal(flag.Evidence)
		if err != nil {
			return fmt.Errorf("marshal consolidation flag evidence: %w", err)
		}
		evidenceJSON = string(b)
	}
	now := strings.TrimSpace(flag.UpdatedAt)
	if now == "" {
		now = time.Now().UTC().Format(time.RFC3339)
	}
	createdAt := strings.TrimSpace(flag.CreatedAt)
	if createdAt == "" {
		createdAt = now
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO memory_consolidation_flags
			(id, flag_type, primary_object_id, related_object_id, similarity_score, evidence_json, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(flag_type, primary_object_id, related_object_id) DO UPDATE SET
			similarity_score=excluded.similarity_score,
			evidence_json=excluded.evidence_json,
			updated_at=excluded.updated_at
	`, id, flagType, primary, related, flag.SimilarityScore, evidenceJSON, status, createdAt, now)
	if err != nil {
		return fmt.Errorf("upsert consolidation flag: %w", err)
	}
	return nil
}

// ConsolidationFlagCount returns the count of flags, optionally filtered by
// status (pending_review|resolved|dismissed). Empty status returns the
// total count across all statuses.
func (s *Store) ConsolidationFlagCount(ctx context.Context, status string) (int, error) {
	if s == nil || s.db == nil {
		return 0, fmt.Errorf("sqlite store is not initialized")
	}
	status = strings.TrimSpace(status)
	if status == "" {
		var c int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM memory_consolidation_flags`).Scan(&c); err != nil {
			return 0, fmt.Errorf("count consolidation flags: %w", err)
		}
		return c, nil
	}
	var c int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM memory_consolidation_flags WHERE status = ?`, status).Scan(&c); err != nil {
		return 0, fmt.Errorf("count consolidation flags by status: %w", err)
	}
	return c, nil
}
