package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func (s *Store) UpsertPromotionCandidate(ctx context.Context, objectID string, score float64, reasons []string, state string, now time.Time) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("sqlite store is not initialized")
	}
	objectID = strings.TrimSpace(objectID)
	if objectID == "" {
		return fmt.Errorf("object_id is required")
	}
	if score < 0 {
		score = 0
	}
	if score > 1 {
		score = 1
	}
	if strings.TrimSpace(state) == "" {
		state = "queued"
	}
	reasonsJSON, err := json.Marshal(reasons)
	if err != nil {
		return fmt.Errorf("marshal promotion reasons: %w", err)
	}
	nowStr := now.UTC().Format(time.RFC3339)
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO promotion_candidates (object_id, score, reasons_json, state, created_at, updated_at, promoted_at)
		VALUES (?, ?, ?, ?, ?, ?, '')
		ON CONFLICT(object_id) DO UPDATE SET
			score=excluded.score,
			reasons_json=excluded.reasons_json,
			state=excluded.state,
			updated_at=excluded.updated_at
	`, objectID, score, string(reasonsJSON), state, nowStr, nowStr)
	if err != nil {
		return fmt.Errorf("upsert promotion candidate: %w", err)
	}
	return nil
}

func (s *Store) PromotionCandidateCount(ctx context.Context, state string) (int, error) {
	if s == nil || s.db == nil {
		return 0, fmt.Errorf("sqlite store is not initialized")
	}
	state = strings.TrimSpace(state)
	if state == "" {
		var c int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM promotion_candidates`).Scan(&c); err != nil {
			return 0, fmt.Errorf("count promotion candidates: %w", err)
		}
		return c, nil
	}
	var c int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM promotion_candidates WHERE state = ?`, state).Scan(&c); err != nil {
		return 0, fmt.Errorf("count promotion candidates by state: %w", err)
	}
	return c, nil
}

func (s *Store) MarkPromotionCandidateState(ctx context.Context, objectID, state string, promotedAt string, now time.Time) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("sqlite store is not initialized")
	}
	objectID = strings.TrimSpace(objectID)
	state = strings.TrimSpace(state)
	if objectID == "" {
		return fmt.Errorf("object_id is required")
	}
	if state == "" {
		return fmt.Errorf("state is required")
	}
	nowStr := now.UTC().Format(time.RFC3339)
	promotedAt = strings.TrimSpace(promotedAt)
	_, err := s.db.ExecContext(ctx, `
		UPDATE promotion_candidates
		SET state = ?, promoted_at = ?, updated_at = ?
		WHERE object_id = ?
	`, state, promotedAt, nowStr, objectID)
	if err != nil {
		return fmt.Errorf("mark promotion candidate state: %w", err)
	}
	return nil
}

func (s *Store) SetMemoryPromotedAt(ctx context.Context, objectID string, promotedAt time.Time) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("sqlite store is not initialized")
	}
	objectID = strings.TrimSpace(objectID)
	if objectID == "" {
		return fmt.Errorf("object_id is required")
	}
	promotedAtStr := promotedAt.UTC().Format(time.RFC3339)
	updatedAt := time.Now().UTC().Format(time.RFC3339)
	result, err := s.db.ExecContext(ctx, `
		UPDATE memory_objects
		SET promoted_at = ?, updated_at = ?
		WHERE object_id = ?
	`, promotedAtStr, updatedAt, objectID)
	if err != nil {
		return fmt.Errorf("set memory promoted_at: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("set memory promoted_at rows affected: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("memory object not found: %s", objectID)
	}
	return nil
}
