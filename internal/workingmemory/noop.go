package workingmemory

import (
	"context"
	"time"
)

// NoopStore provides backward-compatible behavior when working-memory backends are disabled.
type NoopStore struct{}

func (NoopStore) SetSessionState(context.Context, string, map[string]any, time.Duration) error {
	return nil
}

func (NoopStore) GetSessionState(context.Context, string) (map[string]any, bool, error) {
	return nil, false, nil
}

func (NoopStore) DeleteSessionState(context.Context, string) error {
	return nil
}

func (NoopStore) EnqueueSessionMessage(context.Context, string, map[string]any) error {
	return nil
}

func (NoopStore) DequeueSessionMessage(context.Context, string, time.Duration) (map[string]any, bool, error) {
	return nil, false, nil
}
