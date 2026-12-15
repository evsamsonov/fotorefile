//go:build e2e

package e2e_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/cucumber/godog"
)

func initializeScenario(ctx *godog.ScenarioContext) {
	var w *world

	ctx.Before(func(ctx context.Context, sc *godog.Scenario) (context.Context, error) {
		if scenarioHasTag(sc, "@small-disk") && os.Getenv("E2E_SMALL_DISK") == "" {
			return ctx, godog.ErrSkip
		}
		var err error
		w, err = newWorld()
		return ctx, err
	})

	ctx.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		if w != nil && w.planCreated && err == nil {
			if invErr := checkPlanInvariants(w); invErr != nil {
				w.close()
				return ctx, invErr
			}
		}
		if w != nil {
			w.close()
		}
		return ctx, nil
	})

	ctx.Step(`^a directory "([^"]*)" with files:$`, func(name string, table *godog.Table) error {
		dir, err := w.ensureDir(name)
		if err != nil {
			return err
		}
		rows, err := tableMaps(table)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := writeTreeFile(dir, row["path"], row["content"], row["mtime"], row["mode"]); err != nil {
				return fmt.Errorf("write %s/%s: %w", name, row["path"], err)
			}
		}
		return w.snapshot(name)
	})

	ctx.Step(`^an empty directory "([^"]*)"$`, func(name string) error {
		dir, err := w.ensureDir(name)
		if err != nil {
			return err
		}
		if err := clearDirContents(dir); err != nil {
			return err
		}
		return w.snapshot(name)
	})

	ctx.Step(`^directory "([^"]*)" is not writable$`, func(name string) error {
		dir, err := w.dir(name)
		if err != nil {
			return err
		}
		return os.Chmod(dir, 0o555)
	})

	ctx.Step(`^exiftool is not available$`, func() error {
		w.hideExiftool = true
		return nil
	})

	ctx.Step(`^I scanned "([^"]*)"$`, func(name string) error {
		dir, err := w.dir(name)
		if err != nil {
			return err
		}
		if err := w.run("scan", dir); err != nil {
			return err
		}
		if w.exitCode != 0 {
			return fmt.Errorf("scan failed (exit %d):\n%s", w.exitCode, w.stdout)
		}
		return nil
	})

	ctx.Step(`^I delete "([^"]*)" from "([^"]*)"$`, func(rel, name string) error {
		dir, err := w.dir(name)
		if err != nil {
			return err
		}
		return os.Remove(filepath.Join(dir, filepath.FromSlash(rel)))
	})

	ctx.Step(`^I delete directory "([^"]*)"$`, func(name string) error {
		dir, err := w.dir(name)
		if err != nil {
			return err
		}
		return os.RemoveAll(dir)
	})

	ctx.Step(`^I change content of "([^"]*)" in "([^"]*)" to "([^"]*)"$`, func(rel, name, content string) error {
		dir, err := w.dir(name)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, filepath.FromSlash(rel))
		_ = os.Chmod(path, 0o644)
		data, err := contentBytes(content)
		if err != nil {
			return err
		}
		return os.WriteFile(path, data, 0o644)
	})

	ctx.Step(`^I run "([^"]*)"$`, func(cmdline string) error {
		args := splitArgs(w.expand(cmdline))
		if len(args) == 0 {
			return fmt.Errorf("empty command")
		}
		trackPlanDirs(w, args)
		return w.run(args...)
	})

	ctx.Step(`^I run "([^"]*)" with stdin "([^"]*)"$`, func(cmdline, input string) error {
		args := splitArgs(w.expand(cmdline))
		if len(args) == 0 {
			return fmt.Errorf("empty command")
		}
		trackPlanDirs(w, args)
		return w.runWithStdin(unescapeStdin(input), args...)
	})

	ctx.Step(`^the command succeeds$`, func() error {
		if !w.ran {
			return fmt.Errorf("no command was run")
		}
		if w.exitCode != 0 {
			return fmt.Errorf("exit %d\noutput:\n%s", w.exitCode, w.stdout)
		}
		return nil
	})

	ctx.Step(`^the command fails with "([^"]*)"$`, func(substr string) error {
		if !w.ran {
			return fmt.Errorf("no command was run")
		}
		if w.exitCode == 0 {
			return fmt.Errorf("expected failure, got success\noutput:\n%s", w.stdout)
		}
		want := w.expand(substr)
		if !strings.Contains(w.stdout, want) {
			return fmt.Errorf("output does not contain %q\noutput:\n%s", want, w.stdout)
		}
		return nil
	})

	ctx.Step(`^the command fails$`, func() error {
		if !w.ran {
			return fmt.Errorf("no command was run")
		}
		if w.exitCode == 0 {
			return fmt.Errorf("expected failure, got success\noutput:\n%s", w.stdout)
		}
		return nil
	})

	ctx.Step(`^the output contains "([^"]*)"$`, func(substr string) error {
		want := w.expand(substr)
		if !strings.Contains(w.stdout, want) {
			return fmt.Errorf("output does not contain %q\n---\n%s", want, w.stdout)
		}
		return nil
	})

	ctx.Step(`^the output does not contain "([^"]*)"$`, func(substr string) error {
		want := w.expand(substr)
		if strings.Contains(w.stdout, want) {
			return fmt.Errorf("output unexpectedly contains %q\n---\n%s", want, w.stdout)
		}
		return nil
	})

	matchOutputCount := func(label string, n int) error {
		re := regexp.MustCompile(`(?m)` + regexp.QuoteMeta(label) + `:\s*` + strconv.Itoa(n) + `\b`)
		if !re.MatchString(w.stdout) {
			return fmt.Errorf("output does not show %q = %d\n---\n%s", label, n, w.stdout)
		}
		return nil
	}
	ctx.Step(`^the scan report shows "([^"]*)" = (\d+)$`, matchOutputCount)
	ctx.Step(`^the output shows "([^"]*)" = (\d+)$`, matchOutputCount)

	ctx.Step(`^the plan contains exactly:$`, func(table *godog.Table) error {
		ops, err := w.exportPlan()
		if err != nil {
			return err
		}
		wantRows, err := tableMaps(table)
		if err != nil {
			return err
		}
		want := make([]planRow, 0, len(wantRows))
		for _, r := range wantRows {
			want = append(want, planRow{
				Op:       r["op"],
				Src:      filepath.ToSlash(r["src"]),
				Dst:      filepath.ToSlash(r["dst"]),
				Category: r["category"],
			})
		}
		got := make([]planRow, 0, len(ops))
		for _, op := range ops {
			srcRel, err := relativizeSrc(w, op.Src)
			if err != nil {
				return err
			}
			dstRel, err := relativizeDst(w, op.Dst)
			if err != nil {
				return err
			}
			got = append(got, planRow{
				Op:       op.Op,
				Src:      srcRel,
				Dst:      dstRel,
				Category: op.Category,
			})
		}
		return comparePlanRows(want, got)
	})

	ctx.Step(`^the sources list contains exactly:$`, func(table *godog.Table) error {
		if err := w.run("sources"); err != nil {
			return err
		}
		wantRows, err := tableMaps(table)
		if err != nil {
			return err
		}
		got := parseSourcesList(w)
		if len(got) != len(wantRows) {
			return fmt.Errorf("sources count: got %d want %d\nstdout:\n%s", len(got), len(wantRows), w.stdout)
		}
		sort.Slice(got, func(i, j int) bool { return got[i]["path"] < got[j]["path"] })
		wantSorted := append([]map[string]string{}, wantRows...)
		sort.Slice(wantSorted, func(i, j int) bool {
			return wantSorted[i]["path"] < wantSorted[j]["path"]
		})
		for i := range wantSorted {
			if got[i]["path"] != wantSorted[i]["path"] || got[i]["files"] != wantSorted[i]["files"] {
				return fmt.Errorf(
					"sources[%d]: got path=%s files=%s want path=%s files=%s\nstdout:\n%s",
					i, got[i]["path"], got[i]["files"],
					wantSorted[i]["path"], wantSorted[i]["files"], w.stdout,
				)
			}
		}
		return nil
	})

	ctx.Step(`^"([^"]*)" is unchanged$`, func(name string) error {
		before, ok := w.snapshots[name]
		if !ok {
			return fmt.Errorf("no snapshot for %q", name)
		}
		dir, err := w.dir(name)
		if err != nil {
			return err
		}
		after, err := snapshotTree(dir)
		if err != nil {
			return err
		}
		if len(before) != len(after) {
			return fmt.Errorf("%s file count changed: before=%d after=%d", name, len(before), len(after))
		}
		for k, b := range before {
			a, ok := after[k]
			if !ok {
				return fmt.Errorf("%s missing file %s", name, k)
			}
			if a.sha256 != b.sha256 || a.size != b.size || a.mode != b.mode {
				return fmt.Errorf("%s changed: %s (sha/size/mode)", name, k)
			}
		}
		return nil
	})

	ctx.Step(`^the plan has no "([^"]*)" operations$`, func(opName string) error {
		ops, err := w.exportPlan()
		if err != nil {
			return err
		}
		for _, op := range ops {
			if op.Op == opName {
				return fmt.Errorf("unexpected %q op for src %q", opName, op.Src)
			}
		}
		return nil
	})

	ctx.Step(`^the file "([^"]*)" contains "([^"]*)"$`, func(pathSpec, substr string) error {
		path := w.expand(pathSpec)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		want := w.expand(substr)
		if !strings.Contains(string(data), want) {
			return fmt.Errorf("file %s does not contain %q\n---\n%s", path, want, data)
		}
		return nil
	})

	ctx.Step(`^"([^"]*)" is empty$`, func(name string) error {
		dir, err := w.dir(name)
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		if len(entries) != 0 {
			names := make([]string, len(entries))
			for i, e := range entries {
				names[i] = e.Name()
			}
			return fmt.Errorf("%s is not empty: %v", name, names)
		}
		return nil
	})

	ctx.Step(`^"([^"]*)" contains exactly files:$`, func(name string, table *godog.Table) error {
		dir, err := w.dir(name)
		if err != nil {
			return err
		}
		snap, err := snapshotTree(dir)
		if err != nil {
			return err
		}
		files := fileSnaps(snap)
		rows, err := tableMaps(table)
		if err != nil {
			return err
		}
		want := make(map[string]string, len(rows))
		for _, r := range rows {
			data, err := contentBytes(r["content"])
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			want[filepath.ToSlash(r["path"])] = hex.EncodeToString(sum[:])
		}
		if len(files) != len(want) {
			return fmt.Errorf(
				"%s file count got=%d want=%d\ngot: %v\nwant: %v",
				name, len(files), len(want), sortedKeys(files), sortedMapKeys(want),
			)
		}
		for path, sum := range want {
			got, ok := files[path]
			if !ok {
				return fmt.Errorf("%s missing %s", name, path)
			}
			if got.sha256 != sum {
				return fmt.Errorf("%s content mismatch for %s", name, path)
			}
		}
		return nil
	})

	ctx.Step(`^the file "([^"]*)" in "([^"]*)" does not exist$`, func(rel, name string) error {
		dir, err := w.dir(name)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("file unexpectedly exists: %s", path)
		} else if !os.IsNotExist(err) {
			return err
		}
		return nil
	})

	ctx.Step(`^I remember snapshot of "([^"]*)"$`, func(name string) error {
		return w.snapshot(name)
	})
}

func (w *world) run(args ...string) error {
	return w.runWithStdin("", args...)
}

// runWithStdin runs the binary with stdin attached to a string, which makes
// the non-TTY confirmation path testable without a PTY.
func (w *world) runWithStdin(stdin string, args ...string) error {
	bin := os.Getenv("FOTOREFILE_BIN")
	full := append([]string{"--db", w.dbPath}, args...)
	cmd := exec.Command(bin, full...)
	cmd.Dir = w.root
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	env := os.Environ()
	if w.hideExiftool {
		emptyBin := filepath.Join(w.root, "empty-bin")
		if err := os.MkdirAll(emptyBin, 0o755); err != nil {
			return fmt.Errorf("create empty PATH dir: %w", err)
		}
		env = envWithoutExiftool(env, emptyBin)
	}
	// Wall-clock dates (mtime, video without an offset) render in the process
	// timezone. Fixtures set mtimes in UTC, so pin the child process to UTC to
	// keep expectations independent of the machine running the suite.
	cmd.Env = append(envWithoutTZ(env), "TZ=UTC")
	out, err := cmd.CombinedOutput()
	w.stdout = string(out)
	w.ran = true
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			w.exitCode = ee.ExitCode()
		} else {
			w.exitCode = -1
			return fmt.Errorf("run %v: %w\noutput:\n%s", full, err, out)
		}
	} else {
		w.exitCode = 0
	}
	if isPlanCreate(args) && w.exitCode == 0 {
		w.planCreated = true
	}
	if len(args) > 0 && args[0] == "apply" && w.exitCode == 0 {
		w.planApplied = true
	}
	return nil
}

// isPlanCreate reports whether args create (and save) a plan, not a plan subcommand
// such as show/export or a --dry-run that does not persist.
func isPlanCreate(args []string) bool {
	if len(args) == 0 || args[0] != "plan" {
		return false
	}
	if containsFlag(args, "--dry-run") {
		return false
	}
	if len(args) > 1 && !strings.HasPrefix(args[1], "-") {
		return false
	}
	return true
}

func trackPlanDirs(w *world, args []string) {
	if len(args) == 0 || args[0] != "plan" {
		return
	}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--source", "-s":
			if i+1 < len(args) {
				i++
				w.organizeDirs = appendUnique(w.organizeDirs, dirNameForPath(w, args[i]))
			}
		case "--archive":
			if i+1 < len(args) {
				i++
				w.targetName = dirNameForPath(w, args[i])
			}
		case "--target", "-t":
			if i+1 < len(args) {
				i++
				w.targetName = dirNameForPath(w, args[i])
			}
		}
	}
}

func dirNameForPath(w *world, abs string) string {
	for name, p := range w.dirs {
		if p == abs {
			return name
		}
	}
	return abs
}

func appendUnique(xs []string, v string) []string {
	for _, x := range xs {
		if x == v {
			return xs
		}
	}
	return append(xs, v)
}

func containsFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag || strings.HasPrefix(a, flag+"=") {
			return true
		}
	}
	return false
}

func envWithoutTZ(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		if strings.HasPrefix(e, "TZ=") {
			continue
		}
		out = append(out, e)
	}
	return out
}

// envWithoutExiftool replaces PATH entirely with emptyBin so LookPath("exiftool")
// fails. Other PATH tools are also hidden for the duration of the command.
func envWithoutExiftool(env []string, emptyBin string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			out = append(out, "PATH="+emptyBin)
			replaced = true
			continue
		}
		out = append(out, e)
	}
	if !replaced {
		out = append(out, "PATH="+emptyBin)
	}
	return out
}

// unescapeStdin expands the "\n" written in a feature-file step argument.
func unescapeStdin(s string) string {
	return strings.ReplaceAll(s, `\n`, "\n")
}

func splitArgs(s string) []string {
	var args []string
	var cur strings.Builder
	inSingle, inDouble := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'' && !inDouble:
			inSingle = !inSingle
		case c == '"' && !inSingle:
			inDouble = !inDouble
		case c == ' ' && !inSingle && !inDouble:
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}

func tableMaps(table *godog.Table) ([]map[string]string, error) {
	if len(table.Rows) < 1 {
		return nil, fmt.Errorf("empty table")
	}
	headers := make([]string, len(table.Rows[0].Cells))
	for i, c := range table.Rows[0].Cells {
		headers[i] = strings.TrimSpace(c.Value)
	}
	out := make([]map[string]string, 0, len(table.Rows)-1)
	for _, row := range table.Rows[1:] {
		m := make(map[string]string, len(headers))
		for i, h := range headers {
			val := ""
			if i < len(row.Cells) {
				val = row.Cells[i].Value
			}
			m[h] = val
		}
		out = append(out, m)
	}
	return out, nil
}

func parseSourcesList(w *world) []map[string]string {
	var got []map[string]string
	for _, line := range strings.Split(w.stdout, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "ID") || strings.HasPrefix(line, "FILES =") {
			continue
		}
		if strings.HasPrefix(line, "No sources") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		root := fields[len(fields)-1]
		files := fields[1]
		name := root
		for n, abs := range w.dirs {
			if abs == root {
				name = n
				break
			}
		}
		got = append(got, map[string]string{"path": name, "files": files})
	}
	return got
}

func sortedMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func scenarioHasTag(sc *godog.Scenario, name string) bool {
	for _, tag := range sc.Tags {
		if tag.Name == name {
			return true
		}
	}
	return false
}
