-- Name-collision count is decided at plan build time and shown again by plan show.

ALTER TABLE plans ADD COLUMN collisions_resolved INTEGER NOT NULL DEFAULT 0;
