package cli

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/storage"
)

type planRmFixture struct {
	dbPath  string
	planID  int64
	srcRoot string
}

func TestPlanRm_YesDeletesPlanAndKeepsJournal(t *testing.T) {
	f := setupPlanRmFixture(t)
	before := snapshotTree(t, f.srcRoot)
	id := strconv.FormatInt(f.planID, 10)

	out, err := runCLI(t, "--db", f.dbPath, "plan", "rm", id, "--yes")
	require.NoError(t, err, out)
	assertContains(t, out,
		"Removed plan #"+id,
		"Files on disk were not modified",
		"journal history is kept",
	)
	assert.Equal(t, before, snapshotTree(t, f.srcRoot))

	db := openTestDB(t, f.dbPath)
	defer func() { _ = db.Close() }()

	_, err = db.GetPlan(context.Background(), f.planID)
	require.ErrorIs(t, err, storage.ErrPlanNotFound)

	ops, err := db.ListOperations(context.Background(), f.planID)
	require.NoError(t, err)
	assert.Empty(t, ops, "operations cascade with the plan")

	assertJournalDetached(t, db)
}

func TestPlanRm_ConfirmedWithPromptDeletesPlan(t *testing.T) {
	f := setupPlanRmFixture(t)
	db := openTestDB(t, f.dbPath)
	defer func() { _ = db.Close() }()

	confirmer := &fakePlanRmConfirmer{ok: true}
	out, err := executePlanRm(t, db, strconv.FormatInt(f.planID, 10), false, confirmer)
	require.NoError(t, err, out)
	assert.True(t, confirmer.called, "prompt must run when --yes is not set")
	assertContains(t, out, "Removed plan #"+strconv.FormatInt(f.planID, 10))

	_, err = db.GetPlan(context.Background(), f.planID)
	require.ErrorIs(t, err, storage.ErrPlanNotFound)
}

func TestPlanRm_RefusedKeepsPlan(t *testing.T) {
	f := setupPlanRmFixture(t)
	before := snapshotTree(t, f.srcRoot)

	db := openTestDB(t, f.dbPath)
	defer func() { _ = db.Close() }()

	confirmer := &fakePlanRmConfirmer{ok: false}
	out, err := executePlanRm(t, db, strconv.FormatInt(f.planID, 10), false, confirmer)
	require.NoError(t, err, out)
	assert.True(t, confirmer.called)
	assertContains(t, out, "cancelled")

	saved, err := db.GetPlan(context.Background(), f.planID)
	require.NoError(t, err)
	assert.Equal(t, f.planID, saved.ID)

	ops, err := db.ListOperations(context.Background(), f.planID)
	require.NoError(t, err)
	assert.NotEmpty(t, ops)
	assert.Equal(t, before, snapshotTree(t, f.srcRoot))

	assertJournalAttached(t, db, f.planID)
}

func TestPlanRm_NonexistentID(t *testing.T) {
	f := setupPlanRmFixture(t)

	out, err := runCLI(t, "--db", f.dbPath, "plan", "rm", "999999", "--yes")
	require.Error(t, err)
	assert.ErrorIs(t, err, storage.ErrPlanNotFound)
	assert.NotContains(t, out, "Removed plan")

	db := openTestDB(t, f.dbPath)
	defer func() { _ = db.Close() }()
	_, err = db.GetPlan(context.Background(), f.planID)
	require.NoError(t, err, "existing plan must survive")
}

func TestParsePlanIDArg(t *testing.T) {
	cases := []struct {
		arg   string
		want  int64
		valid bool
	}{
		{"7", 7, true},
		{" 42 ", 42, true},
		{"abc", 0, false},
		{"0", 0, false},
		{"-3", 0, false},
		{"1.5", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.arg, func(t *testing.T) {
			got, err := parsePlanIDArg(tc.arg)
			if !tc.valid {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "invalid plan id")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestPlanRm_InvalidIDFailsBeforePrompt(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")

	out, err := runCLI(t, "--db", dbPath, "plan", "rm", "abc", "--yes")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid plan id")
	assert.NotContains(t, out, "Removed plan")
}

func TestPlanHelp_ListsManagementCommands(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")

	out, err := runCLI(t, "--db", dbPath, "plan", "--help")
	require.NoError(t, err, out)
	assertContains(t, out, "list", "rm")
}

type fakePlanRmConfirmer struct {
	ok     bool
	called bool
}

func (f *fakePlanRmConfirmer) Confirm(_ storage.Plan) (bool, error) {
	f.called = true
	return f.ok, nil
}

// setupPlanRmFixture builds a saved plan and a journal row tied to it, so a
// deletion test can check both sides: operations removed, journal kept.
func setupPlanRmFixture(t *testing.T) planRmFixture {
	t.Helper()
	dbPath, target, srcRoot, srcID := setupPlanFixture(t)

	out, err := runPlanNonInteractive(t, dbPath, srcID, target)
	require.NoError(t, err, out)

	ctx := context.Background()
	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()

	saved, err := db.LatestPlan(ctx)
	require.NoError(t, err)
	ops, err := db.ListOperations(ctx, saved.ID)
	require.NoError(t, err)
	require.NotEmpty(t, ops)

	require.NoError(t, db.InsertJournal(ctx, storage.JournalEntry{
		OpType:  "copy",
		SrcPath: filepath.Join(srcRoot, "DCIM", "IMG_1.jpg"),
		DstPath: filepath.Join(target, "2019", "2019-04", "IMG_1.jpg"),
		PlanID:  saved.ID,
	}))

	return planRmFixture{
		dbPath:  dbPath,
		planID:  saved.ID,
		srcRoot: srcRoot,
	}
}

func executePlanRm(
	t *testing.T,
	db *storage.DB,
	arg string,
	yes bool,
	confirmer planRmConfirmer,
) (string, error) {
	t.Helper()
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())

	var out bytes.Buffer
	cmd.SetOut(&out)

	err := runPlanRm(cmd, db, arg, yes, confirmer)
	return out.String(), err
}

func assertJournalDetached(t *testing.T, db *storage.DB) {
	t.Helper()
	var (
		opType string
		planID sql.NullInt64
	)
	require.NoError(t, db.QueryRow(`SELECT op_type, plan_id FROM journal`).Scan(&opType, &planID))
	assert.Equal(t, "copy", opType)
	assert.False(t, planID.Valid, "journal.plan_id must be NULL after plan deletion")
}

func assertJournalAttached(t *testing.T, db *storage.DB, wantPlanID int64) {
	t.Helper()
	var planID sql.NullInt64
	require.NoError(t, db.QueryRow(`SELECT plan_id FROM journal`).Scan(&planID))
	require.True(t, planID.Valid)
	assert.Equal(t, wantPlanID, planID.Int64)
}
