package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

func TestPlanNonInteractive_CreatesPlanWithoutTouchingDisk(t *testing.T) {
	dbPath, target, srcRoot, srcID := setupPlanFixture(t)

	before := snapshotTree(t, srcRoot)
	out, err := runPlanNonInteractive(t, dbPath, srcID, target)
	require.NoError(t, err, out)
	assertContains(t, out,
		"Plan #", "created", "organize:", "archive:", srcRoot,
		"category sum:", "not copied:",
		"plan show", "apply", string(plan.ModeCopy),
	)
	assert.Equal(t, before, snapshotTree(t, srcRoot))
	assert.Empty(t, listNonProbeFiles(t, target))

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	_, ops := mustLatestOps(t, db)
	assert.Len(t, ops, 3)
	assertCategorySum(t, ops)
}

func TestPlanNonInteractive_CategorySumAndTSV(t *testing.T) {
	dbPath, target, _, srcID := setupPlanFixture(t)
	_, err := runPlanNonInteractive(t, dbPath, srcID, target)
	require.NoError(t, err)

	db := openTestDB(t, dbPath)
	saved, ops := mustLatestOps(t, db)
	require.NoError(t, db.Close())
	assertCategorySum(t, ops)

	showOut, err := runCLI(t, "--db", dbPath, "plan", "show", strconv.FormatInt(saved.ID, 10))
	require.NoError(t, err, showOut)
	assertContains(t, showOut,
		"Plan #"+strconv.FormatInt(saved.ID, 10), "dry-run", "organize:", "category sum:",
	)

	tsvPath := filepath.Join(t.TempDir(), "ops.tsv")
	_, err = runCLI(t,
		"--db", dbPath, "plan", "export", strconv.FormatInt(saved.ID, 10),
		"--format=tsv", "-o", tsvPath,
	)
	require.NoError(t, err)
	tsv, err := os.ReadFile(tsvPath)
	require.NoError(t, err)
	lines := nonEmptyLines(string(tsv))
	require.Len(t, lines, 1+len(ops), string(tsv))
	assert.True(t, strings.HasPrefix(lines[0], "src\tdst\top\tcategory"), "tsv header: %q", lines[0])
}

func TestPlanDryRun_DoesNotWriteDB(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	target := filepath.Join(t.TempDir(), "archive")
	srcRoot := filepath.Join(t.TempDir(), "src")
	srcID := seedPlanSource(t, dbPath, srcRoot, []storage.FileRecord{
		singleExifFile("a.jpg", 10, "h1"),
	})

	out, err := runCLI(t, append(planNonInteractiveArgs(dbPath, srcID, target), "--dry-run")...)
	require.NoError(t, err, out)
	assertContains(t, out, "Dry-run plan", "not saved")

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM plans`).Scan(&n))
	assert.Equal(t, 0, n)
}

func TestWriteOpsTSV_ReplacesTabsAndNewlines(t *testing.T) {
	var b strings.Builder
	err := writeOpsTSV(&b, []storage.Operation{{
		SrcPath:  "a\tb",
		DstPath:  "c\nd",
		Op:       "copy",
		Category: "dated",
	}})
	require.NoError(t, err)
	lines := strings.Split(strings.TrimRight(b.String(), "\n"), "\n")
	require.Len(t, lines, 2)
	assert.Equal(t, "src\tdst\top\tcategory", lines[0])
	assert.Equal(t, "a b\tc d\tcopy\tdated", lines[1])
}

func setupPlanFixture(t *testing.T) (dbPath, target, srcRoot string, srcID int64) {
	t.Helper()
	dbPath = filepath.Join(t.TempDir(), "db.sqlite")
	target = filepath.Join(t.TempDir(), "archive")
	srcRoot = filepath.Join(t.TempDir(), "src")
	for _, rel := range []string{
		filepath.Join("DCIM", "IMG_1.jpg"),
		filepath.Join("backup", "IMG_1.jpg"),
		filepath.Join("other", "shot.jpg"),
	} {
		path := filepath.Join(srcRoot, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("content-"+rel), 0o644))
	}
	srcID = seedPlanSource(t, dbPath, srcRoot, []storage.FileRecord{
		{
			RelPath:       "DCIM/IMG_1.jpg",
			Size:          1000,
			Mtime:         time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			Kind:          string(media.KindPhoto),
			TakenAt:       time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			TakenAtSource: string(media.SourceEXIF),
			Reliable:      true,
			FullHash:      "hashA",
		},
		{
			RelPath:       "backup/IMG_1.jpg",
			Size:          1000,
			Mtime:         time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			Kind:          string(media.KindPhoto),
			TakenAt:       time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			TakenAtSource: string(media.SourceMtime),
			Reliable:      false,
			FullHash:      "hashA",
		},
		{
			RelPath:       "other/shot.jpg",
			Size:          2000,
			Mtime:         time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC),
			Kind:          string(media.KindPhoto),
			TakenAt:       time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC),
			TakenAtSource: string(media.SourceEXIF),
			Reliable:      true,
			FullHash:      "hashB",
		},
	})
	return dbPath, target, srcRoot, srcID
}

func singleExifFile(rel string, size int64, hash string) storage.FileRecord {
	taken := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)
	return storage.FileRecord{
		RelPath:       rel,
		Size:          size,
		Mtime:         taken,
		Kind:          string(media.KindPhoto),
		TakenAt:       taken,
		TakenAtSource: string(media.SourceEXIF),
		Reliable:      true,
		FullHash:      hash,
	}
}

func TestWizardToOptions_UsesArchiveTarget(t *testing.T) {
	state := wizardState{
		confirm:      true,
		target:       t.TempDir(),
		mode:         plan.ModeCopy,
		layoutChoice: "year-month",
		nameChoice:   "datetime-orig",
		dupPolicy:    plan.DupKeepInPlace,
		unsorted:     plan.UnsortedDir,
		sourceIDs:    []int64{1},
	}

	opts, err := state.toOptions()
	require.NoError(t, err)
	assert.Equal(t, plan.Options{
		TargetRoot:     state.target,
		Mode:           plan.ModeCopy,
		LayoutTpl:      "{yyyy}/{yyyy}-{mm}",
		NameTpl:        "{yyyy}-{mm}-{dd}_{hhmmss}_{orig}",
		DupPolicy:      plan.DupKeepInPlace,
		UnsortedPolicy: plan.UnsortedDir,
		SourceIDs:      []int64{1},
	}, opts)
}

func TestFormatLayoutOption_IncludesFullestFolder(t *testing.T) {
	st := plan.FolderFillStats{
		Template:      "{yyyy}/{yyyy}-{mm}",
		Folders:       12,
		Median:        40,
		Max:           50,
		P90:           48,
		FullestFolder: "2020/2020-01",
		FullestCount:  50,
	}
	got := formatLayoutOption(st, st.Template)
	assert.Contains(t, got, "folders=12")
	assert.Contains(t, got, "median=40")
	assert.Contains(t, got, "max=50")
	assert.Contains(t, got, "p90=48")
	assert.Contains(t, got, "fullest=2020/2020-01")
	assert.Contains(t, got, "← recommended")

	empty := formatLayoutOption(plan.FolderFillStats{Template: "{yyyy}"}, "{yyyy}")
	assert.Contains(t, empty, "no reliable dates")
	assert.NotContains(t, empty, "fullest=")
}

func TestParsePolicies(t *testing.T) {
	cases := []struct {
		dup      string
		wantDup  plan.DupPolicy
		unsorted string
		wantUn   plan.UnsortedPolicy
	}{
		{"keep-in-place", plan.DupKeepInPlace, "unsorted-dir", plan.UnsortedDir},
		{"move-to-duplicates", plan.DupMoveToDuplicates, "use-mtime-as-date", plan.UnsortedUseMtime},
	}
	for _, tc := range cases {
		dup, err := parseDupPolicy(tc.dup)
		require.NoError(t, err)
		assert.Equal(t, tc.wantDup, dup)
		unsorted, err := parseUnsortedPolicy(tc.unsorted)
		require.NoError(t, err)
		assert.Equal(t, tc.wantUn, unsorted)
	}

	_, err := parseDupPolicy("keep_in_place")
	assert.Error(t, err)
	_, err = parseUnsortedPolicy("unsorted_dir")
	assert.Error(t, err)
}

func planNonInteractiveArgs(dbPath string, srcID int64, target string) []string {
	return []string{
		"--db", dbPath, "plan",
		"--source", strconv.FormatInt(srcID, 10),
		"--target", target,
		"--mode", "copy",
		"--layout", "year-month",
		"--name", "datetime-orig",
		"--dup-policy", "keep-in-place",
		"--unsorted-policy", "unsorted-dir",
		"--yes",
	}
}

func moveNonInteractiveArgs(dbPath string, srcID int64, target string) []string {
	return []string{
		"--db", dbPath, "plan",
		"--source", strconv.FormatInt(srcID, 10),
		"--target", target,
		"--mode", "move",
		"--layout", "year-month",
		"--name", "datetime-orig",
		"--dup-policy", "move-to-duplicates",
		"--unsorted-policy", "unsorted-dir",
		"--yes",
	}
}

func runPlanNonInteractive(t *testing.T, dbPath string, srcID int64, target string) (string, error) {
	t.Helper()
	return runCLI(t, planNonInteractiveArgs(dbPath, srcID, target)...)
}

func openTestDB(t *testing.T, dbPath string) *storage.DB {
	t.Helper()
	db, err := storage.New(dbPath)
	require.NoError(t, err)
	return db
}

func mustLatestOps(t *testing.T, db *storage.DB) (storage.Plan, []storage.Operation) {
	t.Helper()
	saved, err := db.LatestPlan(context.Background())
	require.NoError(t, err)
	ops, err := db.ListOperations(context.Background(), saved.ID)
	require.NoError(t, err)
	return saved, ops
}

func assertCategorySum(t *testing.T, ops []storage.Operation) {
	t.Helper()
	var dated, unsorted, dups, skip, archive int
	for _, op := range ops {
		switch plan.Category(op.Category) {
		case plan.CategoryDated:
			dated++
		case plan.CategoryUnsorted:
			unsorted++
		case plan.CategoryDuplicates:
			dups++
		case plan.CategorySkipDup:
			skip++
		case plan.CategoryAlreadyInArchive:
			archive++
		}
	}
	sum := dated + unsorted + dups + skip + archive
	assert.Equal(t, len(ops), sum)
	assert.Equal(t, 2, dated)
	assert.Equal(t, 1, skip)
}

func seedPlanSource(t *testing.T, dbPath, root string, recs []storage.FileRecord) int64 {
	t.Helper()
	ctx := context.Background()
	db, err := storage.New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	abs, err := filepath.Abs(root)
	require.NoError(t, err)
	src, err := db.UpsertSource(ctx, abs)
	require.NoError(t, err)
	require.NoError(t, db.MarkSourceScanned(ctx, src.ID, time.Now().UTC()))
	for i := range recs {
		recs[i].SourceID = src.ID
	}
	require.NoError(t, db.UpsertFiles(ctx, recs))
	return src.ID
}

func snapshotTree(t *testing.T, root string) string {
	t.Helper()
	var b bytes.Buffer
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, _ = b.WriteString(rel)
		_, _ = b.WriteString("|")
		_, _ = b.Write(data)
		_, _ = b.WriteString("\n")
		return nil
	})
	require.NoError(t, err)
	return b.String()
}

func listNonProbeFiles(t *testing.T, root string) []string {
	t.Helper()
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return nil
	}
	var out []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		if filepath.Base(path) == ".fotorefile-write-probe" {
			return nil // write probe from EnsureTargetWritable
		}
		rel, _ := filepath.Rel(root, path)
		out = append(out, rel)
		return nil
	})
	return out
}

func nonEmptyLines(s string) []string {
	var out []string
	for line := range strings.SplitSeq(s, "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}
