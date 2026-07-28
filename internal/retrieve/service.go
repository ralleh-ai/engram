package retrieve

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/citations"
	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/telemetry"
)

type SearchResult = map[string]any

type Query struct {
	Text          string
	Status        string
	MinConfidence float64
	Agent         string
	Workspace     string
	Limit         int
	Cursor        string
	ObjectID      string
	IncludeEvents bool
}

type Response struct {
	Results    []SearchResult
	NextCursor string
}

type ConceptsResponse struct {
	Concepts   []SearchResult
	NextCursor string
}

type TimelineResponse struct {
	Entries    []SearchResult
	NextCursor string
}

type GraphResponse struct {
	Nodes []SearchResult
	Edges []SearchResult
}

type memorySearcher interface {
	SearchMemoryObjects(ctx context.Context, q Query) ([]SearchResult, string, error)
}

type memoryGetter interface {
	GetMemoryObject(ctx context.Context, objectID string) (models.MemoryObject, error)
}

type eventSearcher interface {
	SearchEvents(ctx context.Context, query string, limit int) ([]SearchResult, error)
}

type semanticSearcher interface {
	SearchSemantic(ctx context.Context, q Query) ([]SearchResult, error)
}

type latencyRecorder interface {
	RecordLatency(ctx context.Context, operation string, latency time.Duration)
}

type graphSearcher interface {
	Graph(ctx context.Context, objectID string, depth, limit int) (GraphResponse, error)
}

// Reranker re-scores the top-k hybrid candidate set for a query. See
// internal/rerank for the pluggable implementations (no-op passthrough,
// HTTP-based reranker). Kept as a local interface here to avoid an import
// cycle between internal/retrieve and internal/rerank.
type Reranker interface {
	Rerank(ctx context.Context, query string, candidates []SearchResult) ([]SearchResult, error)
}

// rerankCandidateWindow is how many top hybrid results are handed to the
// reranker for re-scoring before trimming down to the requested Limit.
const rerankCandidateWindow = 20

type Service struct {
	memory   memorySearcher
	getter   memoryGetter
	events   eventSearcher
	semantic semanticSearcher
	graph    graphSearcher
	recorder latencyRecorder
	reranker Reranker
}

func NewService(memory memorySearcher, events eventSearcher, semantic ...semanticSearcher) *Service {
	svc := &Service{memory: memory, events: events}
	if getter, ok := memory.(memoryGetter); ok {
		svc.getter = getter
	}
	if len(semantic) > 0 {
		svc.semantic = semantic[0]
	}
	if graph, ok := memory.(graphSearcher); ok {
		svc.graph = graph
	}
	return svc
}

func (s *Service) SetLatencyRecorder(recorder latencyRecorder) {
	if s == nil {
		return
	}
	s.recorder = recorder
}

// SetReranker installs an optional reranking stage applied to the top-k
// hybrid search results before they are returned. Passing nil is equivalent
// to leaving reranking unconfigured (no-op passthrough); callers wiring a
// disabled config should not call this at all, or should pass a
// rerank.NoopReranker.
func (s *Service) SetReranker(reranker Reranker) {
	if s == nil {
		return
	}
	s.reranker = reranker
}

func (s *Service) Search(ctx context.Context, q Query) (out Response, err error) {
	start := time.Now()
	ctx, span := telemetry.Start(ctx, "retrieve.search")
	defer func() {
		telemetry.Observe("search", start, err)
		telemetry.End(span, err)
		if s != nil && s.recorder != nil {
			s.recorder.RecordLatency(ctx, "retrieve.search", time.Since(start))
		}
	}()

	if s == nil || s.memory == nil {
		return Response{Results: []SearchResult{}}, nil
	}

	memoryResults, nextCursor, err := s.memory.SearchMemoryObjects(ctx, q)
	if err != nil {
		return Response{}, err
	}
	for i := range memoryResults {
		memoryResults[i]["rank_score"] = scoreMemory(memoryResults[i], q)
	}

	results := make([]SearchResult, 0, len(memoryResults)+5)
	seen := map[string]struct{}{}
	if s.semantic != nil && strings.TrimSpace(q.Text) != "" {
		semanticResults, err := s.semantic.SearchSemantic(ctx, q)
		if err != nil {
			return Response{}, err
		}
		for _, result := range semanticResults {
			if objID := asString(result["object_id"]); objID != "" {
				seen[objID] = struct{}{}
			}
			results = append(results, result)
		}
	}
	for _, result := range memoryResults {
		objID := asString(result["object_id"])
		if objID != "" {
			if _, ok := seen[objID]; ok {
				continue
			}
			seen[objID] = struct{}{}
		}
		results = append(results, result)
	}

	results = s.applyRerank(ctx, q, results)

	if q.IncludeEvents && s.events != nil {
		eventLimit := q.Limit / 2
		if eventLimit < 1 {
			eventLimit = 3
		}
		if eventLimit > 10 {
			eventLimit = 10
		}

		eventResults, err := s.events.SearchEvents(ctx, q.Text, eventLimit)
		if err != nil {
			return Response{}, err
		}
		for _, ev := range eventResults {
			eventID := strings.TrimSpace(asString(ev["event_id"]))
			ev["retrieval_source"] = "ingested_events"
			ev["rank_score"] = scoreEvent(ev, q)
			ev["citations"] = []map[string]any{citations.Make("event", "ingested_events/"+eventID)}
			results = append(results, ev)
		}
	}

	return Response{Results: results, NextCursor: nextCursor}, nil
}

func (s *Service) Recall(ctx context.Context, q Query) (Response, error) {
	return s.Search(ctx, q)
}

func (s *Service) Related(ctx context.Context, q Query) (Response, error) {
	if s == nil || s.memory == nil {
		return Response{Results: []SearchResult{}}, nil
	}
	if s.graph != nil && strings.TrimSpace(q.ObjectID) != "" {
		graph, err := s.graph.Graph(ctx, strings.TrimSpace(q.ObjectID), 1, normalizeLimit(q.Limit, 20, 100))
		if err == nil && len(graph.Nodes) > 0 {
			filtered := make([]SearchResult, 0, len(graph.Nodes))
			for _, n := range graph.Nodes {
				if strings.EqualFold(asString(n["object_id"]), strings.TrimSpace(q.ObjectID)) {
					continue
				}
				n["retrieval_source"] = "memory_graph_related"
				filtered = append(filtered, n)
				if len(filtered) >= normalizeLimit(q.Limit, 20, 100) {
					break
				}
			}
			if len(filtered) > 0 {
				return Response{Results: filtered, NextCursor: ""}, nil
			}
		}
	}
	q.ObjectID = strings.TrimSpace(q.ObjectID)
	q.Text = strings.TrimSpace(q.Text)
	if q.ObjectID != "" && q.Text == "" && s.getter != nil {
		obj, err := s.getter.GetMemoryObject(ctx, q.ObjectID)
		if err != nil {
			return Response{}, err
		}
		q.Text = strings.TrimSpace(obj.Classification)
		if q.Text == "" {
			q.Text = strings.TrimSpace(obj.Type)
		}
		if q.Text == "" {
			q.Text = strings.TrimSpace(obj.Content)
		}
		if strings.TrimSpace(q.Agent) == "" {
			q.Agent = strings.TrimSpace(obj.Agent)
		}
		if strings.TrimSpace(q.Workspace) == "" {
			q.Workspace = strings.TrimSpace(obj.Workspace)
		}
	}
	if q.Text == "" {
		return Response{Results: []SearchResult{}, NextCursor: ""}, nil
	}

	baseLimit := normalizeLimit(q.Limit, 20, 100)
	searchQ := q
	searchQ.Limit = baseLimit + 1
	searchQ.IncludeEvents = false

	resp, err := s.Search(ctx, searchQ)
	if err != nil {
		return Response{}, err
	}

	filtered := make([]SearchResult, 0, len(resp.Results))
	for _, r := range resp.Results {
		if r == nil {
			continue
		}
		if q.ObjectID != "" && strings.EqualFold(asString(r["object_id"]), q.ObjectID) {
			continue
		}
		if strings.TrimSpace(asString(r["object_id"])) == "" {
			continue
		}
		r["retrieval_source"] = "memory_related"
		filtered = append(filtered, r)
		if len(filtered) >= baseLimit {
			break
		}
	}

	return Response{Results: filtered, NextCursor: resp.NextCursor}, nil
}

func (s *Service) Concepts(ctx context.Context, q Query) (ConceptsResponse, error) {
	if s == nil || s.memory == nil {
		return ConceptsResponse{Concepts: []SearchResult{}}, nil
	}

	conceptOffset := parseCursor(q.Cursor)
	pageSize := normalizeLimit(q.Limit, 20, 100)

	scanQ := q
	scanQ.Cursor = ""
	scanQ.Limit = 100

	allResults := make([]SearchResult, 0, 128)
	for i := 0; i < 10; i++ {
		page, nextCursor, err := s.memory.SearchMemoryObjects(ctx, scanQ)
		if err != nil {
			return ConceptsResponse{}, err
		}
		allResults = append(allResults, page...)
		if strings.TrimSpace(nextCursor) == "" {
			break
		}
		scanQ.Cursor = nextCursor
	}

	type conceptAgg struct {
		name       string
		count      int
		sumConf    float64
		objectIDs  []string
		citations  []map[string]any
		citationIx map[string]struct{}
	}

	byConcept := map[string]*conceptAgg{}
	for _, r := range allResults {
		concept := strings.TrimSpace(asString(r["classification"]))
		if concept == "" {
			concept = strings.TrimSpace(asString(r["type"]))
		}
		if concept == "" {
			continue
		}
		key := strings.ToLower(concept)
		agg, ok := byConcept[key]
		if !ok {
			agg = &conceptAgg{name: concept, citationIx: map[string]struct{}{}}
			byConcept[key] = agg
		}
		agg.count++
		if conf, ok := r["confidence"].(float64); ok {
			agg.sumConf += conf
		}
		if objectID := strings.TrimSpace(asString(r["object_id"])); objectID != "" {
			agg.objectIDs = append(agg.objectIDs, objectID)
			citationPath := "memory_objects/" + objectID
			if _, seen := agg.citationIx[citationPath]; !seen {
				agg.citationIx[citationPath] = struct{}{}
				agg.citations = append(agg.citations, citations.Make("memory_object", citationPath))
			}
		}
	}

	concepts := make([]SearchResult, 0, len(byConcept))
	for _, agg := range byConcept {
		avgConfidence := 0.0
		if agg.count > 0 {
			avgConfidence = agg.sumConf / float64(agg.count)
		}
		concepts = append(concepts, SearchResult{
			"concept":        agg.name,
			"count":          agg.count,
			"avg_confidence": clamp(avgConfidence, 0, 1),
			"object_ids":     agg.objectIDs,
			"citations":      agg.citations,
		})
	}

	sort.Slice(concepts, func(i, j int) bool {
		leftCount, _ := concepts[i]["count"].(int)
		rightCount, _ := concepts[j]["count"].(int)
		if leftCount == rightCount {
			return strings.ToLower(asString(concepts[i]["concept"])) < strings.ToLower(asString(concepts[j]["concept"]))
		}
		return leftCount > rightCount
	})

	if conceptOffset > len(concepts) {
		conceptOffset = len(concepts)
	}
	end := conceptOffset + pageSize
	if end > len(concepts) {
		end = len(concepts)
	}

	nextCursor := ""
	if end < len(concepts) {
		nextCursor = strconv.Itoa(end)
	}

	return ConceptsResponse{Concepts: concepts[conceptOffset:end], NextCursor: nextCursor}, nil
}

func (s *Service) Graph(ctx context.Context, q Query, depth int) (out GraphResponse, err error) {
	start := time.Now()
	ctx, span := telemetry.Start(ctx, "retrieve.graph")
	defer func() {
		telemetry.Observe("graph", start, err)
		telemetry.End(span, err)
	}()

	if s == nil || s.graph == nil {
		return GraphResponse{Nodes: []SearchResult{}, Edges: []SearchResult{}}, nil
	}
	objectID := strings.TrimSpace(q.ObjectID)
	if objectID == "" {
		return GraphResponse{}, fmt.Errorf("object_id is required")
	}
	limit := normalizeLimit(q.Limit, 20, 100)
	if depth <= 0 || depth > 3 {
		depth = 1
	}
	return s.graph.Graph(ctx, objectID, depth, limit)
}

func (s *Service) Timeline(ctx context.Context, q Query, order string) (TimelineResponse, error) {
	if s == nil || s.memory == nil {
		return TimelineResponse{Entries: []SearchResult{}}, nil
	}

	limit := normalizeLimit(q.Limit, 20, 100)
	q.Limit = limit
	memoryResults, nextCursor, err := s.memory.SearchMemoryObjects(ctx, q)
	if err != nil {
		return TimelineResponse{}, err
	}

	entries := make([]SearchResult, 0, len(memoryResults)+10)
	for _, m := range memoryResults {
		entry := SearchResult{
			"kind":             "memory_object",
			"timestamp":        asString(m["updated_at"]),
			"object_id":        m["object_id"],
			"type":             m["type"],
			"content":          m["content"],
			"status":           m["status"],
			"confidence":       m["confidence"],
			"agent":            m["agent"],
			"workspace":        m["workspace"],
			"retrieval_source": "memory_timeline",
			"citations":        m["citations"],
		}
		entries = append(entries, entry)
	}

	if q.IncludeEvents && s.events != nil {
		eventLimit := limit / 2
		if eventLimit < 1 {
			eventLimit = 3
		}
		events, err := s.events.SearchEvents(ctx, q.Text, eventLimit)
		if err != nil {
			return TimelineResponse{}, err
		}
		for _, ev := range events {
			eventID := asString(ev["event_id"])
			entries = append(entries, SearchResult{
				"kind":             "event",
				"timestamp":        asString(ev["occurred_at"]),
				"event_id":         eventID,
				"event_type":       ev["event_type"],
				"environment_id":   ev["environment_id"],
				"data":             ev["data"],
				"retrieval_source": "ingested_events",
				"citations":        []map[string]any{citations.Make("event", "ingested_events/"+eventID)},
			})
		}
	}

	desc := !strings.EqualFold(strings.TrimSpace(order), "asc")
	sort.Slice(entries, func(i, j int) bool {
		left := parseRFC3339(asString(entries[i]["timestamp"]))
		right := parseRFC3339(asString(entries[j]["timestamp"]))
		if desc {
			return left.After(right)
		}
		return left.Before(right)
	})

	if len(entries) > limit {
		entries = entries[:limit]
	}

	return TimelineResponse{Entries: entries, NextCursor: nextCursor}, nil
}

// applyRerank re-scores the top rerankCandidateWindow hybrid candidates
// using the configured Reranker (if any) and returns the re-ordered slice.
// It is a no-op when no reranker is configured, when the query text is
// empty, or when there are no candidates to rerank. On reranker failure it
// degrades gracefully: it logs a diagnostic marker on the pre-rerank
// results (rank_source="hybrid_degraded_rerank_failed") and returns the
// original ordering unchanged, so a rerank endpoint outage never crashes or
// silently swallows the search.
func (s *Service) applyRerank(ctx context.Context, q Query, results []SearchResult) []SearchResult {
	if s == nil || s.reranker == nil || len(results) == 0 || strings.TrimSpace(q.Text) == "" {
		return results
	}

	window := len(results)
	if window > rerankCandidateWindow {
		window = rerankCandidateWindow
	}
	candidates := results[:window]
	rest := results[window:]

	reranked, err := s.reranker.Rerank(ctx, q.Text, candidates)
	if err != nil {
		for _, r := range candidates {
			r["rank_source"] = "hybrid_degraded_rerank_failed"
			r["rerank_error"] = err.Error()
		}
		return results
	}
	for _, r := range reranked {
		if _, ok := r["rank_source"]; !ok {
			r["rank_source"] = "hybrid"
		}
	}

	out := make([]SearchResult, 0, len(results))
	out = append(out, reranked...)
	out = append(out, rest...)
	return out
}

func scoreMemory(r SearchResult, q Query) float64 {
	score := 0.0
	if c, ok := r["confidence"].(float64); ok {
		score += c * 0.7
	}
	if strings.EqualFold(asString(r["status"]), "accepted") {
		score += 0.2
	}
	text := strings.ToLower(strings.TrimSpace(q.Text))
	if text != "" {
		if strings.Contains(strings.ToLower(asString(r["content"])), text) {
			score += 0.1
		}
	}
	return clamp(score, 0, 1)
}

func scoreEvent(r SearchResult, q Query) float64 {
	score := 0.25
	text := strings.ToLower(strings.TrimSpace(q.Text))
	if text != "" {
		if strings.Contains(strings.ToLower(asString(r["event_type"])), text) || strings.Contains(strings.ToLower(asString(r["environment_id"])), text) {
			score += 0.2
		}
	}
	return clamp(score, 0, 1)
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprintf("%v", v))
}

func clamp(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func normalizeLimit(limit, fallback, max int) int {
	if limit <= 0 {
		return fallback
	}
	if limit > max {
		return max
	}
	return limit
}

func parseCursor(cursor string) int {
	if parsed, err := strconv.Atoi(strings.TrimSpace(cursor)); err == nil && parsed >= 0 {
		return parsed
	}
	return 0
}

func parseRFC3339(value string) time.Time {
	ts, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
	if err != nil {
		return time.Unix(0, 0).UTC()
	}
	return ts
}
