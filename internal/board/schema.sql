CREATE TABLE IF NOT EXISTS notes (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    schema_version INTEGER NOT NULL,
    level INTEGER NOT NULL,
    summary TEXT NOT NULL,
    subject TEXT NOT NULL,
    time_model TEXT NOT NULL,
    valid_from TEXT NOT NULL,
    valid_to TEXT,
    recorded_at TEXT NOT NULL,
    status TEXT NOT NULL,
    confidence REAL,
    payload TEXT NOT NULL,
    locator TEXT,
    finding_key TEXT,
    attachment_hash TEXT,
    frame TEXT NOT NULL,
    run_id TEXT NOT NULL,
    thinker TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS notes_kind ON notes(kind, frame);
CREATE INDEX IF NOT EXISTS notes_finding_key ON notes(finding_key);
CREATE TABLE IF NOT EXISTS note_subjects (
    note_id TEXT NOT NULL,
    type TEXT NOT NULL,
    ref TEXT NOT NULL,
    PRIMARY KEY (note_id, type, ref)
);
CREATE INDEX IF NOT EXISTS note_subjects_ref ON note_subjects(type, ref);
CREATE TABLE IF NOT EXISTS relations (
    src TEXT NOT NULL,
    dst TEXT NOT NULL,
    type TEXT NOT NULL,
    selector TEXT NOT NULL DEFAULT '',
    confidence REAL,
    run_id TEXT NOT NULL,
    PRIMARY KEY (src, dst, type, selector)
);
CREATE INDEX IF NOT EXISTS relations_dst ON relations(dst, type);
CREATE TABLE IF NOT EXISTS runs (
    id TEXT PRIMARY KEY,
    thinker TEXT NOT NULL,
    version TEXT NOT NULL,
    type TEXT NOT NULL,
    frame TEXT NOT NULL,
    frame_key TEXT NOT NULL,
    input_hash TEXT NOT NULL,
    input_count INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL,
    started_at TEXT NOT NULL,
    finished_at TEXT,
    seq INTEGER NOT NULL DEFAULT 0,
    input_tokens INTEGER NOT NULL DEFAULT 0,
    output_tokens INTEGER NOT NULL DEFAULT 0,
    cost_usd REAL NOT NULL DEFAULT 0,
    model TEXT,
    models TEXT,
    output_ids TEXT NOT NULL DEFAULT '[]',
    rejected TEXT NOT NULL DEFAULT '[]',
    error TEXT
);
CREATE INDEX IF NOT EXISTS runs_thinker ON runs(thinker, frame_key, status);
CREATE TABLE IF NOT EXISTS run_relations (
    run_id TEXT NOT NULL,
    src TEXT NOT NULL,
    dst TEXT NOT NULL,
    type TEXT NOT NULL,
    selector TEXT NOT NULL DEFAULT '',
    confidence REAL,
    PRIMARY KEY (run_id, src, dst, type, selector)
);
CREATE INDEX IF NOT EXISTS run_relations_src ON run_relations(src);
CREATE INDEX IF NOT EXISTS run_relations_dst ON run_relations(dst);
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE VIRTUAL TABLE IF NOT EXISTS notes_fts USING fts5(id UNINDEXED, kind UNINDEXED, summary);
