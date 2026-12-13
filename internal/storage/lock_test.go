package storage

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	lockHelperEnv   = "FOTOREFILE_TEST_LOCK_HELPER"
	lockHelperDBEnv = "FOTOREFILE_TEST_LOCK_HELPER_DB"
)

func TestNew_SecondHandleTimesOutAndReportsBusyDatabase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")

	db, err := New(dbPath)
	require.NoError(t, err)

	started := time.Now()
	_, err = New(dbPath)
	require.Error(t, err)
	assert.ErrorContains(t, err, "another fotorefile is using this database")
	assert.ErrorContains(t, err, dbPath)
	assert.GreaterOrEqual(t, time.Since(started), lockTimeout)

	require.NoError(t, db.Close())

	second, err := New(dbPath)
	require.NoError(t, err)
	require.NoError(t, second.Close())
}

func TestNew_LockHeldByAnotherProcess(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")

	cmd := exec.Command(os.Args[0], "-test.run=^TestLockHelperProcess$")
	cmd.Env = append(os.Environ(),
		lockHelperEnv+"=1",
		lockHelperDBEnv+"="+dbPath,
	)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	scanner := bufio.NewScanner(stdout)
	helperLocked := false
	for scanner.Scan() {
		if scanner.Text() == "locked" {
			helperLocked = true
			break
		}
	}
	require.True(t, helperLocked, "helper process did not acquire the lock")

	_, err = New(dbPath)
	require.Error(t, err)
	assert.ErrorContains(t, err, "another fotorefile is using this database")

	// A killed process never releases the lock itself: the kernel must.
	require.NoError(t, cmd.Process.Kill())
	_ = cmd.Wait()

	db, err := New(dbPath)
	require.NoError(t, err)
	require.NoError(t, db.Close())
}

// TestLockHelperProcess holds the database lock for TestNew_LockHeldByAnotherProcess.
// It is skipped during a normal test run and only acts in the subprocess that
// the parent test spawns with the marker environment variable set.
func TestLockHelperProcess(t *testing.T) {
	if os.Getenv(lockHelperEnv) != "1" {
		t.Skip("helper process for TestNew_LockHeldByAnotherProcess")
	}

	db, err := New(os.Getenv(lockHelperDBEnv))
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "helper: open database: %v\n", err)
		os.Exit(1)
	}
	_, _ = fmt.Fprintln(os.Stdout, "locked")

	// Block until the parent kills the process: the DB handle and the lock
	// must stay held for the whole wait.
	<-time.After(time.Hour)
	_ = db.Close()
}

func TestClose_IsIdempotent(t *testing.T) {
	db, err := New(filepath.Join(t.TempDir(), "db.sqlite"))
	require.NoError(t, err)

	require.NoError(t, db.Close())
	require.NoError(t, db.Close())
}
