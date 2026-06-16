package redis

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

func TestWorkingMemoryStoreSessionStateRoundTrip(t *testing.T) {
	mini := miniredis.RunT(t)
	store, err := NewWorkingMemoryStore(fmt.Sprintf("redis://%s/0", mini.Addr()), "test")
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()

	ctx := context.Background()
	if err := store.SetSessionState(ctx, "s1", map[string]any{"turn": float64(2), "topic": "weather"}, 10*time.Minute); err != nil {
		t.Fatalf("set session state: %v", err)
	}
	state, ok, err := store.GetSessionState(ctx, "s1")
	if err != nil {
		t.Fatalf("get session state: %v", err)
	}
	if !ok {
		t.Fatalf("expected session state to exist")
	}
	if state["topic"] != "weather" {
		t.Fatalf("expected topic weather, got %#v", state["topic"])
	}

	if err := store.DeleteSessionState(ctx, "s1"); err != nil {
		t.Fatalf("delete session state: %v", err)
	}
	_, ok, err = store.GetSessionState(ctx, "s1")
	if err != nil {
		t.Fatalf("get deleted session state: %v", err)
	}
	if ok {
		t.Fatalf("expected deleted session state to be missing")
	}
}

func TestWorkingMemoryStoreQueueRoundTrip(t *testing.T) {
	mini := miniredis.RunT(t)
	store, err := NewWorkingMemoryStore(fmt.Sprintf("redis://%s/0", mini.Addr()), "test")
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()

	ctx := context.Background()
	if err := store.EnqueueSessionMessage(ctx, "agent-a", map[string]any{"event": "ping"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	msg, ok, err := store.DequeueSessionMessage(ctx, "agent-a", 0)
	if err != nil {
		t.Fatalf("dequeue: %v", err)
	}
	if !ok {
		t.Fatalf("expected queue message")
	}
	if msg["event"] != "ping" {
		t.Fatalf("expected event ping, got %#v", msg["event"])
	}

	_, ok, err = store.DequeueSessionMessage(ctx, "agent-a", 5*time.Millisecond)
	if err != nil {
		t.Fatalf("dequeue empty: %v", err)
	}
	if ok {
		t.Fatalf("expected no message on empty queue")
	}
}
