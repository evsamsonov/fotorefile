-- Category for summary/TSV and archive source ids for plan parameters.

ALTER TABLE operations ADD COLUMN category TEXT NOT NULL DEFAULT '';

ALTER TABLE plans ADD COLUMN archive_source_ids TEXT NOT NULL DEFAULT '[]';
