package sqlite

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/events"
	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/retention"
	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

func testEnv(id string) contracts.MutationEnvelope {
	return contracts.MutationEnvelope{ActorID: "tester", MutationID: id, Signature: "sig-" + id}
}

func TestIntegrityCheck(t *testing.T) {
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	result, err := store.IntegrityCheck(context.Background())
	if err != nil {
		t.Fatalf("integrity check: %v", err)
	}
	if result != "ok" {
		t.Fatalf("expected integrity check ok, got %q", result)
	}
}

func TestApplyMigrationsCreatesContractColumns(t *testing.T) {
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	rows, err := store.db.Query(`PRAGMA table_info(memory_objects)`)
	if err != nil {
		t.Fatalf("table info: %v", err)
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, typeName string
		var notNull int
		var defaultValue any
		var pk int
		if err := rows.Scan(&cid, &name, &typeName, &notNull, &defaultValue, &pk); err != nil {
			t.Fatalf("scan table info: %v", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate table info: %v", err)
	}
	for _, required := range []string{"scope", "visibility", "agent", "workspace", "importance", "ttl_seconds", "promoted_at", "provenance_hash"} {
		if !columns[required] {
			t.Fatalf("expected memory_objects.%s column", required)
		}
	}

	edgeRows, err := store.db.Query(`PRAGMA table_info(memory_edges)`)
	if err != nil {
		t.Fatalf("table info memory_edges: %v", err)
	}
	defer edgeRows.Close()
	edgeColumns := map[string]bool{}
	for edgeRows.Next() {
		var cid int
		var name, typeName string
		var notNull int
		var defaultValue any
		var pk int
		if err := edgeRows.Scan(&cid, &name, &typeName, &notNull, &defaultValue, &pk); err != nil {
			t.Fatalf("scan memory_edges table info: %v", err)
		}
		edgeColumns[name] = true
	}
	if err := edgeRows.Err(); err != nil {
		t.Fatalf("iterate memory_edges table info: %v", err)
	}
	for _, required := range []string{"source_refs_json", "provenance_hash", "actor_id", "mutation_id", "signature"} {
		if !edgeColumns[required] {
			t.Fatalf("expected memory_edges.%s column", required)
		}
	}
}

func TestStoreInsertAndSearch(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	env := events.Envelope{
		EventID:       "evt-1",
		EventType:     "task.completed",
		EnvironmentID: "client-alpha",
		OccurredAt:    time.Now().UTC().Format(time.RFC3339),
		Data: map[string]any{
			"title": "Ship Ralleh Memory v1",
		},
	}

	if err := store.InsertEvent(ctx, env); err != nil {
		t.Fatalf("insert event: %v", err)
	}

	if err := store.InsertEvent(ctx, env); err == nil {
		t.Fatalf("expected duplicate insert error")
	}

	results, err := store.SearchEvents(ctx, "Ralleh Memory", 10)
	if err != nil {
		t.Fatalf("search events: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}

	count, err := store.EventCount(ctx)
	if err != nil {
		t.Fatalf("event count: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected event_count=1 got %d", count)
	}
}

func TestListEvents(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	if err := store.InsertEvent(ctx, events.Envelope{EventID: "evt-list-1", EventType: "test.one", EnvironmentID: "env", OccurredAt: "2026-05-23T19:45:00Z", Data: map[string]any{"ok": true}}); err != nil {
		t.Fatalf("insert event1: %v", err)
	}
	if err := store.InsertEvent(ctx, events.Envelope{EventID: "evt-list-2", EventType: "test.two", EnvironmentID: "env", OccurredAt: "2026-05-23T19:46:00Z", Data: map[string]any{"n": float64(2)}}); err != nil {
		t.Fatalf("insert event2: %v", err)
	}
	eventsOut, err := store.ListEvents(ctx, 10)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(eventsOut) != 2 || eventsOut[0].EventID != "evt-list-1" || eventsOut[1].EventID != "evt-list-2" {
		t.Fatalf("unexpected events: %+v", eventsOut)
	}
}

func TestMemoryObjectLifecycle(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	obj := models.MemoryObject{
		ObjectID:       "mem-1",
		Type:           "decision",
		SchemaVer:      "v1",
		Content:        "Use Go for Ralleh Memory core",
		SourceRefs:     []string{"meeting:2026-05-23"},
		Confidence:     0.95,
		Classification: "product",
		Status:         models.MemoryStatusAccepted,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	created, err := store.CreateMemoryObject(ctx, obj, testEnv("mut-1"))
	if err != nil {
		t.Fatalf("create memory object: %v", err)
	}
	if created.ObjectID != obj.ObjectID {
		t.Fatalf("unexpected object id: %s", created.ObjectID)
	}
	if created.Scope != "local" {
		t.Fatalf("expected default scope local, got %q", created.Scope)
	}
	if created.ProvenanceHash == "" {
		t.Fatal("expected provenance hash")
	}

	if _, err := store.CreateMemoryObject(ctx, obj, testEnv("mut-2")); err == nil {
		t.Fatal("expected duplicate memory object error")
	}

	corrected, err := store.CorrectMemoryObject(ctx, obj.ObjectID, "Use Go + SQLite for Ralleh Memory core", "clarified architecture", []string{"adr:0009"}, testEnv("mut-3"))
	if err != nil {
		t.Fatalf("correct memory object: %v", err)
	}
	if corrected.Content != "Use Go + SQLite for Ralleh Memory core" {
		t.Fatalf("unexpected corrected content: %s", corrected.Content)
	}
	if corrected.ProvenanceHash == created.ProvenanceHash {
		t.Fatal("expected correction to update provenance hash")
	}

	deprecated, err := store.DeprecateMemoryObject(ctx, obj.ObjectID, "superseded by v2 policy", testEnv("mut-4"))
	if err != nil {
		t.Fatalf("deprecate memory object: %v", err)
	}
	if deprecated.Status != models.MemoryStatusDeprecated {
		t.Fatalf("expected deprecated status, got %s", deprecated.Status)
	}
}

func TestMemoryObjectEnvelopeValidationAndDefaults(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	obj := models.MemoryObject{
		ObjectID:       "mem-env-1",
		Type:           "concept",
		SchemaVer:      "v1",
		Content:        "Envelope defaults should be recorded for curated events",
		SourceRefs:     []string{"spec:envelope-defaults"},
		Confidence:     0.66,
		Classification: "operations",
		Status:         models.MemoryStatusAccepted,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	if _, err := store.CreateMemoryObject(ctx, obj, contracts.MutationEnvelope{}); err != nil {
		t.Fatalf("create memory object with empty envelope: %v", err)
	}

	events, err := store.ListMemoryObjectEvents(ctx, obj.ObjectID, "curated", 0, 10)
	if err != nil {
		t.Fatalf("list curated events: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected one curated event, got %d", len(events))
	}
	if events[0]["actor_id"] != "system" || events[0]["signature"] != "unsigned" {
		t.Fatalf("expected default curated envelope fields, got %+v", events[0])
	}

	if _, err := store.CorrectMemoryObject(ctx, obj.ObjectID, "Updated concept content", "More precise wording", []string{"spec:envelope-defaults"}, contracts.MutationEnvelope{}); err == nil {
		t.Fatal("expected missing envelope validation error on correct")
	}
	if _, err := store.DeprecateMemoryObject(ctx, obj.ObjectID, "Superseded by refined concept", contracts.MutationEnvelope{}); err == nil {
		t.Fatal("expected missing envelope validation error on deprecate")
	}
}

func TestSearchMemoryObjectsWithFiltersAndCitations(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	_, err = store.CreateMemoryObject(ctx, models.MemoryObject{
		ObjectID:       "mem-a",
		Type:           "decision",
		SchemaVer:      "v1",
		Content:        "Use Go for Ralleh Memory core",
		SourceRefs:     []string{"adr:0009"},
		Confidence:     0.95,
		Classification: "product",
		Agent:          "agent-a",
		Workspace:      "ws-a",
		Status:         models.MemoryStatusAccepted,
		CreatedAt:      now,
		UpdatedAt:      now,
	}, testEnv("mut-a"))
	if err != nil {
		t.Fatalf("create mem-a: %v", err)
	}

	_, err = store.CreateMemoryObject(ctx, models.MemoryObject{
		ObjectID:       "mem-b",
		Type:           "preference",
		SchemaVer:      "v1",
		Content:        "Prefer concise status updates",
		SourceRefs:     []string{"chat:3811"},
		Confidence:     0.40,
		Classification: "communication",
		Agent:          "agent-b",
		Workspace:      "ws-b",
		Status:         models.MemoryStatusDeprecated,
		CreatedAt:      now,
		UpdatedAt:      now,
	}, testEnv("mut-b"))
	if err != nil {
		t.Fatalf("create mem-b: %v", err)
	}

	results, nextCursor, err := store.SearchMemoryObjects(ctx, retrieve.Query{Text: "Go", Status: models.MemoryStatusAccepted, MinConfidence: 0.9, Limit: 1})
	if err != nil {
		t.Fatalf("search memory objects: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if got := results[0]["object_id"]; got != "mem-a" {
		t.Fatalf("unexpected object_id %v", got)
	}
	if nextCursor != "" {
		t.Fatalf("did not expect next cursor for single-match page, got %q", nextCursor)
	}
	if got := results[0]["agent"]; got != "agent-a" {
		t.Fatalf("expected agent-a, got %v", got)
	}
	if _, ok := results[0]["citations"].([]map[string]any); !ok {
		if alt, ok2 := results[0]["citations"].([]any); ok2 {
			if len(alt) == 0 {
				t.Fatal("expected citations to be populated")
			}
		} else {
			t.Fatalf("expected citations array, got %T", results[0]["citations"])
		}
	}

	filtered, _, err := store.SearchMemoryObjects(ctx, retrieve.Query{Agent: "agent-a", Workspace: "ws-a", Limit: 5})
	if err != nil {
		t.Fatalf("search memory objects with agent/workspace filters: %v", err)
	}
	if len(filtered) != 1 || filtered[0]["object_id"] != "mem-a" {
		t.Fatalf("expected only mem-a after agent/workspace filter, got %+v", filtered)
	}

	page1, page1Cursor, err := store.SearchMemoryObjects(ctx, retrieve.Query{Limit: 1})
	if err != nil {
		t.Fatalf("search memory objects page1: %v", err)
	}
	if len(page1) != 1 || page1Cursor == "" {
		t.Fatalf("expected page1 len=1 and non-empty cursor, got len=%d cursor=%q", len(page1), page1Cursor)
	}

	page2, page2Cursor, err := store.SearchMemoryObjects(ctx, retrieve.Query{Limit: 1, Cursor: page1Cursor})
	if err != nil {
		t.Fatalf("search memory objects page2: %v", err)
	}
	if len(page2) != 1 {
		t.Fatalf("expected page2 len=1, got %d", len(page2))
	}
	if page2Cursor != "" {
		t.Fatalf("expected empty page2 cursor, got %q", page2Cursor)
	}

	objects, err := store.ListMemoryObjects(ctx, 100)
	if err != nil {
		t.Fatalf("list memory objects: %v", err)
	}
	if len(objects) != 2 {
		t.Fatalf("expected two listed memory objects, got %d", len(objects))
	}
	if objects[0].ObjectID == "" || objects[0].ProvenanceHash == "" {
		t.Fatalf("expected hydrated listed objects, got %+v", objects[0])
	}
}

func TestRetentionCandidatesAndApply(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	now := time.Date(2026, 5, 23, 20, 30, 0, 0, time.UTC)
	old := now.Add(-120 * 24 * time.Hour).Format(time.RFC3339)
	recent := now.Add(-2 * 24 * time.Hour).Format(time.RFC3339)
	if err := store.InsertEvent(ctx, events.Envelope{EventID: "evt-old", EventType: "retention.old", EnvironmentID: "env", OccurredAt: old, Data: map[string]any{"old": true}}); err != nil {
		t.Fatalf("insert old event: %v", err)
	}
	if err := store.InsertEvent(ctx, events.Envelope{EventID: "evt-recent", EventType: "retention.recent", EnvironmentID: "env", OccurredAt: recent, Data: map[string]any{"recent": true}}); err != nil {
		t.Fatalf("insert recent event: %v", err)
	}
	deprecated := models.MemoryObject{ObjectID: "mem-deprecated-old", Type: "fact", SchemaVer: "v1", Content: "Deprecated old memory", SourceRefs: []string{"spec:retention"}, Confidence: 0.7, Classification: "operations", Scope: "local", Status: models.MemoryStatusDeprecated, CreatedAt: old, UpdatedAt: old}
	if _, err := store.CreateMemoryObject(ctx, deprecated, testEnv("ret-dep")); err != nil {
		t.Fatalf("create deprecated memory: %v", err)
	}
	stale := models.MemoryObject{ObjectID: "mem-stale", Type: "fact", SchemaVer: "v1", Content: "Accepted stale memory", SourceRefs: []string{"spec:retention"}, Confidence: 0.7, Classification: "operations", Scope: "local", Status: models.MemoryStatusAccepted, CreatedAt: old, UpdatedAt: old}
	if _, err := store.CreateMemoryObject(ctx, stale, testEnv("ret-stale")); err != nil {
		t.Fatalf("create stale memory: %v", err)
	}

	policy := retention.Policy{EventRetentionDays: 90, DeprecatedMemoryRetentionDays: 90, StaleMemoryDays: 30, MaxCandidates: 10}
	candidates, summary, err := store.RetentionCandidates(ctx, policy, now)
	if err != nil {
		t.Fatalf("retention candidates: %v", err)
	}
	if summary.RawEventDeleteCandidates != 1 || summary.DeprecatedMemoryDeleteCandidates != 1 || summary.StaleMemoryReviewCandidates != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if len(candidates) != 3 {
		t.Fatalf("expected 3 candidates, got %+v", candidates)
	}
	applied, err := store.ApplyRetention(ctx, policy, now)
	if err != nil {
		t.Fatalf("apply retention: %v", err)
	}
	if applied.DeletedRawEvents != 1 || applied.DeletedDeprecatedMemory != 1 {
		t.Fatalf("unexpected applied counts: %+v", applied)
	}
	if eventCount, err := store.EventCount(ctx); err != nil || eventCount != 1 {
		t.Fatalf("event count=%d err=%v", eventCount, err)
	}
	if memoryCount, err := store.MemoryObjectCount(ctx); err != nil || memoryCount != 1 {
		t.Fatalf("memory count=%d err=%v", memoryCount, err)
	}
	if _, err := store.GetMemoryObject(ctx, "mem-stale"); err != nil {
		t.Fatalf("stale accepted memory should be review-only, got err=%v", err)
	}
}

func TestQualityMetricQueries(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if err := store.InsertEvent(ctx, events.Envelope{EventID: "evt-q1", EventType: "task.completed", EnvironmentID: "env-q", OccurredAt: now, Data: map[string]any{"ok": true}}); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	obj := models.MemoryObject{
		ObjectID:       "mem-q1",
		Type:           "decision",
		SchemaVer:      "v1",
		Content:        "Track quality metrics",
		SourceRefs:     []string{"spec:quality"},
		Confidence:     0.88,
		Classification: "product",
		Status:         models.MemoryStatusAccepted,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if _, err := store.CreateMemoryObject(ctx, obj, testEnv("mut-q1")); err != nil {
		t.Fatalf("create memory object: %v", err)
	}
	if _, err := store.CorrectMemoryObject(ctx, obj.ObjectID, "Track quality and freshness metrics", "Clarify quality metric coverage", []string{"spec:quality"}, testEnv("mut-q2")); err != nil {
		t.Fatalf("correct memory object: %v", err)
	}

	statusCounts, err := store.MemoryStatusCounts(ctx)
	if err != nil {
		t.Fatalf("status counts: %v", err)
	}
	if statusCounts[models.MemoryStatusAccepted] != 1 {
		t.Fatalf("expected accepted count=1, got %+v", statusCounts)
	}
	actionCounts, err := store.MemoryAuditActionCounts(ctx)
	if err != nil {
		t.Fatalf("action counts: %v", err)
	}
	if actionCounts["curated"] != 1 || actionCounts["corrected"] != 1 {
		t.Fatalf("unexpected action counts: %+v", actionCounts)
	}
	if latest, ok, err := store.LatestIngestedEventAt(ctx); err != nil || !ok || latest != now {
		t.Fatalf("unexpected latest ingested event: latest=%q ok=%v err=%v", latest, ok, err)
	}
	if latest, ok, err := store.LatestMemoryUpdatedAt(ctx); err != nil || !ok || latest == "" {
		t.Fatalf("unexpected latest memory update: latest=%q ok=%v err=%v", latest, ok, err)
	}
}

func TestListMemoryObjectEventsFilters(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	obj := models.MemoryObject{
		ObjectID:       "mem-h1",
		Type:           "decision",
		SchemaVer:      "v1",
		Content:        "Use policy checks",
		SourceRefs:     []string{"adr:0011"},
		Confidence:     0.75,
		Classification: "product",
		Status:         models.MemoryStatusAccepted,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if _, err := store.CreateMemoryObject(ctx, obj, testEnv("mut-h1")); err != nil {
		t.Fatalf("create memory object: %v", err)
	}
	if _, err := store.CorrectMemoryObject(ctx, obj.ObjectID, "Use strict policy checks", "Clarify enforcement details", []string{"adr:0011", "spec:m6"}, testEnv("mut-h2")); err != nil {
		t.Fatalf("correct memory object: %v", err)
	}

	allEvents, err := store.ListMemoryObjectEvents(ctx, obj.ObjectID, "", 0, 10)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	if len(allEvents) < 2 {
		t.Fatalf("expected at least 2 events, got %d", len(allEvents))
	}

	correctedOnly, err := store.ListMemoryObjectEvents(ctx, obj.ObjectID, "corrected", 0, 10)
	if err != nil {
		t.Fatalf("list corrected events: %v", err)
	}
	if len(correctedOnly) != 1 {
		t.Fatalf("expected 1 corrected event, got %d", len(correctedOnly))
	}
	if correctedOnly[0]["action"] != "corrected" {
		t.Fatalf("unexpected action: %v", correctedOnly[0]["action"])
	}

	if correctedOnly[0]["event_hash"] == "" {
		t.Fatal("expected event_hash on corrected event")
	}
	if correctedOnly[0]["prev_hash"] == "" {
		t.Fatal("expected prev_hash on corrected event")
	}
}

func TestWorkerJobQueueLifecycle(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	jobID, err := store.EnqueueWorkerJob(ctx, "quality_eval", map[string]any{"scope": "daily"}, "idem-1", 3)
	if err != nil {
		t.Fatalf("enqueue worker job: %v", err)
	}
	dupID, err := store.EnqueueWorkerJob(ctx, "quality_eval", map[string]any{"scope": "daily"}, "idem-1", 3)
	if err != nil {
		t.Fatalf("enqueue duplicate idempotency key: %v", err)
	}
	if dupID != jobID {
		t.Fatalf("expected duplicate idempotency key to return same id, got job=%d dup=%d", jobID, dupID)
	}

	claimed, ok, err := store.ClaimWorkerJob(ctx, "worker-1", time.Now().UTC())
	if err != nil {
		t.Fatalf("claim worker job: %v", err)
	}
	if !ok || claimed.ID != jobID {
		t.Fatalf("expected claimed job %d, got ok=%v job=%+v", jobID, ok, claimed)
	}
	if err := store.AppendWorkerCheckpoint(ctx, jobID, "claimed", "running", map[string]any{"worker": "worker-1"}, time.Now().UTC()); err != nil {
		t.Fatalf("append worker checkpoint: %v", err)
	}
	if err := store.MarkWorkerJobRetry(ctx, jobID, 1, "temporary error", time.Now().UTC().Add(time.Second), time.Now().UTC()); err != nil {
		t.Fatalf("mark retry: %v", err)
	}
	if err := store.MarkWorkerJobDeadLetter(ctx, jobID, 3, "permanent failure", time.Now().UTC()); err != nil {
		t.Fatalf("mark dead-letter: %v", err)
	}
	state, attempts, err := store.WorkerJobState(ctx, jobID)
	if err != nil {
		t.Fatalf("worker job state: %v", err)
	}
	if state != "dead_letter" || attempts != 3 {
		t.Fatalf("expected dead_letter/3, got state=%s attempts=%d", state, attempts)
	}
}

func TestPromotionCandidateUpsertAndCount(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	obj := models.MemoryObject{
		ObjectID:       "mem-promote-1",
		Type:           "decision",
		SchemaVer:      "v1",
		Content:        "Promotion candidate",
		SourceRefs:     []string{"adr:promotion", "chat:1"},
		Confidence:     0.9,
		Classification: "product",
		Status:         models.MemoryStatusAccepted,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if _, err := store.CreateMemoryObject(ctx, obj, testEnv("mut-promote-1")); err != nil {
		t.Fatalf("create memory object: %v", err)
	}

	if err := store.UpsertPromotionCandidate(ctx, obj.ObjectID, 0.92, []string{"multiple_citations"}, "queued", time.Now().UTC()); err != nil {
		t.Fatalf("upsert promotion candidate: %v", err)
	}
	if err := store.UpsertPromotionCandidate(ctx, obj.ObjectID, 0.95, []string{"multiple_citations", "durable_memory_type"}, "queued", time.Now().UTC()); err != nil {
		t.Fatalf("upsert promotion candidate 2: %v", err)
	}

	total, err := store.PromotionCandidateCount(ctx, "")
	if err != nil {
		t.Fatalf("promotion count total: %v", err)
	}
	if total != 1 {
		t.Fatalf("expected total promotion candidates = 1, got %d", total)
	}
	queued, err := store.PromotionCandidateCount(ctx, "queued")
	if err != nil {
		t.Fatalf("promotion count queued: %v", err)
	}
	if queued != 1 {
		t.Fatalf("expected queued promotion candidates = 1, got %d", queued)
	}

	promotedAt := time.Now().UTC()
	if err := store.SetMemoryPromotedAt(ctx, obj.ObjectID, promotedAt); err != nil {
		t.Fatalf("set promoted_at: %v", err)
	}
	if err := store.MarkPromotionCandidateState(ctx, obj.ObjectID, "promoted", promotedAt.Format(time.RFC3339), time.Now().UTC()); err != nil {
		t.Fatalf("mark promotion state: %v", err)
	}
	promoted, err := store.PromotionCandidateCount(ctx, "promoted")
	if err != nil {
		t.Fatalf("promotion count promoted: %v", err)
	}
	if promoted != 1 {
		t.Fatalf("expected promoted promotion candidates = 1, got %d", promoted)
	}
}

func TestQualitySLOQueries(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	now := time.Now().UTC()
	if err := store.RecordLatencySample(ctx, "retrieve.search", 100*time.Millisecond, now); err != nil {
		t.Fatalf("record latency sample1: %v", err)
	}
	if err := store.RecordLatencySample(ctx, "retrieve.search", 240*time.Millisecond, now); err != nil {
		t.Fatalf("record latency sample2: %v", err)
	}
	if err := store.RecordLatencySample(ctx, "retrieve.search", 50*time.Millisecond, now); err != nil {
		t.Fatalf("record latency sample3: %v", err)
	}
	p95, ok, err := store.LatencyP95MS(ctx, "retrieve.search", now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("latency p95: %v", err)
	}
	if !ok || p95 < 200 {
		t.Fatalf("expected p95 >= 200ms, got ok=%v p95=%.2f", ok, p95)
	}

	createdAt := now.Add(-2 * time.Hour).Format(time.RFC3339)
	updatedAt := now.Add(-40 * 24 * time.Hour).Format(time.RFC3339)
	obj := models.MemoryObject{
		ObjectID:       "mem-slo-1",
		Type:           "decision",
		SchemaVer:      "v1",
		Content:        "Baseline",
		SourceRefs:     []string{"spec:slo"},
		Confidence:     0.7,
		Classification: "product",
		Status:         models.MemoryStatusAccepted,
		CreatedAt:      createdAt,
		UpdatedAt:      updatedAt,
	}
	if _, err := store.CreateMemoryObject(ctx, obj, testEnv("mut-slo-1")); err != nil {
		t.Fatalf("create memory object: %v", err)
	}
	if _, err := store.CorrectMemoryObject(ctx, obj.ObjectID, "Baseline updated", "Latency correction for slo metrics", []string{"spec:slo"}, testEnv("mut-slo-2")); err != nil {
		t.Fatalf("correct memory object: %v", err)
	}

	corrP95, corrOK, err := store.CorrectionApplyLatencyP95MS(ctx, now.Add(-30*24*time.Hour))
	if err != nil {
		t.Fatalf("correction apply latency p95: %v", err)
	}
	if !corrOK || corrP95 < 0 {
		t.Fatalf("expected correction latency sample, got ok=%v p95=%v", corrOK, corrP95)
	}
	staleRate, staleOK, err := store.StaleMemoryRate(ctx, now.Add(-30*24*time.Hour))
	if err != nil {
		t.Fatalf("stale memory rate: %v", err)
	}
	if !staleOK || staleRate < 0 || staleRate > 1 {
		t.Fatalf("unexpected stale memory rate: ok=%v rate=%v", staleOK, staleRate)
	}
}

func TestGraphEdgesPersistFromRelationshipMemories(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	for _, obj := range []models.MemoryObject{
		{ObjectID: "mem-a", Type: "fact", SchemaVer: "v1", Content: "A", SourceRefs: []string{"spec:graph"}, Confidence: 0.9, Classification: "general", Status: models.MemoryStatusAccepted, CreatedAt: now, UpdatedAt: now},
		{ObjectID: "mem-b", Type: "fact", SchemaVer: "v1", Content: "B", SourceRefs: []string{"spec:graph"}, Confidence: 0.9, Classification: "general", Status: models.MemoryStatusAccepted, CreatedAt: now, UpdatedAt: now},
	} {
		if _, err := store.CreateMemoryObject(ctx, obj, testEnv("mut-"+obj.ObjectID)); err != nil {
			t.Fatalf("create memory object %s: %v", obj.ObjectID, err)
		}
	}

	rel := models.MemoryObject{
		ObjectID:       "mem-rel-graph-1",
		Type:           "relationship",
		SchemaVer:      "v1",
		Content:        `{"source_id":"mem-a","relation":"RELATES_TO","target_id":"mem-b","confidence":0.95}`,
		SourceRefs:     []string{"spec:graph"},
		Confidence:     0.95,
		Classification: "general",
		Status:         models.MemoryStatusAccepted,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if _, err := store.CreateMemoryObject(ctx, rel, testEnv("mut-rel-graph-1")); err != nil {
		t.Fatalf("create relationship memory object: %v", err)
	}

	graph, err := store.Graph(ctx, "mem-a", 1, 10)
	if err != nil {
		t.Fatalf("graph lookup: %v", err)
	}
	if len(graph.Edges) != 1 {
		t.Fatalf("expected one edge, got %+v", graph.Edges)
	}
	if len(graph.Nodes) < 2 {
		t.Fatalf("expected at least two nodes, got %+v", graph.Nodes)
	}
}

func TestUpsertMemoryRelationshipIncludesMetadata(t *testing.T) {
	ctx := context.Background()
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	for _, obj := range []models.MemoryObject{
		{ObjectID: "mem-m1", Type: "fact", SchemaVer: "v1", Content: "one", SourceRefs: []string{"spec:graph-meta"}, Confidence: 0.9, Classification: "general", Status: models.MemoryStatusAccepted, CreatedAt: now, UpdatedAt: now},
		{ObjectID: "mem-m2", Type: "fact", SchemaVer: "v1", Content: "two", SourceRefs: []string{"spec:graph-meta"}, Confidence: 0.9, Classification: "general", Status: models.MemoryStatusAccepted, CreatedAt: now, UpdatedAt: now},
	} {
		if _, err := store.CreateMemoryObject(ctx, obj, testEnv("mut-"+obj.ObjectID)); err != nil {
			t.Fatalf("create memory object %s: %v", obj.ObjectID, err)
		}
	}

	_, err = store.UpsertMemoryRelationship(ctx, models.MemoryRelationship{
		SourceObjectID: "mem-m1",
		Relation:       models.RelationDerivedFrom,
		TargetObjectID: "mem-m2",
		Confidence:     0.88,
		SourceRefs:     []string{"spec:graph-meta"},
	}, testEnv("mut-graph-meta"))
	if err != nil {
		t.Fatalf("upsert relationship: %v", err)
	}

	rels, err := store.ListDirectRelationships(ctx, "mem-m1", 10)
	if err != nil {
		t.Fatalf("list direct relationships: %v", err)
	}
	if len(rels) != 1 {
		t.Fatalf("expected one direct relationship, got %+v", rels)
	}
	if rels[0].ProvenanceHash == "" {
		t.Fatalf("expected provenance hash in relationship metadata")
	}
	if len(rels[0].SourceRefs) != 1 || rels[0].SourceRefs[0] != "spec:graph-meta" {
		t.Fatalf("unexpected relationship source refs: %+v", rels[0].SourceRefs)
	}
}

// TestAppendMemoryObjectEventConcurrentCorrectionsNeverForkChain exercises
// parallel corrections against the same object_id and asserts the resulting
// hash chain is a single, unbroken sequence (never forked), with no silently
// swallowed errors. Run with -race.
func TestAppendMemoryObjectEventConcurrentCorrectionsNeverForkChain(t *testing.T) {
	store, err := New(filepath.Join(t.TempDir(), "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	ctx := context.Background()
	obj := models.MemoryObject{
		ObjectID:       "mem-concurrent",
		Type:           "decision",
		Content:        "initial content",
		SourceRefs:     []string{"spec:concurrency"},
		Confidence:     0.8,
		Classification: "product",
	}
	if err := obj.NormalizeAndValidate(time.Now().UTC()); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if _, err := store.CreateMemoryObject(ctx, obj, testEnv("mut-create-concurrent")); err != nil {
		t.Fatalf("create memory object: %v", err)
	}

	const workers = 12
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := store.CorrectMemoryObject(ctx, obj.ObjectID, fmt.Sprintf("corrected content %d", i), "concurrency test", []string{"spec:concurrency"}, testEnv(fmt.Sprintf("mut-correct-%d", i)))
			if err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("unexpected error from concurrent correction (should succeed or surface clearly, not silently fork): %v", err)
	}

	rows, err := store.db.QueryContext(ctx, `SELECT id, prev_hash, event_hash FROM memory_object_events WHERE object_id = ? ORDER BY id ASC`, obj.ObjectID)
	if err != nil {
		t.Fatalf("query events: %v", err)
	}
	defer rows.Close()

	type ev struct {
		id        int64
		prevHash  string
		eventHash string
	}
	var events []ev
	for rows.Next() {
		var e ev
		if err := rows.Scan(&e.id, &e.prevHash, &e.eventHash); err != nil {
			t.Fatalf("scan event: %v", err)
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate events: %v", err)
	}

	// expect 1 curated (genesis) + `workers` corrected events, forming one
	// unbroken chain: each event's prev_hash must equal the immediately
	// preceding event's event_hash, with no duplicate prev_hash values
	// (which would indicate a fork).
	wantCount := workers + 1
	if len(events) != wantCount {
		t.Fatalf("expected %d events in chain, got %d", wantCount, len(events))
	}

	seenPrevHash := make(map[string]int)
	for i, e := range events {
		seenPrevHash[e.prevHash]++
		if i == 0 {
			if e.prevHash != "" {
				t.Fatalf("expected genesis event to have empty prev_hash, got %q", e.prevHash)
			}
			continue
		}
		if e.prevHash != events[i-1].eventHash {
			t.Fatalf("chain fork detected: event %d prev_hash=%q does not match preceding event_hash=%q", i, e.prevHash, events[i-1].eventHash)
		}
	}
	for prevHash, count := range seenPrevHash {
		if count > 1 {
			t.Fatalf("chain fork detected: prev_hash %q referenced by %d events, want exactly 1", prevHash, count)
		}
	}
}
