-- Consolidation flags produced by the dream/consolidation cycle: likely
-- duplicate memory pairs and likely contradiction pairs. These are
-- review-only signals (status starts as 'pending_review') -- consistent
-- with the rest of this codebase's philosophy that automated consolidation
-- never silently deletes or merges accepted memory. A human/operator
-- resolves or dismisses flags explicitly; nothing here mutates
-- memory_objects directly.
CREATE TABLE IF NOT EXISTS memory_consolidation_flags (
    id TEXT PRIMARY KEY,
    flag_type TEXT NOT NULL,
    primary_object_id TEXT NOT NULL,
    related_object_id TEXT NOT NULL,
    similarity_score REAL NOT NULL DEFAULT 0,
    evidence_json TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'pending_review',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (primary_object_id) REFERENCES memory_objects(object_id) ON DELETE CASCADE,
    FOREIGN KEY (related_object_id) REFERENCES memory_objects(object_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_memory_consolidation_flags_status
    ON memory_consolidation_flags(status, flag_type);
CREATE INDEX IF NOT EXISTS idx_memory_consolidation_flags_primary
    ON memory_consolidation_flags(primary_object_id);
CREATE INDEX IF NOT EXISTS idx_memory_consolidation_flags_related
    ON memory_consolidation_flags(related_object_id);

-- One flag per unordered (primary,related) pair per flag_type per
-- consolidation pass would be nice, but pairs are stored in a canonical
-- (lexicographically smaller object_id first) order at the application
-- layer, so a plain uniqueness constraint on (flag_type, primary_object_id,
-- related_object_id) is sufficient to avoid duplicate flags across repeated
-- dream cycles while still allowing re-flagging after a prior flag is
-- dismissed/resolved and the pair is upserted again.
CREATE UNIQUE INDEX IF NOT EXISTS uq_memory_consolidation_flags_pair
    ON memory_consolidation_flags(flag_type, primary_object_id, related_object_id);
