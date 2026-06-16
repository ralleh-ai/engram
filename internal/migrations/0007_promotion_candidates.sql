CREATE TABLE IF NOT EXISTS promotion_candidates (
    object_id TEXT PRIMARY KEY,
    score REAL NOT NULL,
    reasons_json TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'queued',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    promoted_at TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (object_id) REFERENCES memory_objects(object_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_promotion_candidates_state_score
    ON promotion_candidates(state, score DESC);
CREATE INDEX IF NOT EXISTS idx_promotion_candidates_updated_at
    ON promotion_candidates(updated_at DESC);
