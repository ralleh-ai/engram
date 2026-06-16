package workingmemory

import (
	"context"
	"time"
)

// Store manages short-lived session state and ephemeral queues.
//
// Implementations are expected to be best-effort and migration-safe:
// callers should continue operating when this store is disabled.
type Store interface {
	SetSessionState(ctx context.Context, sessionID string, state map[string]any, ttl time.Duration) error
	GetSessionState(ctx context.Context, sessionID string) (map[string]any, bool, error)
	DeleteSessionState(ctx context.Context, sessionID string) error

	EnqueueSessionMessage(ctx context.Context, queue string, message map[string]any) error
	DequeueSessionMessage(ctx context.Context, queue string, timeout time.Duration) (map[string]any, bool, error)
}
