// Package rerank provides an optional reranking stage that re-scores the
// top-k candidates produced by hybrid retrieval (internal/retrieve.Service)
// before the final, requested-limit result set is returned to callers.
//
// Reranking is config-gated (retrieval.rerank.enabled) and defaults to a
// no-op passthrough that preserves existing hybrid-retrieval ordering and
// behavior when disabled or unconfigured.
package rerank

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
)

// Reranker re-scores a candidate set for a given query and returns a
// re-ordered slice. Implementations must be safe to call with an empty
// candidates slice and must not mutate the input slice's backing array in a
// way that surprises the caller (returning a new slice is preferred).
type Reranker interface {
	Rerank(ctx context.Context, query string, candidates []retrieve.SearchResult) ([]retrieve.SearchResult, error)
}

// NoopReranker returns candidates unchanged. It is the default behavior when
// reranking is disabled or unconfigured, preserving existing hybrid-retrieval
// ordering exactly.
type NoopReranker struct{}

func (NoopReranker) Rerank(_ context.Context, _ string, candidates []retrieve.SearchResult) ([]retrieve.SearchResult, error) {
	return candidates, nil
}

// Config mirrors the `retrieval.rerank` YAML/env config block used to
// select and construct a reranker.
type Config struct {
	Enabled   bool   `yaml:"enabled"`
	Provider  string `yaml:"provider"` // "http" (only supported provider today)
	BaseURL   string `yaml:"base_url"`
	Model     string `yaml:"model"`
	APIKey    string `yaml:"api_key"`
	TimeoutMs int    `yaml:"timeout_ms"`
}

// NewReranker selects and constructs a Reranker from cfg. When cfg.Enabled
// is false, it returns NoopReranker regardless of other fields, so a
// misconfigured-but-disabled block never breaks search.
func NewReranker(cfg Config) (Reranker, error) {
	if !cfg.Enabled {
		return NoopReranker{}, nil
	}
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	switch provider {
	case "", "http":
		return NewHTTPReranker(cfg)
	default:
		return nil, fmt.Errorf("retrieval.rerank.provider is not supported: %q (expected http)", cfg.Provider)
	}
}

// HTTPReranker calls a generic HTTP reranking endpoint.
//
// Wire contract (documented here as the canonical spec for any compatible
// server implementation):
//
//	POST <base_url>
//	Content-Type: application/json
//	Authorization: Bearer <api_key>   (only sent when api_key is non-empty)
//
//	Request body:
//	{
//	  "model": "<model>",             // from retrieval.rerank.model, may be empty
//	  "query": "<query text>",
//	  "candidates": [
//	    {"id": "<candidate index as string, \"0\".. \"n-1\">", "text": "<candidate text>"}
//	  ]
//	}
//
//	Response body (either form is accepted):
//	  Form A — scores aligned to the request's candidate order:
//	  {"scores": [0.83, 0.12, 0.51, ...]}
//
//	  Form B — explicit reordering with optional scores, referencing the
//	  candidate "id" values sent in the request:
//	  {"results": [{"id": "2", "score": 0.91}, {"id": "0", "score": 0.44}, ...]}
//
// The candidate "text" sent to the endpoint is built from each result's
// "content" field (falling back to "type"/"classification" when content is
// empty) so the wire format stays simple and provider-agnostic: the server
// only ever sees plain query + candidate text pairs, never the full
// retrieval result shape.
//
// On any transport error, non-2xx status, or malformed/short response body,
// HTTPReranker.Rerank degrades gracefully: it returns the original
// pre-rerank candidate ordering unchanged, plus a wrapped error so the
// caller can log/flag the degraded diagnostic instead of failing the whole
// search or silently swallowing the failure.
type HTTPReranker struct {
	cfg    Config
	client *http.Client
}

// NewHTTPReranker constructs an HTTPReranker. base_url is required.
func NewHTTPReranker(cfg Config) (*HTTPReranker, error) {
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		return nil, fmt.Errorf("retrieval.rerank.base_url is required when retrieval.rerank.provider=http")
	}
	timeout := time.Duration(cfg.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	cfg.BaseURL = base
	return &HTTPReranker{cfg: cfg, client: &http.Client{Timeout: timeout}}, nil
}

type rerankCandidate struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type rerankRequest struct {
	Model      string            `json:"model,omitempty"`
	Query      string            `json:"query"`
	Candidates []rerankCandidate `json:"candidates"`
}

type rerankResultItem struct {
	ID    string   `json:"id"`
	Score *float64 `json:"score,omitempty"`
}

type rerankResponse struct {
	Scores  []float64          `json:"scores,omitempty"`
	Results []rerankResultItem `json:"results,omitempty"`
}

// Rerank calls the configured HTTP endpoint to re-score/re-order candidates.
// On any failure it returns the original ordering unchanged along with a
// non-nil error describing the degradation, so callers can log a clear
// diagnostic and continue serving results instead of crashing or silently
// hiding the failure.
func (h *HTTPReranker) Rerank(ctx context.Context, query string, candidates []retrieve.SearchResult) ([]retrieve.SearchResult, error) {
	if h == nil {
		return candidates, fmt.Errorf("rerank: http reranker is not initialized")
	}
	if len(candidates) == 0 {
		return candidates, nil
	}

	reqCandidates := make([]rerankCandidate, len(candidates))
	for i, c := range candidates {
		reqCandidates[i] = rerankCandidate{ID: fmt.Sprintf("%d", i), Text: candidateText(c)}
	}
	reqBody := rerankRequest{Model: h.cfg.Model, Query: query, Candidates: reqCandidates}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return candidates, fmt.Errorf("rerank: marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.cfg.BaseURL, bytes.NewReader(body))
	if err != nil {
		return candidates, fmt.Errorf("rerank: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(h.cfg.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+h.cfg.APIKey)
	}

	resp, err := h.client.Do(req)
	if err != nil {
		return candidates, fmt.Errorf("rerank: call endpoint: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return candidates, fmt.Errorf("rerank: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return candidates, fmt.Errorf("rerank: endpoint returned status=%d body=%s", resp.StatusCode, truncate(string(raw), 500))
	}

	var parsed rerankResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return candidates, fmt.Errorf("rerank: decode response: %w", err)
	}

	reordered, scores, err := applyRerankResponse(candidates, parsed)
	if err != nil {
		return candidates, fmt.Errorf("rerank: %w", err)
	}

	for i := range reordered {
		if score, ok := scores[i]; ok {
			reordered[i]["rerank_score"] = score
		}
		reordered[i]["rank_source"] = "rerank_http"
	}
	return reordered, nil
}

// applyRerankResponse interprets either response form and returns the
// reordered candidates plus a parallel slice of scores (index-aligned to the
// returned candidates, using -1-free presence via the ok bool in the caller
// loop is avoided; instead we return a map keyed by output index).
func applyRerankResponse(candidates []retrieve.SearchResult, parsed rerankResponse) ([]retrieve.SearchResult, map[int]float64, error) {
	scores := map[int]float64{}

	if len(parsed.Results) > 0 {
		type scored struct {
			idx   int
			score float64
			has   bool
		}
		ordered := make([]scored, 0, len(parsed.Results))
		for _, item := range parsed.Results {
			idx, err := indexFromID(item.ID, len(candidates))
			if err != nil {
				return nil, nil, err
			}
			s := scored{idx: idx}
			if item.Score != nil {
				s.score = *item.Score
				s.has = true
			}
			ordered = append(ordered, s)
		}
		out := make([]retrieve.SearchResult, 0, len(ordered))
		for i, s := range ordered {
			out = append(out, candidates[s.idx])
			if s.has {
				scores[i] = s.score
			}
		}
		return out, scores, nil
	}

	if len(parsed.Scores) > 0 {
		if len(parsed.Scores) != len(candidates) {
			return nil, nil, fmt.Errorf("scores length (%d) does not match candidate count (%d)", len(parsed.Scores), len(candidates))
		}
		type indexedScore struct {
			idx   int
			score float64
		}
		indexed := make([]indexedScore, len(candidates))
		for i, s := range parsed.Scores {
			indexed[i] = indexedScore{idx: i, score: s}
		}
		sort.SliceStable(indexed, func(i, j int) bool { return indexed[i].score > indexed[j].score })
		out := make([]retrieve.SearchResult, 0, len(indexed))
		for i, is := range indexed {
			out = append(out, candidates[is.idx])
			scores[i] = is.score
		}
		return out, scores, nil
	}

	return nil, nil, fmt.Errorf("response contained neither \"scores\" nor \"results\"")
}

func indexFromID(id string, n int) (int, error) {
	var idx int
	if _, err := fmt.Sscanf(strings.TrimSpace(id), "%d", &idx); err != nil {
		return 0, fmt.Errorf("invalid candidate id %q in response", id)
	}
	if idx < 0 || idx >= n {
		return 0, fmt.Errorf("candidate id %q out of range for %d candidates", id, n)
	}
	return idx, nil
}

func candidateText(r retrieve.SearchResult) string {
	if v, ok := r["content"]; ok {
		if s := asString(v); s != "" {
			return s
		}
	}
	if v, ok := r["type"]; ok {
		if s := asString(v); s != "" {
			return s
		}
	}
	if v, ok := r["classification"]; ok {
		return asString(v)
	}
	return ""
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprintf("%v", v))
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
