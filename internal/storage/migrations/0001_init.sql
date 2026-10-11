CREATE TABLE sources (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    root_path    TEXT NOT NULL UNIQUE,
    last_scan_at DATETIME,
    created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE groups (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    kind       TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- kind: photo | raw | video | sidecar
-- taken_at_source: exif | video | filename | mtime
-- reliable/missing are stored as INTEGER (0/1), SQLite has no native BOOLEAN.
CREATE TABLE files (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    source_id       INTEGER NOT NULL REFERENCES sources (id) ON DELETE CASCADE,
    rel_path        TEXT NOT NULL,
    size            INTEGER NOT NULL,
    mtime           DATETIME NOT NULL,
    kind            TEXT NOT NULL,
    taken_at        DATETIME,
    taken_at_source TEXT,
    reliable        INTEGER NOT NULL DEFAULT 0,
    partial_hash    TEXT,
    full_hash       TEXT,
    group_id        INTEGER REFERENCES groups (id) ON DELETE SET NULL,
    missing         INTEGER NOT NULL DEFAULT 0,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (source_id, rel_path)
);

CREATE INDEX idx_files_source_id ON files (source_id);
CREATE INDEX idx_files_group_id ON files (group_id);
CREATE INDEX idx_files_partial_hash ON files (partial_hash);
CREATE INDEX idx_files_full_hash ON files (full_hash);

-- mode: copy | move
-- source_ids: JSON array of sources.id included in the plan
CREATE TABLE plans (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    mode            TEXT NOT NULL,
    target_root     TEXT NOT NULL,
    layout_tpl      TEXT NOT NULL,
    name_tpl        TEXT NOT NULL,
    dup_policy      TEXT NOT NULL,
    unsorted_policy TEXT NOT NULL,
    source_ids      TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'draft'
);

-- op: copy | move | move_dup | skip_dup
-- status: pending | done | error | skipped
CREATE TABLE operations (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    plan_id     INTEGER NOT NULL REFERENCES plans (id) ON DELETE CASCADE,
    file_id     INTEGER NOT NULL REFERENCES files (id) ON DELETE CASCADE,
    src_path    TEXT NOT NULL,
    dst_path    TEXT NOT NULL,
    op          TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending',
    error       TEXT,
    verified_at DATETIME,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_operations_plan_id ON operations (plan_id);
CREATE INDEX idx_operations_file_id ON operations (file_id);
CREATE INDEX idx_operations_status ON operations (status);

-- plan_id is nullable: cleanup deletions are not tied to a plan.
CREATE TABLE journal (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    op_type     TEXT NOT NULL,
    src_path    TEXT NOT NULL,
    dst_path    TEXT NOT NULL,
    hash        TEXT,
    executed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    plan_id     INTEGER REFERENCES plans (id) ON DELETE SET NULL
);

CREATE INDEX idx_journal_plan_id ON journal (plan_id);
