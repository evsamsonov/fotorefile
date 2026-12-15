-- Archive inventory: archives are accounting objects and their contents are
-- cached per file. Seeding from saved plans happens in Go inside the same
-- migration transaction (see seedArchiveInventory).

CREATE TABLE archives (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    root_path  TEXT NOT NULL UNIQUE,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- size and mtime stay NULL for rows seeded from the journal without a disk
-- check. status: unverified | present | missing | changed | conflict.
CREATE TABLE archive_files (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    archive_id      INTEGER NOT NULL REFERENCES archives (id) ON DELETE CASCADE,
    rel_path        TEXT NOT NULL,
    size            INTEGER,
    mtime           DATETIME,
    hash            TEXT,
    previous_hash   TEXT,
    changed_at      DATETIME,
    taken_at        DATETIME,
    taken_at_source TEXT,
    reliable        INTEGER NOT NULL DEFAULT 0,
    group_key       TEXT,
    origin_path     TEXT,
    placed_at       DATETIME,
    status          TEXT NOT NULL DEFAULT 'unverified',
    verified_at     DATETIME,
    UNIQUE (archive_id, rel_path)
);

CREATE INDEX idx_archive_files_archive_hash ON archive_files (archive_id, hash);
CREATE INDEX idx_archive_files_archive_status ON archive_files (archive_id, status);
