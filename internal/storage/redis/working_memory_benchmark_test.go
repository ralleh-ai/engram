package redis

import (
	"encoding/json"
	"testing"
)

func BenchmarkPayloadJSONMarshalRedisPath(b *testing.B) {
	state := map[string]any{
		"session_id": "sess-1",
		"agent": "agent-alpha",
		"workspace": "w1",
		"turn": 42,
		"last_query": "what changed in promotion queue",
		"history": []string{"q1", "q2", "q3"},
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		out, err := json.Marshal(state)
		if err != nil {
			b.Fatalf("marshal state: %v", err)
		}
		if len(out) == 0 {
			b.Fatalf("expected payload bytes")
		}
	}
}

func BenchmarkSessionAndQueueKeyFormatting(b *testing.B) {
	s := &WorkingMemoryStore{prefix: "engram"}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		if s.sessionKey("sess") == "" || s.queueKey("q") == "" {
			b.Fatalf("expected non-empty keys")
		}
	}
}
