package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ralleh-ai/ralleh-memory/internal/config"
	"github.com/ralleh-ai/ralleh-memory/internal/dream"
	"github.com/ralleh-ai/ralleh-memory/internal/embedding"
	"github.com/ralleh-ai/ralleh-memory/internal/events"
	"github.com/ralleh-ai/ralleh-memory/internal/index"
	"github.com/ralleh-ai/ralleh-memory/internal/models"
	"github.com/ralleh-ai/ralleh-memory/internal/promotion"
	"github.com/ralleh-ai/ralleh-memory/internal/quality"
	"github.com/ralleh-ai/ralleh-memory/internal/retention"
	"github.com/ralleh-ai/ralleh-memory/internal/retrieve"
	qdrantstore "github.com/ralleh-ai/ralleh-memory/internal/storage/qdrant"
	redisstore "github.com/ralleh-ai/ralleh-memory/internal/storage/redis"
	sqlitestore "github.com/ralleh-ai/ralleh-memory/internal/storage/sqlite"
	"github.com/ralleh-ai/ralleh-memory/pkg/contracts"
)

// newEmbedder constructs the configured embedding provider (hash | ollama |
// openai_compatible) from cfg. Misconfiguration (e.g. a real provider
// selected without base_url/model) is a fatal error: rmemctl commands that
// touch the vector index must not silently degrade to hash embeddings.
func newEmbedder(cfg config.Config) embedding.Provider {
	provider, err := embedding.NewProvider(embedding.Config{
		Provider: cfg.Embedding.Provider,
		Model:    cfg.Embedding.Model,
		BaseURL:  cfg.Embedding.BaseURL,
		APIKey:   cfg.Embedding.APIKey,
	}, embedding.HashVectorSize)
	if err != nil {
		log.Fatalf("init embedding provider: %v", err)
	}
	return provider
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	cmd := os.Args[1]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	configPath := fs.String("config", "./configs/example.yaml", "path to config file")

	switch cmd {
	case "status", "stats", "migrate", "quality", "report", "reindex", "rebuild-index":
		_ = fs.Parse(os.Args[2:])
		runLocalCommand(cmd, *configPath)
	case "promote":
		limit := fs.Int("limit", 500, "maximum memory objects to evaluate")
		minScore := fs.Float64("min-score", 0.55, "minimum promotion score to queue candidate")
		_ = fs.Parse(os.Args[2:])
		runPromoteCandidates(*configPath, *limit, *minScore)
	case "dream":
		limit := fs.Int("limit", 500, "maximum memory objects to scan")
		clusterMinSize := fs.Int("cluster-min-size", 2, "minimum cluster size to synthesize summary/concept memories")
		staleDays := fs.Int("stale-days", 45, "age threshold for retiring stale low-signal accepted memories")
		applyRetirement := fs.Bool("apply-retirement", true, "deprecate stale low-signal memories during the cycle")
		enqueue := fs.Bool("enqueue", false, "enqueue a deterministic dream_cycle worker job instead of running inline")
		_ = fs.Parse(os.Args[2:])
		runDreamCycle(*configPath, *limit, *clusterMinSize, *staleDays, *applyRetirement, *enqueue)
	case "retention", "compact":
		apply := fs.Bool("apply", false, "apply safe retention cleanup; default is report-only")
		eventDays := fs.Int("event-retention-days", 0, "override raw event retention days")
		deprecatedDays := fs.Int("deprecated-memory-retention-days", 0, "override deprecated memory retention days")
		staleDays := fs.Int("stale-memory-days", 0, "override stale accepted-memory review days")
		maxCandidates := fs.Int("max-candidates", 0, "override maximum candidates shown in report")
		_ = fs.Parse(os.Args[2:])
		runRetention(*configPath, *apply, retention.Policy{EventRetentionDays: *eventDays, DeprecatedMemoryRetentionDays: *deprecatedDays, StaleMemoryDays: *staleDays, MaxCandidates: *maxCandidates})
	case "export":
		out := fs.String("out", "-", "output JSONL path; use - for stdout")
		includeEvents := fs.Bool("include-events", true, "include ingested events")
		includeMemory := fs.Bool("include-memory", true, "include memory objects")
		limit := fs.Int("limit", 100000, "maximum records per kind")
		_ = fs.Parse(os.Args[2:])
		runExport(*configPath, *out, *includeMemory, *includeEvents, *limit)
	case "import":
		file := fs.String("file", "-", "input JSONL path; use - for stdin")
		dryRun := fs.Bool("dry-run", false, "validate records without writing")
		reindex := fs.Bool("reindex", true, "index imported memory objects when Qdrant is configured")
		_ = fs.Parse(os.Args[2:])
		runImport(*configPath, *file, *dryRun, *reindex)
	case "init":
		dataDir := fs.String("data-dir", "./data", "directory for Ralleh Memory runtime data")
		qdrantURL := fs.String("qdrant-url", "http://127.0.0.1:6333", "Qdrant URL; use empty string to disable semantic indexing")
		qdrantCollection := fs.String("qdrant-collection", "rmem_memory", "Qdrant collection name")
		bind := fs.String("bind", "127.0.0.1", "server bind address")
		port := fs.Int("port", 8787, "server port")
		apiKey := fs.String("api-key", "", "optional legacy admin API bearer token")
		readAPIKey := fs.String("read-api-key", "", "optional read-scoped API bearer token")
		writeAPIKey := fs.String("write-api-key", "", "optional write-scoped API bearer token")
		adminAPIKey := fs.String("admin-api-key", "", "optional admin-scoped API bearer token")
		force := fs.Bool("force", false, "overwrite existing config file")
		_ = fs.Parse(os.Args[2:])
		runInit(*configPath, initOptions{
			DataDir:          *dataDir,
			QdrantURL:        *qdrantURL,
			QdrantCollection: *qdrantCollection,
			Bind:             *bind,
			Port:             *port,
			APIKey:           *apiKey,
			ReadAPIKey:       *readAPIKey,
			WriteAPIKey:      *writeAPIKey,
			AdminAPIKey:      *adminAPIKey,
			Force:            *force,
		})
	case "backup":
		out := fs.String("out", "", "backup output path")
		_ = fs.Parse(os.Args[2:])
		runBackup(*configPath, *out)
	case "restore":
		from := fs.String("from", "", "backup SQLite file to restore")
		_ = fs.Parse(os.Args[2:])
		runRestore(*configPath, *from)
	case "health":
		_ = fs.Parse(os.Args[2:])
		runAPICommand(*configPath, http.MethodGet, "/v1/health", nil)
	case "doctor":
		_ = fs.Parse(os.Args[2:])
		runDoctor(*configPath)
	case "repair":
		reindex := fs.Bool("reindex", false, "reindex memory objects into vector store as part of repair")
		_ = fs.Parse(os.Args[2:])
		runRepair(*configPath, *reindex)
	case "ingest":
		body := addBodyFlags(fs)
		_ = fs.Parse(os.Args[2:])
		runAPICommand(*configPath, http.MethodPost, "/v1/events/ingest", mustReadBody(*body))
	case "curate":
		body := addBodyFlags(fs)
		_ = fs.Parse(os.Args[2:])
		runAPICommand(*configPath, http.MethodPost, "/v1/memory/curate", mustReadBody(*body))
	case "search":
		query := fs.String("q", "", "search query")
		status := fs.String("status", "", "memory status filter")
		minConfidence := fs.String("min-confidence", "", "minimum confidence filter")
		limit := fs.String("limit", "", "result limit")
		cursor := fs.String("cursor", "", "pagination cursor")
		includeEvents := fs.Bool("include-events", false, "include raw ingested event hits")
		_ = fs.Parse(os.Args[2:])
		values := url.Values{}
		addQuery(values, "q", *query)
		addQuery(values, "status", *status)
		addQuery(values, "min_confidence", *minConfidence)
		addQuery(values, "limit", *limit)
		addQuery(values, "cursor", *cursor)
		if *includeEvents {
			values.Set("include_events", "true")
		}
		path := "/v1/memory/search"
		if encoded := values.Encode(); encoded != "" {
			path += "?" + encoded
		}
		runAPICommand(*configPath, http.MethodGet, path, nil)
	case "get":
		id := fs.String("id", "", "memory object id")
		_ = fs.Parse(os.Args[2:])
		if strings.TrimSpace(*id) == "" {
			log.Fatal("--id is required")
		}
		runAPICommand(*configPath, http.MethodGet, "/v1/memory/"+url.PathEscape(strings.TrimSpace(*id)), nil)
	case "correct":
		id := fs.String("id", "", "memory object id")
		body := addBodyFlags(fs)
		_ = fs.Parse(os.Args[2:])
		if strings.TrimSpace(*id) == "" {
			log.Fatal("--id is required")
		}
		runAPICommand(*configPath, http.MethodPost, "/v1/memory/"+url.PathEscape(strings.TrimSpace(*id))+"/correct", mustReadBody(*body))
	case "deprecate":
		id := fs.String("id", "", "memory object id")
		body := addBodyFlags(fs)
		_ = fs.Parse(os.Args[2:])
		if strings.TrimSpace(*id) == "" {
			log.Fatal("--id is required")
		}
		runAPICommand(*configPath, http.MethodPost, "/v1/memory/"+url.PathEscape(strings.TrimSpace(*id))+"/deprecate", mustReadBody(*body))
	case "history":
		id := fs.String("id", "", "memory object id")
		action := fs.String("action", "", "action filter")
		before := fs.String("before", "", "return events before id")
		limit := fs.String("limit", "", "result limit")
		_ = fs.Parse(os.Args[2:])
		if strings.TrimSpace(*id) == "" {
			log.Fatal("--id is required")
		}
		values := url.Values{}
		addQuery(values, "action", *action)
		addQuery(values, "before", *before)
		addQuery(values, "limit", *limit)
		path := "/v1/memory/" + url.PathEscape(strings.TrimSpace(*id)) + "/history"
		if encoded := values.Encode(); encoded != "" {
			path += "?" + encoded
		}
		runAPICommand(*configPath, http.MethodGet, path, nil)
	case "graph":
		id := fs.String("id", "", "memory object id")
		depth := fs.String("depth", "", "graph traversal depth")
		limit := fs.String("limit", "", "maximum edges/nodes to return")
		_ = fs.Parse(os.Args[2:])
		if strings.TrimSpace(*id) == "" {
			log.Fatal("--id is required")
		}
		values := url.Values{}
		addQuery(values, "depth", *depth)
		addQuery(values, "limit", *limit)
		path := "/v1/memory/graph/" + url.PathEscape(strings.TrimSpace(*id))
		if encoded := values.Encode(); encoded != "" {
			path += "?" + encoded
		}
		runAPICommand(*configPath, http.MethodGet, path, nil)
	default:
		log.Fatalf("unknown command: %s", cmd)
	}
}

func usage() {
	fmt.Println("usage: rmemctl <init|status|stats|doctor|repair|promote|dream|migrate|quality|report|retention|compact|reindex|rebuild-index|export|import|backup|restore|health|ingest|curate|search|get|correct|deprecate|history|graph> [--config path]")
}

const portableVersion = "rmem.portable.v1"

type portableRecord struct {
	Kind     string                      `json:"kind"`
	Version  string                      `json:"version"`
	Event    *events.Envelope            `json:"event,omitempty"`
	Memory   *models.MemoryObject        `json:"memory,omitempty"`
	Envelope *contracts.MutationEnvelope `json:"envelope,omitempty"`
}

type doctorCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type initOptions struct {
	DataDir          string
	QdrantURL        string
	QdrantCollection string
	Bind             string
	Port             int
	APIKey           string
	ReadAPIKey       string
	WriteAPIKey      string
	AdminAPIKey      string
	Force            bool
}

func runInit(configPath string, opts initOptions) {
	configPath = strings.TrimSpace(configPath)
	if configPath == "" {
		log.Fatal("--config is required")
	}
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		log.Fatal("--data-dir is required")
	}
	if _, err := os.Stat(configPath); err == nil && !opts.Force {
		log.Fatalf("config already exists: %s (use --force to overwrite)", configPath)
	} else if err != nil && !os.IsNotExist(err) {
		log.Fatalf("stat config: %v", err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		log.Fatalf("create data dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "backups"), 0o755); err != nil {
		log.Fatalf("create backups dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		log.Fatalf("create config dir: %v", err)
	}

	sqlitePath := filepath.Join(dataDir, "rmem.sqlite")
	qdrantCollection := strings.TrimSpace(opts.QdrantCollection)
	if strings.TrimSpace(opts.QdrantURL) == "" {
		qdrantCollection = ""
	}
	apiKeysYAML := scopedKeysYAML(opts)
	content := fmt.Sprintf(`server:
  bind: %q
  port: %d
  api_key: %q%s
  max_body_bytes: 1048576
  rate_limit_per_minute: 0

storage:
  sqlite_path: %q
  qdrant_url: %q
  qdrant_collection: %q

ingestion:
  max_batch_size: 200
  worker_count: 1

quality:
  eval_interval: "24h"

retention:
  event_retention_days: 90
  deprecated_memory_retention_days: 180
  stale_memory_days: 30
  max_candidates: 1000
`, strings.TrimSpace(opts.Bind), opts.Port, strings.TrimSpace(opts.APIKey), apiKeysYAML, sqlitePath, strings.TrimSpace(opts.QdrantURL), qdrantCollection)

	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		log.Fatalf("write config: %v", err)
	}
	writePrettyJSON(map[string]any{
		"status":      "ok",
		"config":      configPath,
		"data_dir":    dataDir,
		"sqlite_path": sqlitePath,
	})
}

func scopedKeysYAML(opts initOptions) string {
	entries := []struct {
		name   string
		token  string
		scopes string
	}{
		{name: "read", token: strings.TrimSpace(opts.ReadAPIKey), scopes: "[read]"},
		{name: "write", token: strings.TrimSpace(opts.WriteAPIKey), scopes: "[read, write]"},
		{name: "admin", token: strings.TrimSpace(opts.AdminAPIKey), scopes: "[admin]"},
	}
	var b strings.Builder
	for _, entry := range entries {
		if entry.token == "" {
			continue
		}
		if b.Len() == 0 {
			b.WriteString("\n  api_keys:")
		}
		b.WriteString(fmt.Sprintf("\n    - name: %q\n      token: %q\n      scopes: %s", entry.name, entry.token, entry.scopes))
	}
	return b.String()
}

func runLocalCommand(cmd, configPath string) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	store, err := sqlitestore.New(cfg.Storage.SQLitePath)
	if err != nil {
		log.Fatalf("init sqlite store: %v", err)
	}
	defer func() { _ = store.Close() }()

	switch cmd {
	case "status":
		if err := store.ApplyMigrations(); err != nil {
			log.Fatalf("migrations: %v", err)
		}
		eventCount, err := store.EventCount(context.Background())
		if err != nil {
			log.Fatalf("count events: %v", err)
		}
		memoryCount, err := store.MemoryObjectCount(context.Background())
		if err != nil {
			log.Fatalf("count memory objects: %v", err)
		}
		fmt.Printf("rmemctl status OK\nserver=%s:%d sqlite=%s\nevent_count=%d\nmemory_object_count=%d\n", cfg.Server.Bind, cfg.Server.Port, cfg.Storage.SQLitePath, eventCount, memoryCount)
	case "stats":
		if err := store.ApplyMigrations(); err != nil {
			log.Fatalf("migrations: %v", err)
		}
		runStats(cfg, store)
	case "migrate":
		if err := store.ApplyMigrations(); err != nil {
			log.Fatalf("migrations: %v", err)
		}
		fmt.Printf("rmemctl migrate OK (sqlite=%s)\n", cfg.Storage.SQLitePath)
	case "quality":
		if err := store.ApplyMigrations(); err != nil {
			log.Fatalf("migrations: %v", err)
		}
		svc := quality.NewService(store)
		metrics, err := svc.Metrics(context.Background())
		if err != nil {
			log.Fatalf("quality metrics: %v", err)
		}
		writePrettyJSON(metrics)
	case "report":
		if err := store.ApplyMigrations(); err != nil {
			log.Fatalf("migrations: %v", err)
		}
		svc := quality.NewService(store)
		report, err := svc.Report(context.Background())
		if err != nil {
			log.Fatalf("quality report: %v", err)
		}
		writePrettyJSON(report)
	case "reindex", "rebuild-index":
		runReindex(cfg, store)
	}
}

func runRetention(configPath string, apply bool, overrides retention.Policy) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	store, err := sqlitestore.New(cfg.Storage.SQLitePath)
	if err != nil {
		log.Fatalf("init sqlite store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		log.Fatalf("migrations: %v", err)
	}
	policy := retention.Policy{
		EventRetentionDays:            cfg.Retention.EventRetentionDays,
		DeprecatedMemoryRetentionDays: cfg.Retention.DeprecatedMemoryRetentionDays,
		StaleMemoryDays:               cfg.Retention.StaleMemoryDays,
		MaxCandidates:                 cfg.Retention.MaxCandidates,
	}
	if overrides.EventRetentionDays > 0 {
		policy.EventRetentionDays = overrides.EventRetentionDays
	}
	if overrides.DeprecatedMemoryRetentionDays > 0 {
		policy.DeprecatedMemoryRetentionDays = overrides.DeprecatedMemoryRetentionDays
	}
	if overrides.StaleMemoryDays > 0 {
		policy.StaleMemoryDays = overrides.StaleMemoryDays
	}
	if overrides.MaxCandidates > 0 {
		policy.MaxCandidates = overrides.MaxCandidates
	}
	svc := retention.NewService(store)
	report, err := svc.Report(context.Background(), policy, apply)
	if err != nil {
		log.Fatalf("retention report: %v", err)
	}
	writePrettyJSON(report)
}

func runExport(configPath, outPath string, includeMemory, includeEvents bool, limit int) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	store, err := sqlitestore.New(cfg.Storage.SQLitePath)
	if err != nil {
		log.Fatalf("init sqlite store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		log.Fatalf("migrations: %v", err)
	}

	var out io.Writer = os.Stdout
	var file *os.File
	if strings.TrimSpace(outPath) != "" && strings.TrimSpace(outPath) != "-" {
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			log.Fatalf("create output dir: %v", err)
		}
		file, err = os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			log.Fatalf("open output: %v", err)
		}
		defer func() { _ = file.Close() }()
		out = file
	}
	enc := json.NewEncoder(out)
	count := 0

	if includeEvents {
		eventsOut, err := store.ListEvents(context.Background(), limit)
		if err != nil {
			log.Fatalf("list events: %v", err)
		}
		for _, env := range eventsOut {
			rec := portableRecord{Kind: "event", Version: portableVersion, Event: &env}
			if err := enc.Encode(rec); err != nil {
				log.Fatalf("write event record: %v", err)
			}
			count++
		}
	}
	if includeMemory {
		objects, err := store.ListMemoryObjects(context.Background(), limit)
		if err != nil {
			log.Fatalf("list memory objects: %v", err)
		}
		for _, obj := range objects {
			env := contracts.MutationEnvelope{ActorID: "rmem-export", MutationID: "export-" + obj.ObjectID, Signature: "portable-jsonl"}
			rec := portableRecord{Kind: "memory_object", Version: portableVersion, Memory: &obj, Envelope: &env}
			if err := enc.Encode(rec); err != nil {
				log.Fatalf("write memory record: %v", err)
			}
			count++
		}
	}
	if file != nil {
		writePrettyJSON(map[string]any{"status": "ok", "records": count, "out": outPath})
	}
}

func runImport(configPath, filePath string, dryRun, doReindex bool) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	store, err := sqlitestore.New(cfg.Storage.SQLitePath)
	if err != nil {
		log.Fatalf("init sqlite store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		log.Fatalf("migrations: %v", err)
	}

	var in io.Reader = os.Stdin
	var file *os.File
	if strings.TrimSpace(filePath) != "" && strings.TrimSpace(filePath) != "-" {
		file, err = os.Open(filePath)
		if err != nil {
			log.Fatalf("open import file: %v", err)
		}
		defer func() { _ = file.Close() }()
		in = file
	}

	dec := json.NewDecoder(in)
	stats := map[string]int{"records": 0, "events": 0, "memory_objects": 0, "skipped": 0}
	importedMemory := make([]models.MemoryObject, 0)
	for {
		var rec portableRecord
		if err := dec.Decode(&rec); err != nil {
			if err == io.EOF {
				break
			}
			log.Fatalf("decode JSONL record %d: %v", stats["records"]+1, err)
		}
		stats["records"]++
		if rec.Version != portableVersion {
			log.Fatalf("record %d has unsupported version %q", stats["records"], rec.Version)
		}
		switch rec.Kind {
		case "event":
			if rec.Event == nil {
				log.Fatalf("record %d missing event", stats["records"])
			}
			env := *rec.Event
			if err := env.NormalizeAndValidate(time.Now().UTC()); err != nil {
				log.Fatalf("validate event %s: %v", env.EventID, err)
			}
			if dryRun {
				stats["events"]++
				continue
			}
			if err := store.InsertEvent(context.Background(), env); err != nil {
				if strings.Contains(strings.ToLower(err.Error()), "already exists") {
					stats["skipped"]++
					continue
				}
				log.Fatalf("import event %s: %v", env.EventID, err)
			}
			stats["events"]++
		case "memory_object":
			if rec.Memory == nil {
				log.Fatalf("record %d missing memory", stats["records"])
			}
			obj := *rec.Memory
			if err := obj.NormalizeAndValidate(time.Now().UTC()); err != nil {
				log.Fatalf("validate memory %s: %v", obj.ObjectID, err)
			}
			env := contracts.MutationEnvelope{ActorID: "rmem-import", MutationID: "import-" + obj.ObjectID, Signature: "portable-jsonl"}
			if rec.Envelope != nil {
				env = *rec.Envelope
			}
			if dryRun {
				stats["memory_objects"]++
				continue
			}
			created, err := store.CreateMemoryObject(context.Background(), obj, env)
			if err != nil {
				if strings.Contains(strings.ToLower(err.Error()), "already exists") {
					stats["skipped"]++
					continue
				}
				log.Fatalf("import memory %s: %v", obj.ObjectID, err)
			}
			importedMemory = append(importedMemory, created)
			stats["memory_objects"]++
		default:
			log.Fatalf("record %d has unsupported kind %q", stats["records"], rec.Kind)
		}
	}
	indexedCount := 0
	if !dryRun && doReindex && strings.TrimSpace(cfg.Storage.QdrantURL) != "" && len(importedMemory) > 0 {
		qdrantClient, err := qdrantstore.New(cfg.Storage.QdrantURL, cfg.Storage.QdrantCollection)
		if err != nil {
			log.Fatalf("init qdrant client: %v", err)
		}
		indexSvc := index.NewService(qdrantClient, newEmbedder(cfg), embedding.HashVectorSize)
		if err := indexSvc.Ensure(context.Background()); err != nil {
			log.Fatalf("ensure qdrant collection: %v", err)
		}
		for _, obj := range importedMemory {
			if err := indexSvc.IndexMemory(context.Background(), obj); err != nil {
				log.Fatalf("index imported memory %s: %v", obj.ObjectID, err)
			}
			indexedCount++
		}
	}
	stats["indexed"] = indexedCount
	writePrettyJSON(map[string]any{"status": "ok", "dry_run": dryRun, "stats": stats})
}

func runBackup(configPath, outPath string) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	outPath = strings.TrimSpace(outPath)
	if outPath == "" {
		stamp := time.Now().UTC().Format("20060102T150405Z")
		outPath = filepath.Join(filepath.Dir(cfg.Storage.SQLitePath), "rmem-"+stamp+".sqlite.bak")
	}
	if err := copyFile(cfg.Storage.SQLitePath, outPath); err != nil {
		log.Fatalf("backup sqlite: %v", err)
	}
	writePrettyJSON(map[string]any{"status": "ok", "source": cfg.Storage.SQLitePath, "backup": outPath})
}

func runRestore(configPath, fromPath string) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	fromPath = strings.TrimSpace(fromPath)
	if fromPath == "" {
		log.Fatal("--from is required")
	}
	if _, err := os.Stat(fromPath); err != nil {
		log.Fatalf("restore source: %v", err)
	}
	if _, err := os.Stat(cfg.Storage.SQLitePath); err == nil {
		stamp := time.Now().UTC().Format("20060102T150405Z")
		preRestore := cfg.Storage.SQLitePath + ".pre-restore-" + stamp
		if err := copyFile(cfg.Storage.SQLitePath, preRestore); err != nil {
			log.Fatalf("create pre-restore backup: %v", err)
		}
	}
	if err := copyFile(fromPath, cfg.Storage.SQLitePath); err != nil {
		log.Fatalf("restore sqlite: %v", err)
	}
	writePrettyJSON(map[string]any{"status": "ok", "restored_from": fromPath, "target": cfg.Storage.SQLitePath})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func runReindex(cfg config.Config, store *sqlitestore.Store) {
	if strings.TrimSpace(cfg.Storage.QdrantURL) == "" {
		log.Fatal("storage.qdrant_url is required for reindex")
	}
	if err := store.ApplyMigrations(); err != nil {
		log.Fatalf("migrations: %v", err)
	}
	qdrantClient, err := qdrantstore.New(cfg.Storage.QdrantURL, cfg.Storage.QdrantCollection)
	if err != nil {
		log.Fatalf("init qdrant client: %v", err)
	}
	indexSvc := index.NewService(qdrantClient, newEmbedder(cfg), embedding.HashVectorSize)
	if err := indexSvc.Ensure(context.Background()); err != nil {
		log.Fatalf("ensure qdrant collection: %v", err)
	}
	objects, err := store.ListMemoryObjects(context.Background(), 10000)
	if err != nil {
		log.Fatalf("list memory objects: %v", err)
	}
	// IndexMemories batches embed calls and Qdrant upserts, and skips
	// objects whose content hash is unchanged since the last reindex
	// (see internal/index/service.go and internal/migrations/0011_embedding_cache.sql).
	cache := sqlitestore.NewEmbeddingCacheStore(store)
	stats, err := indexSvc.IndexMemories(context.Background(), objects, cache, index.DefaultBatchSize)
	if err != nil {
		log.Fatalf("index memory objects: %v", err)
	}
	writePrettyJSON(map[string]any{
		"status":         "ok",
		"indexed_count":  len(objects),
		"embedded_count": stats.Embedded,
		"skipped_count":  stats.Skipped,
		"collection":     cfg.Storage.QdrantCollection,
	})
}

func runStats(cfg config.Config, store *sqlitestore.Store) {
	metrics, err := quality.NewService(store).Metrics(context.Background())
	if err != nil {
		log.Fatalf("quality metrics: %v", err)
	}

	sqlitePath := strings.TrimSpace(cfg.Storage.SQLitePath)
	var sqliteSize int64
	if info, err := os.Stat(sqlitePath); err == nil {
		sqliteSize = info.Size()
	}

	promotionQueued, _ := store.PromotionCandidateCount(context.Background(), "queued")
	promotionTotal, _ := store.PromotionCandidateCount(context.Background(), "")

	stats := map[string]any{
		"status":  "ok",
		"server":  fmt.Sprintf("%s:%d", cfg.Server.Bind, cfg.Server.Port),
		"sqlite":  map[string]any{"path": sqlitePath, "size_bytes": sqliteSize},
		"qdrant":  map[string]any{"configured": strings.TrimSpace(cfg.Storage.QdrantURL) != "", "url": cfg.Storage.QdrantURL, "collection": cfg.Storage.QdrantCollection},
		"metrics": metrics,
		"promotion": map[string]any{
			"candidates_total":  promotionTotal,
			"candidates_queued": promotionQueued,
		},
	}
	writePrettyJSON(stats)
}

func runPromoteCandidates(configPath string, limit int, minScore float64) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	store, err := sqlitestore.New(cfg.Storage.SQLitePath)
	if err != nil {
		log.Fatalf("init sqlite store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		log.Fatalf("migrations: %v", err)
	}
	if limit <= 0 || limit > 10000 {
		limit = 500
	}
	if minScore < 0 {
		minScore = 0
	}
	if minScore > 1 {
		minScore = 1
	}

	objects, err := store.ListMemoryObjects(context.Background(), limit)
	if err != nil {
		log.Fatalf("list memory objects: %v", err)
	}
	svc := promotion.NewService(store)
	queued := 0
	evaluated := 0
	items := make([]map[string]any, 0, len(objects))
	for _, obj := range objects {
		evaluated++
		score, reasons := promotion.Score(obj)
		queuedNow := false
		if score >= minScore {
			if _, _, didQueue, err := svc.Consider(context.Background(), obj); err != nil {
				log.Fatalf("queue promotion candidate (%s): %v", obj.ObjectID, err)
			} else if didQueue {
				queued++
				queuedNow = true
			}
		}
		items = append(items, map[string]any{
			"object_id": obj.ObjectID,
			"type":      obj.Type,
			"score":     score,
			"queued":    queuedNow,
			"reasons":   reasons,
		})
	}

	writePrettyJSON(map[string]any{
		"status":       "ok",
		"service":      "rmemctl promote",
		"evaluated":    evaluated,
		"queued":       queued,
		"min_score":    minScore,
		"sample_limit": limit,
		"results":      items,
	})
}

func runDreamCycle(configPath string, limit, clusterMinSize, staleDays int, applyRetirement, enqueue bool) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	store, err := sqlitestore.New(cfg.Storage.SQLitePath)
	if err != nil {
		log.Fatalf("init sqlite store: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.ApplyMigrations(); err != nil {
		log.Fatalf("migrations: %v", err)
	}

	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	if clusterMinSize <= 0 {
		clusterMinSize = 2
	}
	if staleDays <= 0 {
		staleDays = 45
	}
	opts := dream.Options{Limit: limit, ClusterMinSize: clusterMinSize, StaleDays: staleDays, ApplyRetirement: applyRetirement}

	if enqueue {
		idempotencyKey := fmt.Sprintf("dream-cycle-%d-%d-%d-%t", limit, clusterMinSize, staleDays, applyRetirement)
		jobID, err := store.EnqueueWorkerJob(context.Background(), dream.JobTypeCycle, map[string]any{
			"limit":            limit,
			"cluster_min_size": clusterMinSize,
			"stale_days":       staleDays,
			"apply_retirement": applyRetirement,
		}, idempotencyKey, 3)
		if err != nil {
			log.Fatalf("enqueue dream cycle: %v", err)
		}
		writePrettyJSON(map[string]any{
			"status":          "ok",
			"service":         "rmemctl dream",
			"mode":            "enqueued",
			"job_type":        dream.JobTypeCycle,
			"job_id":          jobID,
			"idempotency_key": idempotencyKey,
			"options":         opts,
		})
		return
	}

	var indexSvc *index.Service
	if strings.TrimSpace(cfg.Storage.QdrantURL) != "" {
		qdrantClient, err := qdrantstore.New(cfg.Storage.QdrantURL, cfg.Storage.QdrantCollection)
		if err == nil {
			indexSvc = index.NewService(qdrantClient, newEmbedder(cfg), embedding.HashVectorSize)
			if err := indexSvc.Ensure(context.Background()); err != nil {
				log.Fatalf("ensure qdrant collection: %v", err)
			}
		} else {
			log.Fatalf("init qdrant client: %v", err)
		}
	}

	report, err := dream.NewService(store, indexSvc).RunCycle(context.Background(), opts)
	if err != nil {
		log.Fatalf("dream cycle: %v", err)
	}
	writePrettyJSON(map[string]any{
		"status":  "ok",
		"service": "rmemctl dream",
		"mode":    "inline",
		"report":  report,
	})
}

func runDoctor(configPath string) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	checks := make([]doctorCheck, 0, 12)
	addCheck := func(name, status, message string) {
		checks = append(checks, doctorCheck{Name: name, Status: status, Message: message})
	}

	store, err := sqlitestore.New(cfg.Storage.SQLitePath)
	if err != nil {
		addCheck("database reachable", "fail", err.Error())
		writeDoctorSummary(cfg, checks)
		return
	}
	defer func() { _ = store.Close() }()

	ctx := context.Background()
	if err := store.Ping(ctx); err != nil {
		addCheck("database reachable", "fail", err.Error())
	} else {
		addCheck("database reachable", "pass", "sqlite ping OK")
	}

	if err := store.ApplyMigrations(); err != nil {
		addCheck("migrations current", "fail", err.Error())
	} else {
		addCheck("migrations current", "pass", "migrations applied")
	}

	if result, err := store.IntegrityCheck(ctx); err != nil {
		addCheck("sqlite integrity", "fail", err.Error())
	} else if strings.EqualFold(result, "ok") {
		addCheck("sqlite integrity", "pass", "PRAGMA quick_check=ok")
	} else {
		addCheck("sqlite integrity", "warn", "PRAGMA quick_check="+result)
	}

	if cfg.Feature.WorkingMemorySessions || cfg.Feature.WorkingMemoryQueues {
		wmStore, err := redisstore.NewWorkingMemoryStore(cfg.Storage.RedisURL, cfg.Storage.RedisKeyPrefix)
		if err != nil {
			addCheck("redis reachable", "fail", err.Error())
		} else if err := wmStore.Ping(ctx); err != nil {
			addCheck("redis reachable", "fail", err.Error())
			_ = wmStore.Close()
		} else {
			addCheck("redis reachable", "pass", "working memory redis ping OK")
			_ = wmStore.Close()
		}
	} else {
		addCheck("redis reachable", "warn", "working memory redis disabled by feature flags")
	}
	if strings.TrimSpace(cfg.Storage.QdrantURL) == "" {
		addCheck("vector index healthy", "warn", "qdrant disabled (storage.qdrant_url is empty)")
	} else {
		qdrantClient, err := qdrantstore.New(cfg.Storage.QdrantURL, cfg.Storage.QdrantCollection)
		if err != nil {
			addCheck("vector index healthy", "fail", err.Error())
		} else if exists, err := qdrantClient.CollectionExists(ctx); err != nil {
			addCheck("vector index healthy", "fail", err.Error())
		} else if !exists {
			addCheck("vector index healthy", "warn", "qdrant collection not found; run rmemctl reindex")
		} else {
			addCheck("vector index healthy", "pass", "qdrant collection reachable")
		}
	}

	addCheck("embeddings configured", "pass", fmt.Sprintf("hash embedder (%d dims)", embedding.HashVectorSize))

	dreamReport, dreamErr := dream.NewService(store).RunCycle(ctx, dream.Options{Limit: 25, ClusterMinSize: 1000, StaleDays: 45, ApplyRetirement: false})
	if dreamErr != nil {
		addCheck("dream engine healthy", "fail", dreamErr.Error())
	} else {
		addCheck("dream engine healthy", "pass", fmt.Sprintf("cycle probe OK (scanned=%d clusters=%d)", dreamReport.Scanned, dreamReport.Clusters))
	}

	search := retrieve.NewService(store, store)
	if strings.TrimSpace(cfg.Storage.QdrantURL) != "" {
		if qdrantClient, err := qdrantstore.New(cfg.Storage.QdrantURL, cfg.Storage.QdrantCollection); err == nil {
			search = retrieve.NewService(store, store, index.NewService(qdrantClient, newEmbedder(cfg), embedding.HashVectorSize))
		}
	}
	if _, err := search.Search(ctx, retrieve.Query{Text: "doctor probe", Limit: 1}); err != nil {
		addCheck("recall engine healthy", "fail", err.Error())
	} else {
		addCheck("recall engine healthy", "pass", "search path executed")
	}

	backupsDir := filepath.Join(filepath.Dir(cfg.Storage.SQLitePath), "backups")
	if info, err := os.Stat(backupsDir); err != nil || !info.IsDir() {
		addCheck("backups configured", "warn", "backups directory missing: "+backupsDir)
	} else {
		addCheck("backups configured", "pass", backupsDir)
	}

	if bytes, err := diskAvailableBytes(filepath.Dir(cfg.Storage.SQLitePath)); err != nil {
		addCheck("disk space OK", "warn", err.Error())
	} else if bytes < 500*1024*1024 {
		addCheck("disk space OK", "warn", fmt.Sprintf("low free disk: %d bytes", bytes))
	} else {
		addCheck("disk space OK", "pass", fmt.Sprintf("free bytes: %d", bytes))
	}

	writeDoctorSummary(cfg, checks)
}

func writeDoctorSummary(cfg config.Config, checks []doctorCheck) {
	pass, warn, fail := 0, 0, 0
	for _, check := range checks {
		switch check.Status {
		case "pass":
			pass++
		case "warn":
			warn++
		default:
			fail++
		}
	}
	writePrettyJSON(map[string]any{
		"status":       map[bool]string{true: "ok", false: "degraded"}[fail == 0],
		"service":      "rmemctl doctor",
		"server":       fmt.Sprintf("%s:%d", cfg.Server.Bind, cfg.Server.Port),
		"generated_at": time.Now().UTC().Format(time.RFC3339),
		"summary":      map[string]int{"pass": pass, "warn": warn, "fail": fail},
		"checks":       checks,
	})
}

func diskAvailableBytes(path string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return stat.Bavail * uint64(stat.Bsize), nil
}

func runRepair(configPath string, doReindex bool) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	actions := make([]map[string]any, 0, 8)
	action := func(name, status, message string) {
		actions = append(actions, map[string]any{"name": name, "status": status, "message": message})
	}

	store, err := sqlitestore.New(cfg.Storage.SQLitePath)
	if err != nil {
		log.Fatalf("init sqlite store: %v", err)
	}
	defer func() { _ = store.Close() }()

	if err := store.ApplyMigrations(); err != nil {
		log.Fatalf("migrations: %v", err)
	}
	action("migrations", "ok", "applied")

	if result, err := store.IntegrityCheck(context.Background()); err != nil {
		log.Fatalf("sqlite integrity check: %v", err)
	} else if !strings.EqualFold(result, "ok") {
		log.Fatalf("sqlite integrity check failed: %s", result)
	} else {
		action("sqlite_integrity", "ok", "quick_check=ok")
	}

	backupsDir := filepath.Join(filepath.Dir(cfg.Storage.SQLitePath), "backups")
	if err := os.MkdirAll(backupsDir, 0o755); err != nil {
		log.Fatalf("create backups dir: %v", err)
	}
	action("backups_dir", "ok", backupsDir)

	if strings.TrimSpace(cfg.Storage.QdrantURL) != "" {
		qdrantClient, err := qdrantstore.New(cfg.Storage.QdrantURL, cfg.Storage.QdrantCollection)
		if err != nil {
			log.Fatalf("init qdrant client: %v", err)
		}
		indexSvc := index.NewService(qdrantClient, newEmbedder(cfg), embedding.HashVectorSize)
		if err := indexSvc.Ensure(context.Background()); err != nil {
			log.Fatalf("ensure qdrant collection: %v", err)
		}
		action("vector_collection", "ok", "ensured")

		if doReindex {
			objects, err := store.ListMemoryObjects(context.Background(), 10000)
			if err != nil {
				log.Fatalf("list memory objects: %v", err)
			}
			for _, obj := range objects {
				if err := indexSvc.IndexMemory(context.Background(), obj); err != nil {
					log.Fatalf("index memory object %s: %v", obj.ObjectID, err)
				}
			}
			action("reindex", "ok", fmt.Sprintf("indexed %d objects", len(objects)))
		}
	} else {
		action("vector_collection", "skipped", "qdrant not configured")
	}

	writePrettyJSON(map[string]any{
		"status":       "ok",
		"service":      "rmemctl repair",
		"generated_at": time.Now().UTC().Format(time.RFC3339),
		"actions":      actions,
	})
}

func runAPICommand(configPath, method, path string, body []byte) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	endpoint := fmt.Sprintf("http://%s:%d%s", cfg.Server.Bind, cfg.Server.Port, path)
	req, err := http.NewRequestWithContext(context.Background(), method, endpoint, bytes.NewReader(body))
	if err != nil {
		log.Fatalf("build request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token := tokenForRequest(cfg, method, path); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		log.Fatalf("request %s %s: %v", method, endpoint, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Fatalf("read response: %v", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		log.Fatalf("request failed: status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	var payload any
	if err := json.Unmarshal(respBody, &payload); err != nil {
		fmt.Println(strings.TrimSpace(string(respBody)))
		return
	}
	writePrettyJSON(payload)
}

func tokenForRequest(cfg config.Config, method, path string) string {
	if strings.TrimSpace(cfg.Server.APIKey) != "" {
		return strings.TrimSpace(cfg.Server.APIKey)
	}
	required := "read"
	if method != http.MethodGet {
		required = "write"
	}
	for _, key := range cfg.Server.APIKeys {
		if cliScopeAllowed(key.Scopes, required) {
			return strings.TrimSpace(key.Token)
		}
	}
	_ = path
	return ""
}

func cliScopeAllowed(scopes []string, required string) bool {
	required = strings.ToLower(strings.TrimSpace(required))
	for _, scope := range scopes {
		switch strings.ToLower(strings.TrimSpace(scope)) {
		case "admin":
			return true
		case required:
			return true
		}
	}
	return false
}

type bodyFlags struct {
	json string
	file string
}

func addBodyFlags(fs *flag.FlagSet) *bodyFlags {
	body := &bodyFlags{}
	fs.StringVar(&body.json, "json", "", "JSON request body")
	fs.StringVar(&body.file, "file", "", "path to JSON request body file; use - for stdin")
	return body
}

func mustReadBody(flags bodyFlags) []byte {
	if strings.TrimSpace(flags.json) != "" && strings.TrimSpace(flags.file) != "" {
		log.Fatal("use either --json or --file, not both")
	}
	if strings.TrimSpace(flags.json) != "" {
		return []byte(flags.json)
	}
	if strings.TrimSpace(flags.file) == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			log.Fatalf("read stdin: %v", err)
		}
		return b
	}
	if strings.TrimSpace(flags.file) != "" {
		b, err := os.ReadFile(flags.file)
		if err != nil {
			log.Fatalf("read body file: %v", err)
		}
		return b
	}
	log.Fatal("--json or --file is required")
	return nil
}

func addQuery(values url.Values, key, value string) {
	if strings.TrimSpace(value) != "" {
		values.Set(key, strings.TrimSpace(value))
	}
}

func writePrettyJSON(v any) {
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		log.Fatalf("marshal json: %v", err)
	}
	fmt.Println(string(out))
}
