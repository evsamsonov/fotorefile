package storage

import (
	"context"
	"fmt"
)

const (
	GroupKindRawJPEG   = "raw+jpeg"
	GroupKindLivePhoto = "livephoto"
	GroupKindSidecar   = "sidecar"
)

type RelatedGroupAssignment struct {
	Kind    string
	FileIDs []int64
}

// ReplaceRelatedGroupsForSource rebuilds groups for sourceID in one
// transaction (idempotent rebuild).
func (db *DB) ReplaceRelatedGroupsForSource(
	ctx context.Context,
	sourceID int64,
	groups []RelatedGroupAssignment,
) error {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace related groups: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
UPDATE files SET group_id = NULL WHERE source_id = ?`, sourceID); err != nil {
		return fmt.Errorf("clear group_id for source %d: %w", sourceID, err)
	}

	if _, err := tx.ExecContext(ctx, `
DELETE FROM groups
WHERE id NOT IN (
    SELECT DISTINCT group_id FROM files WHERE group_id IS NOT NULL
)`); err != nil {
		return fmt.Errorf("delete orphan groups: %w", err)
	}

	insertGroup, err := tx.PrepareContext(ctx, `INSERT INTO groups (kind) VALUES (?)`)
	if err != nil {
		return fmt.Errorf("prepare insert group: %w", err)
	}
	defer func() { _ = insertGroup.Close() }()

	setGroup, err := tx.PrepareNamedContext(ctx, `
UPDATE files SET group_id = :group_id WHERE id = :file_id AND source_id = :source_id`)
	if err != nil {
		return fmt.Errorf("prepare set group_id: %w", err)
	}
	defer func() { _ = setGroup.Close() }()

	for _, g := range groups {
		if len(g.FileIDs) == 0 {
			continue
		}
		res, err := insertGroup.ExecContext(ctx, g.Kind)
		if err != nil {
			return fmt.Errorf("insert group kind %q: %w", g.Kind, err)
		}
		groupID, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("group last insert id: %w", err)
		}
		for _, fileID := range g.FileIDs {
			if _, err := setGroup.ExecContext(ctx, map[string]any{
				"group_id":  groupID,
				"file_id":   fileID,
				"source_id": sourceID,
			}); err != nil {
				return fmt.Errorf("set group_id=%d on file %d: %w", groupID, fileID, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace related groups: %w", err)
	}
	return nil
}
