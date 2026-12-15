package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createVersion3Database(t *testing.T, path string) {
	t.Helper()
	statements := make([]string, 0, 32)
	for _, name := range []string{"0001_init.sql", "0002_plan_category_archives.sql", "0003_plan_collisions.sql"} {
		script, err := migrationsFS.ReadFile(migrationsDir + "/" + name)
		require.NoError(t, err)
		statements = append(statements, statementsOf(string(script))...)
	}
	statements = append(statements, "PRAGMA user_version = 3")
	execSQL(t, path, statements...)
}

func TestMigrate_ArchiveInventoryOnEmptyDatabase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	db, err := New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	assertUserVersion(t, db, latestMigrationVersion(t))
	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM archives`).Scan(&n))
	assert.Zero(t, n)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM archive_files`).Scan(&n))
	assert.Zero(t, n)
}

func TestMigrate_ArchiveInventorySeedsFromSavedPlans(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	createVersion3Database(t, dbPath)

	archiveRoot := filepath.Join(t.TempDir(), "archive")
	execSQL(t, dbPath,
		`INSERT INTO plans (id, mode, target_root, layout_tpl, name_tpl, dup_policy, unsorted_policy, source_ids)
		 VALUES (1, 'copy', '`+archiveRoot+`', '{yyyy}', '{orig}', 'keep-in-place', 'unsorted-dir', '[1]')`,
		`INSERT INTO journal (op_type, src_path, dst_path, hash, plan_id) VALUES
		 ('copy', '/src/a1.jpg', '`+filepath.Join(archiveRoot, "a.jpg")+`', 'h1', 1),
		 ('copy', '/src/dir/b.jpg', '`+filepath.Join(archiveRoot, "dir", "b.jpg")+`', 'hb', 1),
		 ('copy', '/src/a2.jpg', '`+filepath.Join(archiveRoot, "a.jpg")+`', 'h3', 1),
		 ('copy', '/src/unlinked.jpg', '`+filepath.Join(archiveRoot, "unlinked.jpg")+`', 'hu', NULL)`,
	)

	db, err := New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	canonical, err := CanonicalArchiveRoot(archiveRoot)
	require.NoError(t, err)
	archive, err := db.GetArchiveByRoot(context.Background(), canonical)
	require.NoError(t, err)

	rows, err := db.ListArchiveFiles(context.Background(), archive.ID)
	require.NoError(t, err)
	require.Len(t, rows, 2, "one row per distinct relative path, not per journal entry")
	byPath := make(map[string]ArchiveFile)
	for _, row := range rows {
		byPath[row.RelPath] = row
		assert.Equal(t, ArchiveStatusUnverified, row.Status)
		assert.False(t, row.Size.Valid)
		assert.False(t, row.Mtime.Valid)
	}
	assert.Equal(t, "h3", byPath["a.jpg"].Hash.String)
	assert.Equal(t, "/src/a2.jpg", byPath["a.jpg"].OriginPath.String)
	assert.Equal(t, "hb", byPath["dir/b.jpg"].Hash.String)
	assert.NotContains(t, byPath, "unlinked.jpg")

	// Reopening is idempotent and keeps the same seeded rows.
	require.NoError(t, db.Close())
	db, err = New(dbPath)
	require.NoError(t, err)
	rows, err = db.ListArchiveFiles(context.Background(), archive.ID)
	require.NoError(t, err)
	assert.Len(t, rows, 2)
}

func TestMigrate_ArchiveInventoryGlobalJournalOrderAndNullHash(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	createVersion3Database(t, dbPath)
	archiveRoot := filepath.Join(t.TempDir(), "archive")

	execSQL(t, dbPath,
		`INSERT INTO plans (id, mode, target_root, layout_tpl, name_tpl, dup_policy, unsorted_policy, source_ids) VALUES
		 (1, 'copy', '`+archiveRoot+`', '{yyyy}', '{orig}', 'keep-in-place', 'unsorted-dir', '[1]'),
		 (2, 'copy', '`+archiveRoot+`', '{yyyy}', '{orig}', 'keep-in-place', 'unsorted-dir', '[1]')`,
		// Plan 2 ran first (lower journal id), plan 1 ran later for the same path.
		`INSERT INTO journal (op_type, src_path, dst_path, hash, executed_at, plan_id) VALUES
		 ('copy', '/src/plan2.jpg', '`+filepath.Join(archiveRoot, "a.jpg")+`', 'h-plan2', '2024-01-01T00:00:01Z', 2),
		 ('copy', '/src/plan1.jpg', '`+filepath.Join(archiveRoot, "a.jpg")+`', 'h-plan1', '2024-01-01T00:00:02Z', 1),
		 ('copy', '/src/b1.jpg', '`+filepath.Join(archiveRoot, "b.jpg")+`', 'hb1', '2024-01-01T00:00:03Z', 1),
		 ('copy', '/src/b2.jpg', '`+filepath.Join(archiveRoot, "b.jpg")+`', NULL, '2024-01-01T00:00:04Z', 2)`,
	)

	db, err := New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	canonical, err := CanonicalArchiveRoot(archiveRoot)
	require.NoError(t, err)
	archive, err := db.GetArchiveByRoot(context.Background(), canonical)
	require.NoError(t, err)
	rows, err := db.ListArchiveFiles(context.Background(), archive.ID)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	byPath := make(map[string]ArchiveFile)
	for _, row := range rows {
		byPath[row.RelPath] = row
		assert.Equal(t, ArchiveStatusUnverified, row.Status)
	}

	a := byPath["a.jpg"]
	assert.Equal(t, "h-plan1", a.Hash.String)
	assert.Equal(t, "/src/plan1.jpg", a.OriginPath.String)

	b := byPath["b.jpg"]
	assert.False(t, b.Hash.Valid, "latest journal row with NULL hash must replace the previous hash")
	assert.Equal(t, "/src/b2.jpg", b.OriginPath.String)
}

func TestMigrate_DeletedPlanJournalNotSeeded(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	createVersion3Database(t, dbPath)
	archiveRoot := filepath.Join(t.TempDir(), "archive")

	execSQL(t, dbPath,
		`INSERT INTO plans (id, mode, target_root, layout_tpl, name_tpl, dup_policy, unsorted_policy, source_ids)
		 VALUES (1, 'copy', '`+archiveRoot+`', '{yyyy}', '{orig}', 'keep-in-place', 'unsorted-dir', '[1]')`,
		`INSERT INTO journal (op_type, src_path, dst_path, hash, plan_id)
		 VALUES ('copy', '/src/a.jpg', '`+filepath.Join(archiveRoot, "a.jpg")+`', 'h1', 1)`,
		`DELETE FROM plans WHERE id = 1`,
		`UPDATE journal SET plan_id = NULL`,
	)

	db, err := New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	var archives, rows int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM archives`).Scan(&archives))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM archive_files`).Scan(&rows))
	assert.Zero(t, archives, "a deleted plan's target root is not derivable")
	assert.Zero(t, rows)
}

func TestMigrate_ArchiveInventorySeedFailureRollsBack(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	createVersion3Database(t, dbPath)
	loop := filepath.Join(t.TempDir(), "loop")
	require.NoError(t, os.Symlink(loop, loop))
	execSQL(t, dbPath,
		`INSERT INTO sources (root_path) VALUES ('/Volumes/Keep')`,
		`INSERT INTO plans (id, mode, target_root, layout_tpl, name_tpl, dup_policy, unsorted_policy, source_ids)
		 VALUES (1, 'copy', '`+loop+`', '{yyyy}', '{orig}', 'keep-in-place', 'unsorted-dir', '[1]')`,
	)

	_, err := New(dbPath)
	require.Error(t, err)
	assert.ErrorContains(t, err, "seed archive inventory")

	db := openRaw(t, dbPath)
	var version int
	require.NoError(t, db.QueryRow("PRAGMA user_version").Scan(&version))
	assert.Equal(t, 3, version)

	var archivesTable, archiveFilesTable string
	require.NoError(t, db.QueryRow(
		`SELECT COALESCE((SELECT name FROM sqlite_master WHERE type='table' AND name='archives'), '')`,
	).Scan(&archivesTable))
	assert.Empty(t, archivesTable)
	require.NoError(t, db.QueryRow(
		`SELECT COALESCE((SELECT name FROM sqlite_master WHERE type='table' AND name='archive_files'), '')`,
	).Scan(&archiveFilesTable))
	assert.Empty(t, archiveFilesTable)

	var root string
	require.NoError(t, db.QueryRow(`SELECT root_path FROM sources`).Scan(&root))
	assert.Equal(t, "/Volumes/Keep", root)

	backups, err := filepath.Glob(dbPath + ".bak-v3-*")
	require.NoError(t, err)
	assert.Len(t, backups, 1)
}
