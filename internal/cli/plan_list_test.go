package cli

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/storage"
)

func TestPlanList_ShowsSavedPlans(t *testing.T) {
	dbPath, target, _, srcID := setupPlanFixture(t)
	moveTarget := filepath.Join(t.TempDir(), "archive-move")

	out, err := runPlanNonInteractive(t, dbPath, srcID, target)
	require.NoError(t, err, out)
	out, err = runCLI(t, moveNonInteractiveArgs(dbPath, srcID, moveTarget)...)
	require.NoError(t, err, out)

	out, err = runCLI(t, "--db", dbPath, "plan", "list")
	require.NoError(t, err, out)
	assertContains(t, out, "CREATED", "MODE", "TARGET", "STATUS", "OPS")

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	plans, err := db.ListPlans(context.Background())
	require.NoError(t, err)
	require.Len(t, plans, 2)

	// Newest first: the move plan was created last.
	assert.Equal(t, storage.PlanStatusPending, plans[0].Status)
	assert.Equal(t, "move", plans[0].Mode)
	assert.Equal(t, "copy", plans[1].Mode)
	assert.Greater(t, plans[0].ID, plans[1].ID)

	rows := planListRows(t, out)
	require.Len(t, rows, len(plans))
	for i, want := range plans {
		row := rows[i]
		require.Len(t, row, 6, "row %d: %v", i, row)
		assert.Equal(t, strconv.FormatInt(want.ID, 10), row[0])
		assert.Equal(t, want.CreatedAt.UTC().Format(time.RFC3339), row[1])
		assert.Equal(t, want.Mode, row[2])
		assert.Equal(t, want.TargetRoot, row[3])
		assert.Equal(t, storage.PlanStatusPending, row[4])
		assert.Equal(t, "3", row[5], "fixture produces three operations per plan")
	}
}

func TestPlanList_Empty(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")

	out, err := runCLI(t, "--db", dbPath, "plan", "list")
	require.NoError(t, err, out)
	assertContains(t, out, "No plans saved.")
}

func planListRows(t *testing.T, out string) [][]string {
	t.Helper()
	lines := nonEmptyLines(out)
	require.NotEmpty(t, lines)

	rows := make([][]string, 0, len(lines)-1)
	for _, line := range lines[1:] {
		rows = append(rows, strings.Fields(line))
	}
	return rows
}
