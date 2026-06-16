CREATE TABLE IF NOT EXISTS memory_edges (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  source_object_id TEXT NOT NULL,
  relation TEXT NOT NULL,
  target_object_id TEXT NOT NULL,
  confidence REAL NOT NULL DEFAULT 0.7,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(source_object_id, relation, target_object_id)
);

CREATE INDEX IF NOT EXISTS idx_memory_edges_source ON memory_edges(source_object_id);
CREATE INDEX IF NOT EXISTS idx_memory_edges_target ON memory_edges(target_object_id);
CREATE INDEX IF NOT EXISTS idx_memory_edges_relation ON memory_edges(relation);
