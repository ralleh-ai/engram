-- FTS5 virtual table replacing the leading-wildcard LIKE '%text%' full-table
-- scan search over memory_objects(content, type, classification). Uses the
-- external-content pattern so memory_objects remains the source of truth and
-- the FTS index is kept in sync via triggers.
CREATE VIRTUAL TABLE IF NOT EXISTS memory_objects_fts USING fts5(
  content,
  type,
  classification,
  content='memory_objects',
  content_rowid='rowid'
);

-- Backfill any existing rows (no-op on a fresh database).
INSERT INTO memory_objects_fts(rowid, content, type, classification)
SELECT rowid, content, type, classification FROM memory_objects;

CREATE TRIGGER IF NOT EXISTS memory_objects_fts_ai AFTER INSERT ON memory_objects BEGIN
  INSERT INTO memory_objects_fts(rowid, content, type, classification)
  VALUES (new.rowid, new.content, new.type, new.classification);
END;

CREATE TRIGGER IF NOT EXISTS memory_objects_fts_ad AFTER DELETE ON memory_objects BEGIN
  INSERT INTO memory_objects_fts(memory_objects_fts, rowid, content, type, classification)
  VALUES ('delete', old.rowid, old.content, old.type, old.classification);
END;

CREATE TRIGGER IF NOT EXISTS memory_objects_fts_au AFTER UPDATE ON memory_objects BEGIN
  INSERT INTO memory_objects_fts(memory_objects_fts, rowid, content, type, classification)
  VALUES ('delete', old.rowid, old.content, old.type, old.classification);
  INSERT INTO memory_objects_fts(rowid, content, type, classification)
  VALUES (new.rowid, new.content, new.type, new.classification);
END;
