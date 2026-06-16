package telemetry

import (
	"strings"
	"testing"
	"time"
)

func TestObserveAndGatherPrometheusText(t *testing.T) {
	Observe("search", time.Now().Add(-10*time.Millisecond), nil)
	Observe("graph", time.Now().Add(-5*time.Millisecond), nil)
	Observe("promote", time.Now().Add(-2*time.Millisecond), assertErr{})

	text, err := GatherPrometheusText()
	if err != nil {
		t.Fatalf("gather prometheus text: %v", err)
	}
	if !strings.Contains(text, "engram_operation_total") {
		t.Fatalf("expected engram_operation_total metric, got: %s", text)
	}
	if !strings.Contains(text, "engram_operation_duration_seconds") {
		t.Fatalf("expected engram_operation_duration_seconds metric, got: %s", text)
	}
}

type assertErr struct{}

func (assertErr) Error() string { return "boom" }
