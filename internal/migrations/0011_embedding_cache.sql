-- embedding_cache tracks which memory objects have already had their
-- current content embedded and upserted into the vector store, keyed by
-- object_id + content_hash (sha256 of the same memoryText(obj) string used
-- as embedding input, see internal/index/service.go). Reindex paths use
-- this to skip re-embedding + re-upserting unchanged objects, only
-- processing objects that are new or whose content_hash has changed.
CREATE TABLE IF NOT EXISTS embedding_cache (
  object_id    TEXT PRIMARY KEY,
  content_hash TEXT NOT NULL,
  point_id     TEXT NOT NULL,
  vector_size  INTEGER NOT NULL,
  updated_at   TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_embedding_cache_content_hash ON embedding_cache(content_hash);
