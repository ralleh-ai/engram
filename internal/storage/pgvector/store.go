package pgvector

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/ralleh-ai/ralleh-memory/internal/storage/qdrant"
)

type Store struct {
	db     *sql.DB
	table  string
	schema string
}

func New(postgresURL, schema, table string) (*Store, error) {
	postgresURL = strings.TrimSpace(postgresURL)
	if postgresURL == "" {
		return nil, fmt.Errorf("postgres url is required")
	}
	if strings.TrimSpace(schema) == "" {
		schema = "public"
	}
	if strings.TrimSpace(table) == "" {
		table = "memory_vectors"
	}
	db, err := sql.Open("pgx", postgresURL)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(5)

	return &Store{db: db, schema: schema, table: table}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) EnsureCollection(ctx context.Context, vectorSize int) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("pgvector store is not initialized")
	}
	if vectorSize <= 0 {
		return fmt.Errorf("vector size must be > 0")
	}
	qualified := s.qualifiedTable()

	if _, err := s.db.ExecContext(ctx, `CREATE EXTENSION IF NOT EXISTS vector`); err != nil {
		return fmt.Errorf("ensure vector extension: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf(`CREATE SCHEMA IF NOT EXISTS %s`, quoteIdent(s.schema))); err != nil {
		return fmt.Errorf("ensure schema: %w", err)
	}

	if err := s.ensureCompatibleVectorDim(ctx, vectorSize); err != nil {
		return err
	}

	create := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			object_id TEXT PRIMARY KEY,
			embedding vector(%d) NOT NULL,
			payload JSONB NOT NULL DEFAULT '{}'::jsonb,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`, qualified, vectorSize)
	if _, err := s.db.ExecContext(ctx, create); err != nil {
		return fmt.Errorf("ensure table: %w", err)
	}
	idx := fmt.Sprintf(`CREATE INDEX IF NOT EXISTS %s ON %s USING ivfflat (embedding vector_cosine_ops)`, quoteIdent(s.table+"_embedding_idx"), qualified)
	if _, err := s.db.ExecContext(ctx, idx); err != nil {
		return fmt.Errorf("ensure index: %w", err)
	}
	return nil
}

func (s *Store) Upsert(ctx context.Context, points []qdrant.Point) error {
	if s == nil || s.db == nil || len(points) == 0 {
		return nil
	}
	q := fmt.Sprintf(`
		INSERT INTO %s (object_id, embedding, payload, updated_at)
		VALUES ($1, $2::vector, $3::jsonb, NOW())
		ON CONFLICT (object_id) DO UPDATE
		SET embedding = EXCLUDED.embedding,
		    payload = EXCLUDED.payload,
		    updated_at = NOW()
	`, s.qualifiedTable())
	for _, p := range points {
		payload, err := json.Marshal(p.Payload)
		if err != nil {
			return fmt.Errorf("marshal payload: %w", err)
		}
		if _, err := s.db.ExecContext(ctx, q, p.ID, vectorLiteral(p.Vector), string(payload)); err != nil {
			return fmt.Errorf("upsert point %s: %w", p.ID, err)
		}
	}
	return nil
}

func (s *Store) Search(ctx context.Context, vector []float32, limit int, filter map[string]any) ([]qdrant.SearchResult, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("pgvector store is not initialized")
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	where := make([]string, 0)
	args := []any{vectorLiteral(vector)}
	arg := 2
	if status, ok := stringFilterValue(filter, "status"); ok {
		where = append(where, fmt.Sprintf(`payload->>'status' = $%d`, arg))
		args = append(args, status)
		arg++
	}
	if agent, ok := stringFilterValue(filter, "agent"); ok {
		where = append(where, fmt.Sprintf(`payload->>'agent' = $%d`, arg))
		args = append(args, agent)
		arg++
	}
	if workspace, ok := stringFilterValue(filter, "workspace"); ok {
		where = append(where, fmt.Sprintf(`payload->>'workspace' = $%d`, arg))
		args = append(args, workspace)
		arg++
	}
	if gte, ok := floatGTEFilterValue(filter, "confidence"); ok {
		where = append(where, fmt.Sprintf(`COALESCE((payload->>'confidence')::double precision, 0) >= $%d`, arg))
		args = append(args, gte)
		arg++
	}

	query := fmt.Sprintf(`SELECT object_id, payload, 1 - (embedding <=> $1::vector) AS score FROM %s`, s.qualifiedTable())
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += fmt.Sprintf(" ORDER BY embedding <=> $1::vector LIMIT $%d", arg)
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("search vectors: %w", err)
	}
	defer rows.Close()

	out := make([]qdrant.SearchResult, 0)
	for rows.Next() {
		var (
			id      string
			payload string
			score   float64
		)
		if err := rows.Scan(&id, &payload, &score); err != nil {
			return nil, fmt.Errorf("scan vector result: %w", err)
		}
		m := map[string]any{}
		if strings.TrimSpace(payload) != "" {
			_ = json.Unmarshal([]byte(payload), &m)
		}
		out = append(out, qdrant.SearchResult{ID: id, Score: score, Payload: m})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate vector results: %w", err)
	}
	return out, nil
}

func (s *Store) qualifiedTable() string {
	return quoteIdent(s.schema) + "." + quoteIdent(s.table)
}

func (s *Store) ensureCompatibleVectorDim(ctx context.Context, vectorSize int) error {
	const q = `
		SELECT a.atttypmod
		FROM pg_attribute a
		JOIN pg_class c ON a.attrelid = c.oid
		JOIN pg_namespace n ON c.relnamespace = n.oid
		WHERE n.nspname = $1 AND c.relname = $2 AND a.attname = 'embedding' AND a.attnum > 0
	`
	var typmod sql.NullInt64
	err := s.db.QueryRowContext(ctx, q, s.schema, s.table).Scan(&typmod)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check existing vector dimensions: %w", err)
	}
	if !typmod.Valid {
		return nil
	}
	existing := int(typmod.Int64 - 4)
	if existing > 0 && existing != vectorSize {
		return fmt.Errorf("existing pgvector dimension mismatch for %s.%s: have %d want %d", s.schema, s.table, existing, vectorSize)
	}
	return nil
}

func quoteIdent(v string) string {
	return `"` + strings.ReplaceAll(strings.TrimSpace(v), `"`, `""`) + `"`
}

func vectorLiteral(v []float32) string {
	parts := make([]string, 0, len(v))
	for _, x := range v {
		parts = append(parts, strconv.FormatFloat(float64(x), 'f', -1, 32))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func stringFilterValue(filter map[string]any, key string) (string, bool) {
	must, ok := filter["must"].([]map[string]any)
	if !ok {
		return "", false
	}
	for _, entry := range must {
		if strings.TrimSpace(asString(entry["key"])) != key {
			continue
		}
		match, ok := entry["match"].(map[string]any)
		if !ok {
			continue
		}
		value := strings.TrimSpace(asString(match["value"]))
		if value != "" {
			return value, true
		}
	}
	return "", false
}

func floatGTEFilterValue(filter map[string]any, key string) (float64, bool) {
	must, ok := filter["must"].([]map[string]any)
	if !ok {
		return 0, false
	}
	for _, entry := range must {
		if strings.TrimSpace(asString(entry["key"])) != key {
			continue
		}
		rangeMap, ok := entry["range"].(map[string]any)
		if !ok {
			continue
		}
		switch v := rangeMap["gte"].(type) {
		case float64:
			return v, true
		case float32:
			return float64(v), true
		case int:
			return float64(v), true
		}
	}
	return 0, false
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
