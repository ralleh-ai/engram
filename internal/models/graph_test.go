package models

import (
	"testing"
	"time"
)

func TestMemoryRelationshipNormalizeAndValidate(t *testing.T) {
	rel := MemoryRelationship{
		SourceObjectID: " mem-1 ",
		Relation:       "relates_to",
		TargetObjectID: "mem-2",
		SourceRefs:     []string{" adr:0099 "},
	}
	if err := rel.NormalizeAndValidate(time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("normalize relationship: %v", err)
	}
	if rel.Relation != RelationRelatesTo {
		t.Fatalf("expected relation %s, got %s", RelationRelatesTo, rel.Relation)
	}
	if rel.Confidence <= 0 {
		t.Fatalf("expected default confidence > 0, got %v", rel.Confidence)
	}
	if rel.ProvenanceHash == "" {
		t.Fatal("expected provenance hash")
	}
}

func TestMemoryRelationshipRejectsInvalid(t *testing.T) {
	rel := MemoryRelationship{
		SourceObjectID: "mem-1",
		Relation:       "UNKNOWN",
		TargetObjectID: "mem-1",
	}
	if err := rel.NormalizeAndValidate(time.Now().UTC()); err == nil {
		t.Fatal("expected validation error")
	}
}
