package models

import (
	"strings"
	"testing"
	"time"
)

func TestMemoryObjectNormalizeAndValidateContractFields(t *testing.T) {
	obj := MemoryObject{
		ObjectID:       " mem-1 ",
		Type:           "Decision",
		Content:        "Use Go for Ralleh Memory core",
		SourceRefs:     []string{" adr:0009 "},
		Confidence:     0.91,
		Classification: "Product",
	}

	if err := obj.NormalizeAndValidate(time.Date(2026, 5, 23, 18, 20, 0, 0, time.UTC)); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if obj.Type != "decision" {
		t.Fatalf("expected normalized type decision, got %q", obj.Type)
	}
	if obj.Scope != "local" {
		t.Fatalf("expected default scope local, got %q", obj.Scope)
	}
	if obj.Visibility != "workspace" {
		t.Fatalf("expected default visibility workspace, got %q", obj.Visibility)
	}
	if obj.Importance <= 0 {
		t.Fatalf("expected default importance > 0, got %v", obj.Importance)
	}
	if obj.ProvenanceHash == "" {
		t.Fatal("expected provenance hash")
	}
	if obj.ProvenanceHash != obj.ComputeProvenanceHash() {
		t.Fatal("expected deterministic provenance hash")
	}
}

func TestMemoryObjectNormalizeAndValidateImportanceDefaultsFromCorrectedConfidence(t *testing.T) {
	// Both Confidence and Importance are invalid/unset. Importance's fallback
	// must use the *corrected* default Confidence (0.7), not a stale value
	// read before Confidence's own validation/defaulting ran.
	obj := MemoryObject{
		Type:           "fact",
		Content:        "Regression test for confidence/importance ordering",
		SourceRefs:     []string{"adr:0010"},
		Classification: "general",
		// Confidence and Importance both left at zero value (invalid).
	}

	if err := obj.NormalizeAndValidate(time.Date(2026, 7, 28, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if obj.Confidence != 0.7 {
		t.Fatalf("expected corrected default confidence 0.7, got %v", obj.Confidence)
	}
	if obj.Importance != 0.7 {
		t.Fatalf("expected importance to equal corrected default confidence 0.7, got %v", obj.Importance)
	}
}

func TestMemoryObjectNormalizeLegacyTypeAlias(t *testing.T) {
	obj := MemoryObject{
		Type:           "workflow-pattern",
		Content:        "Use history endpoint for audit review",
		SourceRefs:     []string{"spec:migration-safe"},
		Classification: "operations",
	}

	if err := obj.NormalizeAndValidate(time.Now().UTC()); err != nil {
		t.Fatalf("normalize alias type: %v", err)
	}
	if obj.Type != "workflow_pattern" {
		t.Fatalf("expected alias to normalize to workflow_pattern, got %q", obj.Type)
	}
}

func TestMemoryObjectNormalizeRejectsSecretLikeContent(t *testing.T) {
	obj := MemoryObject{
		Type:           "decision",
		Content:        "api_key=" + strings.Repeat("a", 24),
		SourceRefs:     []string{"adr:0009"},
		Classification: "product",
	}
	if err := obj.NormalizeAndValidate(time.Now()); err == nil {
		t.Fatal("expected secret-like content error")
	}
}

func TestMemoryObjectNormalizeRejectsInvalidType(t *testing.T) {
	obj := MemoryObject{
		Type:           "note",
		Content:        "Unsupported type",
		SourceRefs:     []string{"adr:0009"},
		Classification: "product",
	}
	if err := obj.NormalizeAndValidate(time.Now()); err == nil {
		t.Fatal("expected invalid type error")
	}
}
