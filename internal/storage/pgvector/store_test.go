package pgvector

import (
	"reflect"
	"testing"
)

func TestNewRequiresPostgresURL(t *testing.T) {
	if _, err := New("", "public", "memory_vectors"); err == nil {
		t.Fatal("expected error for empty postgres URL")
	}
}

func TestVectorLiteral(t *testing.T) {
	got := vectorLiteral([]float32{0.1, 0.25, 1})
	if got != "[0.1,0.25,1]" {
		t.Fatalf("unexpected vector literal: %s", got)
	}
}

func TestStringAndRangeFilterExtraction(t *testing.T) {
	filter := map[string]any{
		"must": []map[string]any{
			{"key": "status", "match": map[string]any{"value": "accepted"}},
			{"key": "confidence", "range": map[string]any{"gte": 0.9}},
		},
	}
	status, ok := stringFilterValue(filter, "status")
	if !ok || status != "accepted" {
		t.Fatalf("unexpected status extraction: ok=%t status=%q", ok, status)
	}
	min, ok := floatGTEFilterValue(filter, "confidence")
	if !ok || min != 0.9 {
		t.Fatalf("unexpected confidence extraction: ok=%t min=%v", ok, min)
	}
	if _, ok := stringFilterValue(filter, "workspace"); ok {
		t.Fatalf("unexpected workspace filter extraction")
	}
	if _, ok := floatGTEFilterValue(map[string]any{}, "confidence"); ok {
		t.Fatalf("unexpected gte extraction from empty filter")
	}

	must, _ := filter["must"].([]map[string]any)
	if !reflect.DeepEqual(must[0]["match"], map[string]any{"value": "accepted"}) {
		t.Fatalf("test fixture corrupted")
	}
}
