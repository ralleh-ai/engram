package api

import (
	"net/http"
	"testing"
	"time"
)

// TestRateLimiterEvictsStaleClients ensures the in-memory rate limiter does
// not grow unbounded: client keys with no activity for a full window must be
// swept so long-running processes with many distinct/rotating client keys
// don't leak memory indefinitely.
func TestRateLimiterEvictsStaleClients(t *testing.T) {
	limiter := newRateLimiter(5, time.Minute)
	now := time.Now()
	limiter.now = func() time.Time { return now }

	for i := 0; i < 500; i++ {
		limiter.Allow(randomKey(i))
	}
	if got := limiter.clientCount(); got != 500 {
		t.Fatalf("expected 500 tracked clients before eviction, got %d", got)
	}

	// Advance time past the window and trigger the sweep with any Allow
	// call; all previously-seen clients should be evicted since none were
	// touched during the new window.
	now = now.Add(2 * time.Minute)
	limiter.Allow("fresh-client")

	if got := limiter.clientCount(); got > 2 {
		t.Fatalf("expected stale clients evicted (map bounded near 1), got %d tracked clients", got)
	}
}

func randomKey(i int) string {
	return "client-" + string(rune('a'+i%26)) + string(rune('0'+i%10)) + string(rune(i))
}

// TestClientIDDefaultIgnoresForwardedHeaders ensures that by default (no
// explicit opt-in), X-Forwarded-For/X-Real-IP are not trusted for client
// identification, since a client can trivially spoof these headers unless a
// trusted reverse proxy is in front of the service.
func TestClientIDDefaultIgnoresForwardedHeaders(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "http://example.invalid/v1/memory/search", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.RemoteAddr = "203.0.113.5:54321"
	req.Header.Set("X-Forwarded-For", "10.0.0.1")
	req.Header.Set("X-Real-IP", "10.0.0.2")

	if got := clientID(req, false); got != "203.0.113.5" {
		t.Fatalf("expected RemoteAddr-derived client id when trust disabled, got %q", got)
	}

	if got := clientID(req, true); got != "10.0.0.1" {
		t.Fatalf("expected forwarded header to be trusted when explicitly enabled, got %q", got)
	}
}
