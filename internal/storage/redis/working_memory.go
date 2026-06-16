package redis

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

type WorkingMemoryStore struct {
	client *goredis.Client
	prefix string
}

func NewWorkingMemoryStore(redisURL, keyPrefix string) (*WorkingMemoryStore, error) {
	redisURL = strings.TrimSpace(redisURL)
	if redisURL == "" {
		return nil, fmt.Errorf("redis url is required")
	}
	opts, err := goredis.ParseURL(redisURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}
	prefix := strings.TrimSpace(keyPrefix)
	if prefix == "" {
		prefix = "engram"
	}
	return &WorkingMemoryStore{client: goredis.NewClient(opts), prefix: prefix}, nil
}

func (s *WorkingMemoryStore) Close() error {
	if s == nil || s.client == nil {
		return nil
	}
	return s.client.Close()
}

func (s *WorkingMemoryStore) Ping(ctx context.Context) error {
	if s == nil || s.client == nil {
		return fmt.Errorf("redis store is not initialized")
	}
	return s.client.Ping(ctx).Err()
}

func (s *WorkingMemoryStore) SetSessionState(ctx context.Context, sessionID string, state map[string]any, ttl time.Duration) error {
	if s == nil || s.client == nil {
		return fmt.Errorf("redis store is not initialized")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return fmt.Errorf("session_id is required")
	}
	if state == nil {
		state = map[string]any{}
	}
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	payload, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal session state: %w", err)
	}
	if err := s.client.Set(ctx, s.sessionKey(sessionID), payload, ttl).Err(); err != nil {
		return fmt.Errorf("set session state: %w", err)
	}
	return nil
}

func (s *WorkingMemoryStore) GetSessionState(ctx context.Context, sessionID string) (map[string]any, bool, error) {
	if s == nil || s.client == nil {
		return nil, false, fmt.Errorf("redis store is not initialized")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, false, fmt.Errorf("session_id is required")
	}
	value, err := s.client.Get(ctx, s.sessionKey(sessionID)).Bytes()
	if err != nil {
		if err == goredis.Nil {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("get session state: %w", err)
	}
	state := map[string]any{}
	if len(value) > 0 {
		if err := json.Unmarshal(value, &state); err != nil {
			return nil, false, fmt.Errorf("unmarshal session state: %w", err)
		}
	}
	return state, true, nil
}

func (s *WorkingMemoryStore) DeleteSessionState(ctx context.Context, sessionID string) error {
	if s == nil || s.client == nil {
		return fmt.Errorf("redis store is not initialized")
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return fmt.Errorf("session_id is required")
	}
	if err := s.client.Del(ctx, s.sessionKey(sessionID)).Err(); err != nil {
		return fmt.Errorf("delete session state: %w", err)
	}
	return nil
}

func (s *WorkingMemoryStore) EnqueueSessionMessage(ctx context.Context, queue string, message map[string]any) error {
	if s == nil || s.client == nil {
		return fmt.Errorf("redis store is not initialized")
	}
	queue = strings.TrimSpace(queue)
	if queue == "" {
		return fmt.Errorf("queue is required")
	}
	if message == nil {
		message = map[string]any{}
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("marshal queue message: %w", err)
	}
	if err := s.client.RPush(ctx, s.queueKey(queue), payload).Err(); err != nil {
		return fmt.Errorf("enqueue session message: %w", err)
	}
	return nil
}

func (s *WorkingMemoryStore) DequeueSessionMessage(ctx context.Context, queue string, timeout time.Duration) (map[string]any, bool, error) {
	if s == nil || s.client == nil {
		return nil, false, fmt.Errorf("redis store is not initialized")
	}
	queue = strings.TrimSpace(queue)
	if queue == "" {
		return nil, false, fmt.Errorf("queue is required")
	}
	if timeout < 0 {
		timeout = 0
	}
	result, err := s.client.BLPop(ctx, timeout, s.queueKey(queue)).Result()
	if err != nil {
		if err == goredis.Nil {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("dequeue session message: %w", err)
	}
	if len(result) != 2 {
		return nil, false, nil
	}
	msg := map[string]any{}
	if strings.TrimSpace(result[1]) != "" {
		if err := json.Unmarshal([]byte(result[1]), &msg); err != nil {
			return nil, false, fmt.Errorf("unmarshal queue message: %w", err)
		}
	}
	return msg, true, nil
}

func (s *WorkingMemoryStore) sessionKey(sessionID string) string {
	return fmt.Sprintf("%s:wm:session:%s", s.prefix, sessionID)
}

func (s *WorkingMemoryStore) queueKey(queue string) string {
	return fmt.Sprintf("%s:wm:queue:%s", s.prefix, queue)
}
