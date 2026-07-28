package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ralleh-ai/ralleh-memory/internal/config"
	"github.com/ralleh-ai/ralleh-memory/internal/curate"
	"github.com/ralleh-ai/ralleh-memory/internal/govern"
	"github.com/ralleh-ai/ralleh-memory/internal/ingest"
	"github.com/ralleh-ai/ralleh-memory/internal/quality"
	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
	sqlitestore "github.com/ralleh-ai/ralleh-memory/internal/storage/sqlite"
)

type apiTestServer struct {
	server *httptest.Server
	store  *sqlitestore.Store
}

func newAPITestServer(t *testing.T) *apiTestServer {
	t.Helper()

	store, err := sqlitestore.New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new sqlite store: %v", err)
	}
	if err := store.ApplyMigrations(); err != nil {
		_ = store.Close()
		t.Fatalf("apply migrations: %v", err)
	}

	mux := http.NewServeMux()
	registerRoutes(mux, Dependencies{
		Ingest:  ingest.NewService(store),
		Curate:  curate.NewService(store),
		Govern:  govern.NewService(store),
		Search:  retrieve.NewService(store, store),
		Quality: quality.NewService(store),
		Health:  store,
	})

	ts := &apiTestServer{server: httptest.NewServer(mux), store: store}
	t.Cleanup(func() {
		ts.server.Close()
		if err := ts.store.Close(); err != nil {
			t.Fatalf("close sqlite store: %v", err)
		}
	})
	return ts
}

func TestMemoryAPIMalformedQueryParamsReturn400(t *testing.T) {
	ts := newAPITestServer(t)
	client := ts.server.Client()

	cases := []struct {
		name string
		path string
	}{
		{"search limit", "/v1/memory/search?q=test&limit=not-a-number"},
		{"search min_confidence", "/v1/memory/search?q=test&min_confidence=not-a-number"},
		{"graph depth", "/v1/memory/graph/mem-1?depth=not-a-number"},
		{"graph limit", "/v1/memory/graph/mem-1?limit=not-a-number"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doRaw(t, client, http.MethodGet, ts.server.URL+tc.path, nil, http.StatusBadRequest)
		})
	}
}

func TestMemoryAPIIntegrationLifecycle(t *testing.T) {
	ts := newAPITestServer(t)
	client := ts.server.Client()

	health := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/health", nil, http.StatusOK)
	if health["service"] != "rmemd" {
		t.Fatalf("unexpected health response: %+v", health)
	}

	ingestPayload := map[string]any{
		"event_id":       "evt-api-1",
		"event_type":     "task.completed",
		"environment_id": "api-test",
		"occurred_at":    "2026-05-23T05:00:00Z",
		"data":           map[string]any{"title": "API lifecycle smoke"},
	}
	ingestResp := doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/events/ingest", ingestPayload, http.StatusAccepted)
	if ingestResp["event_id"] != "evt-api-1" {
		t.Fatalf("unexpected ingest response: %+v", ingestResp)
	}
	doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/events/ingest", ingestPayload, http.StatusConflict)

	curatePayload := map[string]any{
		"object_id":      "mem-api-1",
		"type":           "decision",
		"content":        "Ralleh Memory API supports integration tests",
		"source_refs":    []string{"spec:api-integration"},
		"confidence":     0.85,
		"classification": "product",
		"envelope": map[string]any{
			"actor_id":    "api-test",
			"mutation_id": "mut-api-1",
			"signature":   "sig-api-1",
		},
	}
	curateResp := doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/memory/curate", curatePayload, http.StatusAccepted)
	memory := mapValue(t, curateResp, "memory")
	if memory["object_id"] != "mem-api-1" {
		t.Fatalf("unexpected curated memory: %+v", memory)
	}

	curatePayload2 := map[string]any{
		"object_id":      "mem-api-2",
		"type":           "decision",
		"content":        "HTTP lifecycle tests should include recall endpoints",
		"source_refs":    []string{"spec:api-integration"},
		"confidence":     0.82,
		"classification": "product",
		"agent":          "api-agent",
		"workspace":      "api-workspace",
		"envelope": map[string]any{
			"actor_id":    "api-test",
			"mutation_id": "mut-api-1b",
			"signature":   "sig-api-1b",
		},
	}
	doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/memory/curate", curatePayload2, http.StatusAccepted)

	correctPayload := map[string]any{
		"content":     "Ralleh Memory API supports HTTP lifecycle integration tests",
		"reason":      "Clarify API integration coverage",
		"source_refs": []string{"spec:api-integration"},
		"envelope": map[string]any{
			"actor_id":    "api-test",
			"mutation_id": "mut-api-2",
			"signature":   "sig-api-2",
		},
	}
	correctResp := doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/memory/mem-api-1/correct", correctPayload, http.StatusOK)
	corrected := mapValue(t, correctResp, "memory")
	if corrected["content"] != "Ralleh Memory API supports HTTP lifecycle integration tests" {
		t.Fatalf("unexpected corrected memory: %+v", corrected)
	}

	getResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/mem-api-1", nil, http.StatusOK)
	fetched := mapValue(t, getResp, "memory")
	if fetched["object_id"] != "mem-api-1" {
		t.Fatalf("unexpected fetched memory: %+v", fetched)
	}
	doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/missing-object", nil, http.StatusNotFound)

	searchResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/search?q=HTTP&status=accepted&min_confidence=0.8&include_events=true", nil, http.StatusOK)
	if got := int(searchResp["count"].(float64)); got < 1 {
		t.Fatalf("expected at least one search result, got %+v", searchResp)
	}
	searchFilters := mapValue(t, searchResp, "filters")
	if _, ok := searchFilters["agent"]; !ok {
		t.Fatalf("expected agent filter echo in search response, got %+v", searchFilters)
	}

	recallResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/recall?q=HTTP&agent=api-agent&workspace=api-workspace&min_confidence=0.8", nil, http.StatusOK)
	if got := int(recallResp["count"].(float64)); got != 1 {
		t.Fatalf("expected exactly one recall result with filters, got %+v", recallResp)
	}
	recallResults, ok := recallResp["results"].([]any)
	if !ok || len(recallResults) != 1 {
		t.Fatalf("expected one recall result payload, got %+v", recallResp)
	}
	recallResult, ok := recallResults[0].(map[string]any)
	if !ok {
		t.Fatalf("expected recall result map, got %T", recallResults[0])
	}
	if _, ok := recallResult["citations"]; !ok {
		t.Fatalf("expected recall citations, got %+v", recallResult)
	}

	relPayload := map[string]any{
		"object_id":      "mem-rel-1",
		"type":           "relationship",
		"schema_version": "v1",
		"content":        `{"source_id":"mem-api-1","relation":"RELATES_TO","target_id":"mem-api-2","confidence":0.92}`,
		"source_refs":    []string{"spec:api-integration"},
		"confidence":     0.92,
		"classification": "general",
		"scope":          "local",
		"visibility":     "workspace",
		"agent":          "api-agent",
		"workspace":      "api-workspace",
		"envelope": map[string]any{
			"actor_id":    "api-test",
			"mutation_id": "mut-api-rel-1",
			"signature":   "sig-api-rel-1",
		},
	}
	doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/memory/curate", relPayload, http.StatusAccepted)

	graphResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/graph/mem-api-1?depth=1&limit=10", nil, http.StatusOK)
	graphCounts := mapValue(t, graphResp, "count")
	if got := int(graphCounts["edges"].(float64)); got < 1 {
		t.Fatalf("expected graph edges, got %+v", graphResp)
	}
	graphResp2 := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/graph?object_id=mem-api-1&depth=1", nil, http.StatusOK)
	if graphResp2["object_id"] != "mem-api-1" {
		t.Fatalf("expected object_id=mem-api-1 in graph query response, got %+v", graphResp2)
	}

	relatedResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/related?object_id=mem-api-1&limit=5", nil, http.StatusOK)
	if got := int(relatedResp["count"].(float64)); got < 1 {
		t.Fatalf("expected related results, got %+v", relatedResp)
	}
	relatedResults, ok := relatedResp["results"].([]any)
	if !ok || len(relatedResults) == 0 {
		t.Fatalf("expected related results array, got %+v", relatedResp)
	}
	firstRelated, ok := relatedResults[0].(map[string]any)
	if !ok {
		t.Fatalf("expected related result map, got %T", relatedResults[0])
	}
	if firstRelated["retrieval_source"] != "memory_graph_related" {
		t.Fatalf("expected memory_graph_related retrieval source, got %+v", firstRelated)
	}

	conceptsResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/concepts?limit=10", nil, http.StatusOK)
	if got := int(conceptsResp["count"].(float64)); got < 1 {
		t.Fatalf("expected at least one concept, got %+v", conceptsResp)
	}
	concepts, ok := conceptsResp["concepts"].([]any)
	if !ok || len(concepts) == 0 {
		t.Fatalf("expected concepts array, got %+v", conceptsResp)
	}
	concept0, ok := concepts[0].(map[string]any)
	if !ok {
		t.Fatalf("expected concept map, got %T", concepts[0])
	}
	if _, ok := concept0["citations"]; !ok {
		t.Fatalf("expected concept citations, got %+v", concept0)
	}

	timelineResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/timeline?q=HTTP&include_events=true&limit=5", nil, http.StatusOK)
	if got := int(timelineResp["count"].(float64)); got < 1 {
		t.Fatalf("expected timeline entries, got %+v", timelineResp)
	}
	entries, ok := timelineResp["entries"].([]any)
	if !ok || len(entries) == 0 {
		t.Fatalf("expected timeline entries array, got %+v", timelineResp)
	}
	entry0, ok := entries[0].(map[string]any)
	if !ok {
		t.Fatalf("expected timeline entry map, got %T", entries[0])
	}
	if _, ok := entry0["citations"]; !ok {
		t.Fatalf("expected timeline citations, got %+v", entry0)
	}

	historyResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/mem-api-1/history?action=corrected", nil, http.StatusOK)
	if got := int(historyResp["count"].(float64)); got != 1 {
		t.Fatalf("expected one corrected history event, got %+v", historyResp)
	}

	metricsResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/quality/metrics", nil, http.StatusOK)
	metrics := mapValue(t, metricsResp, "metrics")
	if got := int(metrics["event_count"].(float64)); got != 1 {
		t.Fatalf("expected event_count=1, got %+v", metrics)
	}
	if got := int(metrics["memory_object_count"].(float64)); got != 3 {
		t.Fatalf("expected memory_object_count=3, got %+v", metrics)
	}
	if got := int(metrics["correction_count"].(float64)); got != 1 {
		t.Fatalf("expected correction_count=1, got %+v", metrics)
	}

	reportResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/quality/report", nil, http.StatusOK)
	report := mapValue(t, reportResp, "report")
	slo, ok := report["slo"].([]any)
	if !ok || len(slo) == 0 {
		t.Fatalf("expected non-empty SLO report, got %+v", report)
	}
}

func TestMemoryAPIRateLimiter(t *testing.T) {
	store, err := sqlitestore.New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new sqlite store: %v", err)
	}
	if err := store.ApplyMigrations(); err != nil {
		_ = store.Close()
		t.Fatalf("apply migrations: %v", err)
	}
	mux := http.NewServeMux()
	registerRoutes(mux, Dependencies{
		Search:             retrieve.NewService(store, store),
		Quality:            quality.NewService(store),
		Health:             store,
		APIKey:             "secret-test-token",
		MaxBodyBytes:       1024,
		RateLimitPerMinute: 1,
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(func() {
		ts.Close()
		if err := store.Close(); err != nil {
			t.Fatalf("close sqlite store: %v", err)
		}
	})
	client := ts.Client()
	headers := map[string]string{"Authorization": "Bearer secret-test-token"}

	doRawWithHeaders(t, client, http.MethodGet, ts.URL+"/v1/memory/search?q=test", nil, headers, http.StatusOK)
	doRawWithHeaders(t, client, http.MethodGet, ts.URL+"/v1/memory/search?q=test", nil, headers, http.StatusTooManyRequests)
}

func TestMemoryAPIIntegrationAgentIsolationSharedWorkspaceMatrix(t *testing.T) {
	ts := newAPITestServer(t)
	client := ts.server.Client()

	seed := []map[string]any{
		{
			"object_id":      "mem-matrix-a1",
			"type":           "decision",
			"content":        "OpenClaw agent-a remembers shared workspace deployment constraints",
			"source_refs":    []string{"spec:matrix"},
			"confidence":     0.91,
			"classification": "operations",
			"agent":          "agent-a",
			"workspace":      "shared-ws",
			"envelope": map[string]any{
				"actor_id":    "matrix-test",
				"mutation_id": "mut-matrix-a1",
				"signature":   "sig-matrix-a1",
			},
		},
		{
			"object_id":      "mem-matrix-b1",
			"type":           "decision",
			"content":        "OpenClaw agent-b remembers shared workspace deployment constraints",
			"source_refs":    []string{"spec:matrix"},
			"confidence":     0.9,
			"classification": "operations",
			"agent":          "agent-b",
			"workspace":      "shared-ws",
			"envelope": map[string]any{
				"actor_id":    "matrix-test",
				"mutation_id": "mut-matrix-b1",
				"signature":   "sig-matrix-b1",
			},
		},
		{
			"object_id":      "mem-matrix-a2",
			"type":           "decision",
			"content":        "OpenClaw agent-a private workspace-only recall note",
			"source_refs":    []string{"spec:matrix"},
			"confidence":     0.89,
			"classification": "operations",
			"agent":          "agent-a",
			"workspace":      "agent-a-private",
			"envelope": map[string]any{
				"actor_id":    "matrix-test",
				"mutation_id": "mut-matrix-a2",
				"signature":   "sig-matrix-a2",
			},
		},
	}
	for _, payload := range seed {
		doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/memory/curate", payload, http.StatusAccepted)
	}

	agentARecall := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/recall?q=OpenClaw&agent=agent-a&workspace=shared-ws&min_confidence=0.8", nil, http.StatusOK)
	if got := int(agentARecall["count"].(float64)); got != 1 {
		t.Fatalf("expected one shared workspace result for agent-a, got %+v", agentARecall)
	}

	sharedOnlyRecall := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/recall?q=OpenClaw&workspace=shared-ws&min_confidence=0.8", nil, http.StatusOK)
	if got := int(sharedOnlyRecall["count"].(float64)); got != 2 {
		t.Fatalf("expected two shared workspace results without agent filter, got %+v", sharedOnlyRecall)
	}

	privateRecall := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/recall?q=private&agent=agent-a&workspace=agent-a-private&min_confidence=0.8", nil, http.StatusOK)
	if got := int(privateRecall["count"].(float64)); got != 1 {
		t.Fatalf("expected one private workspace result, got %+v", privateRecall)
	}

	relPayload := map[string]any{
		"object_id":      "mem-matrix-rel-1",
		"type":           "relationship",
		"schema_version": "v1",
		"content":        `{"source_id":"mem-matrix-a1","relation":"RELATES_TO","target_id":"mem-matrix-b1","confidence":0.93}`,
		"source_refs":    []string{"spec:matrix"},
		"confidence":     0.93,
		"classification": "general",
		"scope":          "local",
		"visibility":     "workspace",
		"workspace":      "shared-ws",
		"envelope": map[string]any{
			"actor_id":    "matrix-test",
			"mutation_id": "mut-matrix-rel-1",
			"signature":   "sig-matrix-rel-1",
		},
	}
	doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/memory/curate", relPayload, http.StatusAccepted)

	graphResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/graph/mem-matrix-a1?depth=1&limit=10", nil, http.StatusOK)
	graphCounts := mapValue(t, graphResp, "count")
	if got := int(graphCounts["edges"].(float64)); got < 1 {
		t.Fatalf("expected graph edge in matrix test, got %+v", graphResp)
	}

	conceptsResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/concepts?limit=5", nil, http.StatusOK)
	if got := int(conceptsResp["count"].(float64)); got < 1 {
		t.Fatalf("expected concepts in matrix test, got %+v", conceptsResp)
	}
}

func TestMemoryAPIAuthAndBodyLimit(t *testing.T) {
	store, err := sqlitestore.New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new sqlite store: %v", err)
	}
	if err := store.ApplyMigrations(); err != nil {
		_ = store.Close()
		t.Fatalf("apply migrations: %v", err)
	}
	mux := http.NewServeMux()
	registerRoutes(mux, Dependencies{
		Ingest:  ingest.NewService(store),
		Curate:  curate.NewService(store),
		Govern:  govern.NewService(store),
		Search:  retrieve.NewService(store, store),
		Quality: quality.NewService(store),
		Health:  store,
		APIKeys: []config.APIKeyConfig{
			{Name: "read", Token: "read-token", Scopes: []string{"read"}},
			{Name: "write", Token: "write-token", Scopes: []string{"read", "write"}},
		},
		MaxBodyBytes: 32,
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(func() {
		ts.Close()
		if err := store.Close(); err != nil {
			t.Fatalf("close sqlite store: %v", err)
		}
	})
	client := ts.Client()

	doJSON(t, client, http.MethodGet, ts.URL+"/v1/health", nil, http.StatusOK)
	unauth := doJSON(t, client, http.MethodGet, ts.URL+"/v1/memory/search?q=test", nil, http.StatusUnauthorized)
	if unauth["message"] != "missing or invalid bearer token for required scope: read" {
		t.Fatalf("unexpected auth response: %+v", unauth)
	}
	doRawWithHeaders(t, client, http.MethodGet, ts.URL+"/v1/memory/search?q=test", nil, map[string]string{"Authorization": "Bearer read-token"}, http.StatusOK)
	doRawWithHeaders(t, client, http.MethodPost, ts.URL+"/v1/events/ingest", []byte(`{"event_id":"evt-read-only"}`), map[string]string{"Authorization": "Bearer read-token", "Content-Type": "application/json"}, http.StatusUnauthorized)
	doRawWithHeaders(t, client, http.MethodPost, ts.URL+"/v1/events/ingest", []byte(`{"event_id":"`+strings.Repeat("x", 64)+`"}`), map[string]string{"Authorization": "Bearer write-token", "Content-Type": "application/json"}, http.StatusRequestEntityTooLarge)
}

func TestMemoryAPIIntegrationValidation(t *testing.T) {
	ts := newAPITestServer(t)
	client := ts.server.Client()

	doRaw(t, client, http.MethodPost, ts.server.URL+"/v1/events/ingest", []byte(`{"event_id":`), http.StatusBadRequest)
	doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/events/ingest", nil, http.StatusMethodNotAllowed)
	secretEvent := map[string]any{
		"event_id":       "evt-secret",
		"event_type":     "task.completed",
		"environment_id": "api-test",
		"data":           map[string]any{"token": "ghp_" + strings.Repeat("a", 24)},
	}
	doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/events/ingest", secretEvent, http.StatusBadRequest)

	badCurate := map[string]any{
		"type":           "decision",
		"content":        "Missing approved source refs",
		"source_refs":    []string{"bad-prefix:123"},
		"classification": "product",
	}
	doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/memory/curate", badCurate, http.StatusBadRequest)

	badCorrection := map[string]any{
		"content": "Will fail because envelope is missing",
		"reason":  "Envelope is intentionally absent",
	}
	doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/memory/missing/correct", badCorrection, http.StatusBadRequest)
}

func TestMemoryAPIGovernanceEnvelopeParity(t *testing.T) {
	ts := newAPITestServer(t)
	client := ts.server.Client()

	curatePayload := map[string]any{
		"object_id":   "mem-govern-1",
		"type":        "conversation",
		"content":     "Captured onboarding discussion outcomes",
		"source_refs": []string{"chat:onboarding"},
		"confidence":  0.72,
	}
	doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/memory/curate", curatePayload, http.StatusAccepted)

	correctPayload := map[string]any{
		"content": "Captured onboarding discussion outcomes and follow-up actions",
		"reason":  "Add the missing follow-up actions from the same discussion",
		"envelope": map[string]any{
			"actor_id":    "api-govern-test",
			"mutation_id": "mut-govern-2",
			"signature":   "sig-govern-2",
		},
	}
	doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/memory/mem-govern-1/correct", correctPayload, http.StatusOK)

	deprecatePayload := map[string]any{
		"reason": "Superseded by a structured summary memory entry",
		"envelope": map[string]any{
			"actor_id":    "api-govern-test",
			"mutation_id": "mut-govern-3",
			"signature":   "sig-govern-3",
		},
	}
	doJSON(t, client, http.MethodPost, ts.server.URL+"/v1/memory/mem-govern-1/deprecate", deprecatePayload, http.StatusOK)

	historyResp := doJSON(t, client, http.MethodGet, ts.server.URL+"/v1/memory/mem-govern-1/history", nil, http.StatusOK)
	events, ok := historyResp["events"].([]any)
	if !ok || len(events) != 3 {
		t.Fatalf("expected 3 history events, got %+v", historyResp)
	}

	byAction := map[string]map[string]any{}
	for _, raw := range events {
		ev, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("expected history event object, got %T", raw)
		}
		action, _ := ev["action"].(string)
		byAction[action] = ev
	}

	curated := byAction["curated"]
	if curated["actor_id"] != "system" {
		t.Fatalf("expected curated actor_id system default, got %+v", curated)
	}
	if curated["signature"] != "unsigned" {
		t.Fatalf("expected curated signature unsigned default, got %+v", curated)
	}

	corrected := byAction["corrected"]
	if corrected["actor_id"] != "api-govern-test" || corrected["mutation_id"] != "mut-govern-2" || corrected["signature"] != "sig-govern-2" {
		t.Fatalf("expected corrected governance envelope fields, got %+v", corrected)
	}

	deprecated := byAction["deprecated"]
	if deprecated["actor_id"] != "api-govern-test" || deprecated["mutation_id"] != "mut-govern-3" || deprecated["signature"] != "sig-govern-3" {
		t.Fatalf("expected deprecated governance envelope fields, got %+v", deprecated)
	}
}

func doJSON(t *testing.T, client *http.Client, method, url string, body any, wantStatus int) map[string]any {
	t.Helper()

	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
	}
	return doRaw(t, client, method, url, raw, wantStatus)
}

func doRaw(t *testing.T, client *http.Client, method, url string, body []byte, wantStatus int) map[string]any {
	t.Helper()
	return doRawWithHeaders(t, client, method, url, body, nil, wantStatus)
}

func doRawWithHeaders(t *testing.T, client *http.Client, method, url string, body []byte, headers map[string]string, wantStatus int) map[string]any {
	t.Helper()

	req, err := http.NewRequestWithContext(context.Background(), method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Fatalf("close response body: %v", err)
		}
	}()

	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode response body: %v", err)
	}
	if resp.StatusCode != wantStatus {
		t.Fatalf("unexpected status for %s %s: got=%d want=%d payload=%+v", method, url, resp.StatusCode, wantStatus, payload)
	}
	return payload
}

func mapValue(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	value, ok := m[key].(map[string]any)
	if !ok {
		t.Fatalf("expected %q to be an object, got %T in %+v", key, m[key], m)
	}
	return value
}
