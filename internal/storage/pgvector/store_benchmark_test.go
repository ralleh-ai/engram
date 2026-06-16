package pgvector

import (
	"encoding/json"
	"fmt"
	"testing"
)

func BenchmarkVectorLiteralEncoding(b *testing.B) {
	vec := make([]float32, 256)
	for i := range vec {
		vec[i] = float32(i%13) / 13
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		s := vectorLiteral(vec)
		if len(s) == 0 {
			b.Fatalf("empty vector literal")
		}
	}
}

func BenchmarkSearchFilterParsing(b *testing.B) {
	filter := map[string]any{
		"must": []map[string]any{
			{"key": "status", "match": map[string]any{"value": "accepted"}},
			{"key": "agent", "match": map[string]any{"value": "agent-alpha"}},
			{"key": "workspace", "match": map[string]any{"value": "w1"}},
			{"key": "confidence", "range": map[string]any{"gte": 0.7}},
		},
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		_, _ = stringFilterValue(filter, "status")
		_, _ = stringFilterValue(filter, "agent")
		_, _ = stringFilterValue(filter, "workspace")
		_, _ = floatGTEFilterValue(filter, "confidence")
	}
}

func BenchmarkPayloadJSONMarshalPgvectorPath(b *testing.B) {
	payload := map[string]any{
		"object_id": "mem-1",
		"status": "accepted",
		"agent": "agent-alpha",
		"workspace": "w1",
		"confidence": 0.82,
		"importance": 0.77,
		"content": fmt.Sprintf("%s %s", "durable", "memory"),
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		out, err := json.Marshal(payload)
		if err != nil {
			b.Fatalf("marshal payload: %v", err)
		}
		if len(out) == 0 {
			b.Fatalf("expected payload bytes")
		}
	}
}
