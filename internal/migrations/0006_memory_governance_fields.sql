ALTER TABLE memory_objects ADD COLUMN visibility TEXT NOT NULL DEFAULT 'workspace';
ALTER TABLE memory_objects ADD COLUMN agent TEXT NOT NULL DEFAULT '';
ALTER TABLE memory_objects ADD COLUMN workspace TEXT NOT NULL DEFAULT '';
ALTER TABLE memory_objects ADD COLUMN importance REAL NOT NULL DEFAULT 0.7;
ALTER TABLE memory_objects ADD COLUMN ttl_seconds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE memory_objects ADD COLUMN promoted_at TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_memory_objects_visibility ON memory_objects(visibility);
CREATE INDEX IF NOT EXISTS idx_memory_objects_agent ON memory_objects(agent);
CREATE INDEX IF NOT EXISTS idx_memory_objects_workspace ON memory_objects(workspace);
CREATE INDEX IF NOT EXISTS idx_memory_objects_promoted_at ON memory_objects(promoted_at DESC);
