package models

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/policy"
)

const (
	RelationRelatesTo  = "RELATES_TO"
	RelationCorrects   = "CORRECTS"
	RelationSummarizes = "SUMMARIZES"
	RelationDerivedFrom = "DERIVED_FROM"
)

type MemoryRelationship struct {
	SourceObjectID string   `json:"source_object_id"`
	Relation       string   `json:"relation"`
	TargetObjectID string   `json:"target_object_id"`
	Confidence     float64  `json:"confidence"`
	SourceRefs     []string `json:"source_refs"`
	ProvenanceHash string   `json:"provenance_hash"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
}

func (r *MemoryRelationship) NormalizeAndValidate(now time.Time) error {
	r.SourceObjectID = strings.TrimSpace(r.SourceObjectID)
	r.TargetObjectID = strings.TrimSpace(r.TargetObjectID)
	r.Relation = strings.ToUpper(strings.TrimSpace(r.Relation))
	r.ProvenanceHash = strings.TrimSpace(r.ProvenanceHash)

	if r.SourceObjectID == "" {
		return fmt.Errorf("source_object_id is required")
	}
	if r.TargetObjectID == "" {
		return fmt.Errorf("target_object_id is required")
	}
	if r.SourceObjectID == r.TargetObjectID {
		return fmt.Errorf("source_object_id and target_object_id must differ")
	}
	if _, ok := allowedRelations[r.Relation]; !ok {
		return fmt.Errorf("relation must be one of: RELATES_TO, CORRECTS, SUMMARIZES, DERIVED_FROM")
	}

	refs := make([]string, 0, len(r.SourceRefs))
	for _, ref := range r.SourceRefs {
		ref = strings.TrimSpace(ref)
		if ref != "" {
			refs = append(refs, ref)
		}
	}
	r.SourceRefs = refs
	if len(r.SourceRefs) > 0 {
		if err := policy.ValidateSourceRefs(r.SourceRefs); err != nil {
			return err
		}
	}

	if r.Confidence <= 0 || r.Confidence > 1 {
		r.Confidence = 0.7
	}
	if r.ProvenanceHash == "" {
		r.ProvenanceHash = r.ComputeProvenanceHash()
	}
	nowTS := now.UTC().Format(time.RFC3339)
	if strings.TrimSpace(r.CreatedAt) == "" {
		r.CreatedAt = nowTS
	}
	if strings.TrimSpace(r.UpdatedAt) == "" {
		r.UpdatedAt = nowTS
	}
	return nil
}

func (r MemoryRelationship) ComputeProvenanceHash() string {
	refs := append([]string(nil), r.SourceRefs...)
	for i := range refs {
		refs[i] = strings.TrimSpace(refs[i])
	}
	raw := strings.Join([]string{
		strings.TrimSpace(r.SourceObjectID),
		strings.ToUpper(strings.TrimSpace(r.Relation)),
		strings.TrimSpace(r.TargetObjectID),
		strings.Join(refs, ","),
	}, "|")
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

var allowedRelations = map[string]struct{}{
	RelationRelatesTo:  {},
	RelationCorrects:   {},
	RelationSummarizes: {},
	RelationDerivedFrom: {},
}
