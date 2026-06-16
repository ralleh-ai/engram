package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/citations"
	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

func (s *Store) UpsertMemoryEdge(ctx context.Context, sourceID, relation, targetID string, confidence float64) error {
	_, err := s.UpsertMemoryRelationship(ctx, models.MemoryRelationship{
		SourceObjectID: strings.TrimSpace(sourceID),
		Relation:       strings.TrimSpace(relation),
		TargetObjectID: strings.TrimSpace(targetID),
		Confidence:     confidence,
	}, contracts.MutationEnvelope{ActorID: "system", MutationID: fmt.Sprintf("mut-%d", time.Now().UTC().UnixNano()), Signature: "unsigned"})
	return err
}

func (s *Store) Graph(ctx context.Context, objectID string, depth, limit int) (retrieve.GraphResponse, error) {
	if s == nil || s.db == nil {
		return retrieve.GraphResponse{}, fmt.Errorf("sqlite store is not initialized")
	}
	objectID = strings.TrimSpace(objectID)
	if objectID == "" {
		return retrieve.GraphResponse{}, fmt.Errorf("object_id is required")
	}
	if depth <= 0 || depth > 4 {
		depth = 1
	}
	if limit <= 0 || limit > 1000 {
		limit = 250
	}

	rels, err := s.ListMemoryRelationships(ctx, objectID, depth, limit)
	if err != nil {
		return retrieve.GraphResponse{}, err
	}

	nodeSet := map[string]struct{}{objectID: {}}
	edgesOut := make([]map[string]any, 0, len(rels))
	for _, rel := range rels {
		nodeSet[rel.SourceObjectID] = struct{}{}
		nodeSet[rel.TargetObjectID] = struct{}{}

		edgeCitations := []map[string]any{citations.Make("memory_relationship", relationshipPath(rel))}
		for _, ref := range rel.SourceRefs {
			edgeCitations = append(edgeCitations, citations.Make("source_ref", ref))
		}
		edgesOut = append(edgesOut, map[string]any{
			"source_object_id": rel.SourceObjectID,
			"relation":         rel.Relation,
			"target_object_id": rel.TargetObjectID,
			"confidence":       rel.Confidence,
			"source_refs":      rel.SourceRefs,
			"provenance_hash":  rel.ProvenanceHash,
			"created_at":       rel.CreatedAt,
			"updated_at":       rel.UpdatedAt,
			"citations":        edgeCitations,
		})
	}

	nodesOut := make([]map[string]any, 0, len(nodeSet))
	for nodeID := range nodeSet {
		obj, err := s.GetMemoryObject(ctx, nodeID)
		if err != nil {
			if errorsIsNotFound(err) {
				nodesOut = append(nodesOut, map[string]any{"object_id": nodeID})
				continue
			}
			return retrieve.GraphResponse{}, err
		}
		nodesOut = append(nodesOut, map[string]any{
			"object_id":        obj.ObjectID,
			"type":             obj.Type,
			"content":          obj.Content,
			"status":           obj.Status,
			"confidence":       obj.Confidence,
			"classification":   obj.Classification,
			"agent":            obj.Agent,
			"workspace":        obj.Workspace,
			"updated_at":       obj.UpdatedAt,
			"retrieval_source": "memory_graph",
			"citations":        []map[string]any{citations.Make("memory_object", "memory_objects/"+obj.ObjectID)},
		})
	}

	return retrieve.GraphResponse{Nodes: nodesOut, Edges: edgesOut}, nil
}

func extractRelationshipEdge(content string) (sourceID, relation, targetID string, confidence float64, ok bool) {
	var payload struct {
		SourceID   string  `json:"source_id"`
		Relation   string  `json:"relation"`
		TargetID   string  `json:"target_id"`
		Confidence float64 `json:"confidence"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(content)), &payload); err != nil {
		return "", "", "", 0, false
	}
	rel := models.MemoryRelationship{
		SourceObjectID: strings.TrimSpace(payload.SourceID),
		Relation:       strings.TrimSpace(payload.Relation),
		TargetObjectID: strings.TrimSpace(payload.TargetID),
		Confidence:     payload.Confidence,
	}
	if err := rel.NormalizeAndValidate(time.Now().UTC()); err != nil {
		return "", "", "", 0, false
	}
	return rel.SourceObjectID, rel.Relation, rel.TargetObjectID, rel.Confidence, true
}

func errorsIsNotFound(err error) bool {
	if err == nil {
		return false
	}
	if err == sql.ErrNoRows {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "not found")
}
