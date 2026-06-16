package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

func (s *Store) UpsertMemoryRelationship(ctx context.Context, rel models.MemoryRelationship, env contracts.MutationEnvelope) (models.MemoryRelationship, error) {
	if s == nil || s.db == nil {
		return models.MemoryRelationship{}, fmt.Errorf("sqlite store is not initialized")
	}
	env = env.WithDefaults(contracts.MutationEnvelope{
		ActorID:    "system",
		MutationID: fmt.Sprintf("mut-%d", time.Now().UTC().UnixNano()),
		Signature:  "unsigned",
	})
	if err := env.Validate(); err != nil {
		return models.MemoryRelationship{}, err
	}
	if err := rel.NormalizeAndValidate(time.Now().UTC()); err != nil {
		return models.MemoryRelationship{}, err
	}

	sourceRefsJSON, err := json.Marshal(rel.SourceRefs)
	if err != nil {
		return models.MemoryRelationship{}, fmt.Errorf("marshal relationship source refs: %w", err)
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO memory_edges (
			source_object_id, relation, target_object_id, confidence,
			source_refs_json, provenance_hash, actor_id, mutation_id, signature, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(source_object_id, relation, target_object_id)
		DO UPDATE SET
			confidence = excluded.confidence,
			source_refs_json = excluded.source_refs_json,
			provenance_hash = excluded.provenance_hash,
			actor_id = excluded.actor_id,
			mutation_id = excluded.mutation_id,
			signature = excluded.signature,
			updated_at = excluded.updated_at
	`, rel.SourceObjectID, rel.Relation, rel.TargetObjectID, rel.Confidence, string(sourceRefsJSON), rel.ProvenanceHash, env.ActorID, env.MutationID, env.Signature, rel.CreatedAt, rel.UpdatedAt)
	if err != nil {
		return models.MemoryRelationship{}, fmt.Errorf("upsert memory relationship: %w", err)
	}

	return rel, nil
}

func (s *Store) ListDirectRelationships(ctx context.Context, objectID string, limit int) ([]models.MemoryRelationship, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("sqlite store is not initialized")
	}
	objectID = strings.TrimSpace(objectID)
	if objectID == "" {
		return nil, fmt.Errorf("object_id is required")
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT source_object_id, relation, target_object_id, confidence,
		       source_refs_json, provenance_hash, created_at, updated_at
		FROM memory_edges
		WHERE source_object_id = ? OR target_object_id = ?
		ORDER BY updated_at DESC, id DESC
		LIMIT ?
	`, objectID, objectID, limit)
	if err != nil {
		return nil, fmt.Errorf("list direct relationships: %w", err)
	}
	defer rows.Close()

	return scanRelationships(rows)
}

func (s *Store) ListMemoryRelationships(ctx context.Context, objectID string, depth int, limit int) ([]models.MemoryRelationship, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("sqlite store is not initialized")
	}
	objectID = strings.TrimSpace(objectID)
	if objectID == "" {
		return nil, fmt.Errorf("object_id is required")
	}
	if depth <= 0 {
		depth = 1
	}
	if depth > 4 {
		depth = 4
	}
	if limit <= 0 || limit > 1000 {
		limit = 250
	}

	seenNode := map[string]struct{}{objectID: {}}
	frontier := []string{objectID}
	seenEdge := map[string]struct{}{}
	out := make([]models.MemoryRelationship, 0, limit)

	for d := 0; d < depth && len(frontier) > 0 && len(out) < limit; d++ {
		rels, err := s.listRelationshipsForNodes(ctx, frontier, limit-len(out))
		if err != nil {
			return nil, err
		}
		nextFrontier := make([]string, 0, len(frontier))
		for _, rel := range rels {
			key := rel.SourceObjectID + "|" + rel.Relation + "|" + rel.TargetObjectID
			if _, ok := seenEdge[key]; ok {
				continue
			}
			seenEdge[key] = struct{}{}
			out = append(out, rel)
			if len(out) >= limit {
				break
			}
			if _, ok := seenNode[rel.SourceObjectID]; !ok {
				seenNode[rel.SourceObjectID] = struct{}{}
				nextFrontier = append(nextFrontier, rel.SourceObjectID)
			}
			if _, ok := seenNode[rel.TargetObjectID]; !ok {
				seenNode[rel.TargetObjectID] = struct{}{}
				nextFrontier = append(nextFrontier, rel.TargetObjectID)
			}
		}
		frontier = nextFrontier
	}

	return out, nil
}

func (s *Store) listRelationshipsForNodes(ctx context.Context, ids []string, limit int) ([]models.MemoryRelationship, error) {
	if len(ids) == 0 || limit <= 0 {
		return []models.MemoryRelationship{}, nil
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)*2+1)
	for _, id := range ids {
		args = append(args, id)
	}
	for _, id := range ids {
		args = append(args, id)
	}
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, `
		SELECT source_object_id, relation, target_object_id, confidence,
		       source_refs_json, provenance_hash, created_at, updated_at
		FROM memory_edges
		WHERE source_object_id IN (`+placeholders+`) OR target_object_id IN (`+placeholders+`)
		ORDER BY updated_at DESC, id DESC
		LIMIT ?
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("list relationships for nodes: %w", err)
	}
	defer rows.Close()
	return scanRelationships(rows)
}

func scanRelationships(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}) ([]models.MemoryRelationship, error) {
	rels := make([]models.MemoryRelationship, 0)
	for rows.Next() {
		var rel models.MemoryRelationship
		var sourceRefsJSON string
		if err := rows.Scan(&rel.SourceObjectID, &rel.Relation, &rel.TargetObjectID, &rel.Confidence, &sourceRefsJSON, &rel.ProvenanceHash, &rel.CreatedAt, &rel.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan relationship: %w", err)
		}
		if sourceRefsJSON != "" {
			_ = json.Unmarshal([]byte(sourceRefsJSON), &rel.SourceRefs)
		}
		if rel.SourceRefs == nil {
			rel.SourceRefs = []string{}
		}
		rels = append(rels, rel)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate relationships: %w", err)
	}
	return rels, nil
}

func relationshipPath(rel models.MemoryRelationship) string {
	return "memory_edges/" + rel.SourceObjectID + "/" + rel.Relation + "/" + rel.TargetObjectID
}
