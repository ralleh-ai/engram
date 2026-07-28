package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/models"
	sqlitestore "github.com/ralleh-ai/ralleh-memory/internal/storage/sqlite"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

func TestPortableJSONLImportExportRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeTestConfig(t, dir)
	fixturePath := filepath.Join(dir, "fixture.jsonl")
	if err := os.WriteFile(fixturePath, []byte(strings.Join([]string{
		`{"kind":"event","version":"rmem.portable.v1","event":{"event_id":"portable-event-1","event_type":"portable.smoke","environment_id":"test","occurred_at":"2026-05-23T19:50:00Z","data":{"ok":true}}}`,
		`{"kind":"memory_object","version":"rmem.portable.v1","memory":{"object_id":"portable-memory-1","type":"decision","schema_version":"v1","content":"Portable JSONL moves governed memory between rmem instances","source_refs":["spec:portable-jsonl"],"confidence":0.88,"classification":"operations","scope":"local","status":"accepted","created_at":"2026-05-23T19:50:00Z","updated_at":"2026-05-23T19:50:00Z"},"envelope":{"actor_id":"test","mutation_id":"portable-mut-1","signature":"portable-sig"}}`,
		"",
	}, "\n")), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	runImport(cfgPath, fixturePath, true, false)
	runImport(cfgPath, fixturePath, false, false)

	store, err := sqlitestore.New(filepath.Join(dir, "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if eventCount, err := store.EventCount(context.Background()); err != nil || eventCount != 1 {
		t.Fatalf("event count=%d err=%v", eventCount, err)
	}
	if memoryCount, err := store.MemoryObjectCount(context.Background()); err != nil || memoryCount != 1 {
		t.Fatalf("memory count=%d err=%v", memoryCount, err)
	}

	exportPath := filepath.Join(dir, "export.jsonl")
	runExport(cfgPath, exportPath, true, true, 100)

	file, err := os.Open(exportPath)
	if err != nil {
		t.Fatalf("open export: %v", err)
	}
	defer func() { _ = file.Close() }()

	seen := map[string]bool{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var rec portableRecord
		if err := json.Unmarshal(scanner.Bytes(), &rec); err != nil {
			t.Fatalf("decode export line: %v", err)
		}
		if rec.Event != nil {
			seen[rec.Event.EventID] = true
		}
		if rec.Memory != nil {
			seen[rec.Memory.ObjectID] = true
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan export: %v", err)
	}
	if !seen["portable-event-1"] || !seen["portable-memory-1"] {
		t.Fatalf("missing exported records: %+v", seen)
	}

	runImport(cfgPath, fixturePath, false, false)
	if eventCount, err := store.EventCount(context.Background()); err != nil || eventCount != 1 {
		t.Fatalf("duplicate import event count=%d err=%v", eventCount, err)
	}
	if memoryCount, err := store.MemoryObjectCount(context.Background()); err != nil || memoryCount != 1 {
		t.Fatalf("duplicate import memory count=%d err=%v", memoryCount, err)
	}
}

func TestRunDreamCycleEnqueueAndDoctor(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeTestConfig(t, dir)

	store, err := sqlitestore.New(filepath.Join(dir, "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	now := "2026-06-16T12:00:00Z"
	for _, obj := range []string{
		`{"object_id":"dream-1","type":"decision","schema_version":"v1","content":"Adopt compact dream summaries for architecture recall","source_refs":["task:seed-1"],"confidence":0.9,"classification":"operations","scope":"local","status":"accepted","created_at":"` + now + `","updated_at":"` + now + `"}`,
		`{"object_id":"dream-2","type":"fact","schema_version":"v1","content":"Dream clustering groups related operational memories","source_refs":["task:seed-2"],"confidence":0.8,"classification":"operations","scope":"local","status":"accepted","created_at":"` + now + `","updated_at":"` + now + `"}`,
	} {
		var rec portableRecord
		if err := json.Unmarshal([]byte(`{"kind":"memory_object","version":"rmem.portable.v1","memory":`+obj+`,"envelope":{"actor_id":"test","mutation_id":"mut","signature":"sig"}}`), &rec); err != nil {
			t.Fatalf("unmarshal seed: %v", err)
		}
		if _, err := store.CreateMemoryObject(context.Background(), *rec.Memory, *rec.Envelope); err != nil {
			t.Fatalf("seed memory: %v", err)
		}
	}

	stdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	runDreamCycle(cfgPath, 50, 2, 45, true, true)
	_ = w.Close()
	os.Stdout = stdout
	out, _ := io.ReadAll(r)
	if !strings.Contains(string(out), `"job_type": "dream_cycle"`) {
		t.Fatalf("expected dream enqueue output, got %s", string(out))
	}

	job, ok, err := store.ClaimWorkerJob(context.Background(), "worker-test", nowTime(t))
	if err != nil || !ok {
		t.Fatalf("claim enqueued dream job ok=%v err=%v", ok, err)
	}
	if job.Type != "dream_cycle" {
		t.Fatalf("expected dream_cycle job, got %q", job.Type)
	}
	beforeDoctorCount, err := store.MemoryObjectCount(context.Background())
	if err != nil {
		t.Fatalf("memory count before doctor: %v", err)
	}

	r2, w2, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe2: %v", err)
	}
	os.Stdout = w2
	runDoctor(cfgPath)
	_ = w2.Close()
	os.Stdout = stdout
	docOut, _ := io.ReadAll(r2)
	if !strings.Contains(string(docOut), `"name": "dream engine healthy"`) || !strings.Contains(string(docOut), `"status": "pass"`) {
		t.Fatalf("expected passing dream doctor check, got %s", string(docOut))
	}
	afterDoctorCount, err := store.MemoryObjectCount(context.Background())
	if err != nil {
		t.Fatalf("memory count after doctor: %v", err)
	}
	if afterDoctorCount != beforeDoctorCount {
		t.Fatalf("doctor should not persist dream artifacts: before=%d after=%d", beforeDoctorCount, afterDoctorCount)
	}
}

func TestBackupRestoreIntegrationRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfgPath := writeTestConfig(t, dir)

	store, err := sqlitestore.New(filepath.Join(dir, "rmem.sqlite"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	if err := store.ApplyMigrations(); err != nil {
		_ = store.Close()
		t.Fatalf("apply migrations: %v", err)
	}
	if _, err := store.CreateMemoryObject(context.Background(), testMemoryObject("backup-seed-1", "before backup"), testEnvelope("backup-mut-1")); err != nil {
		_ = store.Close()
		t.Fatalf("seed memory: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close seeded store: %v", err)
	}

	backupPath := filepath.Join(dir, "snapshots", "rmem-backup.sqlite")
	runBackup(cfgPath, backupPath)

	store2, err := sqlitestore.New(filepath.Join(dir, "rmem.sqlite"))
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	if _, err := store2.CreateMemoryObject(context.Background(), testMemoryObject("backup-seed-2", "after backup"), testEnvelope("backup-mut-2")); err != nil {
		_ = store2.Close()
		t.Fatalf("seed post-backup memory: %v", err)
	}
	if err := store2.Close(); err != nil {
		t.Fatalf("close post-backup store: %v", err)
	}

	runRestore(cfgPath, backupPath)

	restoredStore, err := sqlitestore.New(filepath.Join(dir, "rmem.sqlite"))
	if err != nil {
		t.Fatalf("open restored store: %v", err)
	}
	defer func() { _ = restoredStore.Close() }()

	if _, err := restoredStore.GetMemoryObject(context.Background(), "backup-seed-1"); err != nil {
		t.Fatalf("expected backup-seed-1 after restore: %v", err)
	}
	if _, err := restoredStore.GetMemoryObject(context.Background(), "backup-seed-2"); err == nil {
		t.Fatalf("expected backup-seed-2 to be absent after restore")
	}

	matches, err := filepath.Glob(filepath.Join(dir, "rmem.sqlite.pre-restore-*"))
	if err != nil {
		t.Fatalf("glob pre-restore snapshots: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("expected one pre-restore snapshot, got %d (%v)", len(matches), matches)
	}
}

func testMemoryObject(id, content string) models.MemoryObject {
	stamp := "2026-06-16T12:00:00Z"
	return models.MemoryObject{
		ObjectID:       id,
		Type:           "decision",
		SchemaVer:      "v1",
		Content:        content,
		SourceRefs:     []string{"spec:backup-restore"},
		Confidence:     0.9,
		Classification: "operations",
		Scope:          "local",
		Status:         "accepted",
		CreatedAt:      stamp,
		UpdatedAt:      stamp,
	}
}

func testEnvelope(mutationID string) contracts.MutationEnvelope {
	return contracts.MutationEnvelope{ActorID: "test", MutationID: mutationID, Signature: "sig"}
}

func nowTime(t *testing.T) time.Time {
	t.Helper()
	// This must track real wall-clock time: EnqueueWorkerJob stamps
	// next_attempt_at with time.Now().UTC() at enqueue time, and
	// ClaimWorkerJob only returns jobs whose next_attempt_at <= the time
	// passed in here. A frozen historical date (e.g. 2026-06-16) is always
	// before "now" at enqueue time, so the claim query would never match
	// the freshly enqueued job -- this was the root cause of this test's
	// prior flake/failure, not a bug in the claim/enqueue production code.
	return time.Now().UTC()
}

func writeTestConfig(t *testing.T, dir string) string {
	t.Helper()
	cfgPath := filepath.Join(dir, "rmem.yaml")
	cfg := "server:\n" +
		"  bind: \"127.0.0.1\"\n" +
		"  port: 28806\n" +
		"storage:\n" +
		"  sqlite_path: \"" + filepath.Join(dir, "rmem.sqlite") + "\"\n" +
		"  qdrant_url: \"\"\n" +
		"  qdrant_collection: \"\"\n" +
		"ingestion:\n" +
		"  max_batch_size: 200\n" +
		"  worker_count: 1\n" +
		"quality:\n" +
		"  eval_interval: \"24h\"\n"
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return cfgPath
}
