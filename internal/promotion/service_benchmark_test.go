package promotion

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
)

type benchCandidateWriter struct{}

func (benchCandidateWriter) UpsertPromotionCandidate(_ context.Context, _ string, _ float64, _ []string, _ string, _ time.Time) error {
	return nil
}

func BenchmarkPromotionConsiderThroughput(b *testing.B) {
	svc := NewService(benchCandidateWriter{})
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		obj := models.MemoryObject{
			ObjectID:    fmt.Sprintf("mem-%d", i),
			Type:        "decision",
			Status:      models.MemoryStatusAccepted,
			Confidence:  0.9,
			Importance:  0.85,
			SourceRefs:  []string{"meeting:roadmap", "doc:adr-001"},
			Classification: "product",
		}
		_, _, _, err := svc.Consider(ctx, obj)
		if err != nil {
			b.Fatalf("consider failed: %v", err)
		}
	}
}
