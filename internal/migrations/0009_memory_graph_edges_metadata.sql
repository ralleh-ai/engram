ALTER TABLE memory_edges ADD COLUMN source_refs_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE memory_edges ADD COLUMN provenance_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE memory_edges ADD COLUMN actor_id TEXT NOT NULL DEFAULT '';
ALTER TABLE memory_edges ADD COLUMN mutation_id TEXT NOT NULL DEFAULT '';
ALTER TABLE memory_edges ADD COLUMN signature TEXT NOT NULL DEFAULT '';
