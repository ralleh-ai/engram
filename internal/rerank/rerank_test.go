package rerank

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
)

func candSet() []retrieve.SearchResult {
	return []retrieve.SearchResult{
		{"object_id": "a", "content": "apple pie recipe"},
		{"object_id": "b", "content": "banana bread recipe"},
		{"object_id": "c", "content": "carrot cake recipe"},
	}
}

func TestNewReranker_DisabledReturnsNoop(t *testing.T) {
	r, err := NewReranker(Config{Enabled: false})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := r.(NoopReranker); !ok {
		t.Fatalf("expected NoopReranker, got %T", r)
	}
	out, err := r.Rerank(context.Background(), "query", candSet())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out) != 3 || out[0]["object_id"] != "a" {
		t.Fatalf("expected passthrough order, got %v", out)
	}
}

func TestNewReranker_UnknownProviderErrors(t *testing.T) {
	_, err := NewReranker(Config{Enabled: true, Provider: "vendor-x"})
	if err == nil {
		t.Fatalf("expected error for unknown provider")
	}
}

func TestNewReranker_HTTPMissingBaseURL(t *testing.T) {
	_, err := NewReranker(Config{Enabled: true, Provider: "http"})
	if err == nil {
		t.Fatalf("expected error for missing base_url")
	}
}

func TestHTTPReranker_ScoresFormReordersCandidates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rerankRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.Query != "carrot" {
			t.Fatalf("expected query 'carrot', got %q", req.Query)
		}
		if len(req.Candidates) != 3 {
			t.Fatalf("expected 3 candidates, got %d", len(req.Candidates))
		}
		// Score candidate index 2 (carrot cake) highest.
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rerankResponse{Scores: []float64{0.1, 0.2, 0.9}})
	}))
	defer srv.Close()

	reranker, err := NewReranker(Config{Enabled: true, Provider: "http", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out, err := reranker.Rerank(context.Background(), "carrot", candSet())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out) != 3 {
		t.Fatalf("expected 3 results, got %d", len(out))
	}
	if out[0]["object_id"] != "c" {
		t.Fatalf("expected carrot (c) ranked first, got %v", out[0]["object_id"])
	}
	if out[0]["rank_source"] != "rerank_http" {
		t.Fatalf("expected rank_source=rerank_http, got %v", out[0]["rank_source"])
	}
	if out[0]["rerank_score"] != 0.9 {
		t.Fatalf("expected rerank_score=0.9, got %v", out[0]["rerank_score"])
	}
}

func TestHTTPReranker_ResultsFormReordersCandidates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := 0.77
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rerankResponse{
			Results: []rerankResultItem{
				{ID: "1", Score: &s},
				{ID: "0"},
				{ID: "2"},
			},
		})
	}))
	defer srv.Close()

	reranker, err := NewReranker(Config{Enabled: true, Provider: "http", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out, err := reranker.Rerank(context.Background(), "q", candSet())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out[0]["object_id"] != "b" {
		t.Fatalf("expected b first, got %v", out[0]["object_id"])
	}
	if out[0]["rerank_score"] != 0.77 {
		t.Fatalf("expected rerank_score=0.77, got %v", out[0]["rerank_score"])
	}
}

func TestHTTPReranker_EndpointFailureDegradesGracefully(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()

	reranker, err := NewReranker(Config{Enabled: true, Provider: "http", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	original := candSet()
	out, err := reranker.Rerank(context.Background(), "q", original)
	if err == nil {
		t.Fatalf("expected error from failing endpoint")
	}
	if len(out) != len(original) {
		t.Fatalf("expected same-length passthrough, got %d", len(out))
	}
	for i := range out {
		if out[i]["object_id"] != original[i]["object_id"] {
			t.Fatalf("expected original order preserved at index %d", i)
		}
	}
}

func TestHTTPReranker_MalformedResponseDegradesGracefully(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"not_scores_or_results": true}`))
	}))
	defer srv.Close()

	reranker, err := NewReranker(Config{Enabled: true, Provider: "http", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	original := candSet()
	out, err := reranker.Rerank(context.Background(), "q", original)
	if err == nil {
		t.Fatalf("expected error for malformed response")
	}
	if len(out) != len(original) || out[0]["object_id"] != original[0]["object_id"] {
		t.Fatalf("expected passthrough order preserved, got %v", out)
	}
}

func TestHTTPReranker_ScoresLengthMismatchDegradesGracefully(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rerankResponse{Scores: []float64{0.1, 0.2}})
	}))
	defer srv.Close()

	reranker, err := NewReranker(Config{Enabled: true, Provider: "http", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	original := candSet()
	out, err := reranker.Rerank(context.Background(), "q", original)
	if err == nil {
		t.Fatalf("expected error for scores length mismatch")
	}
	if len(out) != len(original) {
		t.Fatalf("expected passthrough length, got %d", len(out))
	}
}

func TestHTTPReranker_EmptyCandidatesNoop(t *testing.T) {
	reranker, err := NewReranker(Config{Enabled: true, Provider: "http", BaseURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out, err := reranker.Rerank(context.Background(), "q", nil)
	if err != nil {
		t.Fatalf("unexpected error for empty candidates: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected empty output, got %v", out)
	}
}
