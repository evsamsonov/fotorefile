//go:build e2e

package e2e_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type planOp struct {
	Src      string
	Dst      string
	Op       string
	Category string
}

type planRow struct {
	Op       string
	Src      string
	Dst      string
	Category string
}

func (w *world) exportPlan() ([]planOp, error) {
	prev := w.stdout
	prevCode := w.exitCode
	prevRan := w.ran
	if err := w.run("plan", "export"); err != nil {
		return nil, err
	}
	if w.exitCode != 0 {
		out := w.stdout
		code := w.exitCode
		w.stdout, w.exitCode, w.ran = prev, prevCode, prevRan
		return nil, fmt.Errorf("plan export failed (exit %d):\n%s", code, out)
	}
	ops, err := parseOpsTSV(w.stdout)
	w.stdout, w.exitCode, w.ran = prev, prevCode, prevRan
	return ops, err
}

func parseOpsTSV(s string) ([]planOp, error) {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "src\tdst\top\tcategory") {
		return nil, fmt.Errorf("unexpected TSV header: %q", firstLine(s))
	}
	out := make([]planOp, 0, len(lines)-1)
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 4 {
			return nil, fmt.Errorf("bad TSV row %q", line)
		}
		out = append(out, planOp{
			Src:      parts[0],
			Dst:      parts[1],
			Op:       parts[2],
			Category: parts[3],
		})
	}
	return out, nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func relativizeSrc(w *world, abs string) (string, error) {
	abs = filepath.Clean(abs)
	for _, name := range append(append([]string{}, w.organizeDirs...), w.archiveDirs...) {
		root, err := w.dir(name)
		if err != nil {
			continue
		}
		if rel, ok := relUnderRoot(abs, root); ok {
			return rel, nil
		}
	}
	// Fall back: any known dir.
	for _, root := range w.dirs {
		if rel, ok := relUnderRoot(abs, root); ok {
			return rel, nil
		}
	}
	return "", fmt.Errorf("src %q is outside known directories", abs)
}

func relativizeDst(w *world, abs string) (string, error) {
	if abs == "" {
		return "", nil
	}
	if w.targetName == "" {
		return filepath.ToSlash(abs), nil
	}
	root, err := w.dir(w.targetName)
	if err != nil {
		return "", err
	}
	rel, ok := relUnderRoot(abs, root)
	if !ok {
		return "", fmt.Errorf("dst %q is outside target %q", abs, root)
	}
	return rel, nil
}

func comparePlanRows(want, got []planRow) error {
	norm := func(rows []planRow) []string {
		out := make([]string, len(rows))
		for i, r := range rows {
			out[i] = fmt.Sprintf("%s\t%s\t%s\t%s", r.Op, r.Src, r.Dst, r.Category)
		}
		sort.Strings(out)
		return out
	}
	wLines := norm(want)
	gLines := norm(got)
	if len(wLines) != len(gLines) {
		return fmt.Errorf("plan op count got=%d want=%d\nwant:\n%s\ngot:\n%s",
			len(gLines), len(wLines), strings.Join(wLines, "\n"), strings.Join(gLines, "\n"))
	}
	for i := range wLines {
		if wLines[i] != gLines[i] {
			return fmt.Errorf("plan mismatch at sorted[%d]\nwant:\n%s\ngot:\n%s",
				i, strings.Join(wLines, "\n"), strings.Join(gLines, "\n"))
		}
	}
	return nil
}

func checkPlanInvariants(w *world) error {
	ops, err := w.exportPlan()
	if err != nil {
		return fmt.Errorf("invariants: %w", err)
	}

	srcSeen := make(map[string]int)
	dstSeen := make(map[string]string) // lower(dst) -> dst
	for _, op := range ops {
		srcSeen[op.Src]++
		if srcSeen[op.Src] > 1 {
			return fmt.Errorf("invariant: duplicate src %q", op.Src)
		}
		if op.Dst == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(op.Dst))
		if prev, ok := dstSeen[key]; ok {
			return fmt.Errorf("invariant: case-insensitive dst collision %q and %q", prev, op.Dst)
		}
		dstSeen[key] = op.Dst

		if w.targetName != "" {
			target, err := w.dir(w.targetName)
			if err != nil {
				return err
			}
			if !isUnderRoot(op.Dst, target) {
				return fmt.Errorf("invariant: dst %q outside target", op.Dst)
			}
		}
		for name, root := range w.dirs {
			if name == w.targetName {
				continue
			}
			if isUnderRoot(op.Dst, root) {
				return fmt.Errorf("invariant: dst %q lies inside source %q", op.Dst, name)
			}
		}
		if !w.planApplied {
			if _, err := os.Stat(op.Dst); err == nil {
				return fmt.Errorf("invariant: dst already exists on disk before apply: %q", op.Dst)
			}
		}
	}

	// Related-group members must share one destination dir and basename stem
	// (production renames the whole group together on collisions).
	type key struct {
		dir  string
		stem string
	}
	type dest struct {
		dir  string
		stem string
	}
	groups := make(map[key][]dest)
	for _, op := range ops {
		// skip_dup and move_dup leave the related group intentionally:
		// move_dup lands under _duplicates/<relpath>, not next to the canonical.
		if op.Dst == "" || op.Op == "skip_dup" || op.Op == "move_dup" {
			continue
		}
		srcDir := filepath.ToSlash(filepath.Dir(op.Src))
		srcStem := strings.ToLower(strings.TrimSuffix(filepath.Base(op.Src), filepath.Ext(op.Src)))
		dstDir := filepath.ToSlash(filepath.Dir(op.Dst))
		dstStem := strings.ToLower(strings.TrimSuffix(filepath.Base(op.Dst), filepath.Ext(op.Dst)))
		k := key{dir: srcDir, stem: srcStem}
		groups[k] = append(groups[k], dest{dir: dstDir, stem: dstStem})
	}
	for k, ds := range groups {
		if len(ds) < 2 {
			continue
		}
		// Only enforce when extensions look like a related pair (raw+jpeg / heic+mov / sidecar).
		if !looksRelatedGroup(k.stem, ops, k.dir) {
			continue
		}
		baseDir := ds[0].dir
		baseStem := ds[0].stem
		for _, d := range ds[1:] {
			if !strings.EqualFold(d.dir, baseDir) {
				return fmt.Errorf("invariant: related group %q/%q split across dirs", k.dir, k.stem)
			}
			if !strings.EqualFold(d.stem, baseStem) {
				return fmt.Errorf("invariant: related group %q/%q stems diverge: %q vs %q",
					k.dir, k.stem, baseStem, d.stem)
			}
		}
	}
	return nil
}

func looksRelatedGroup(stem string, ops []planOp, srcDir string) bool {
	var exts []string
	for _, op := range ops {
		if filepath.ToSlash(filepath.Dir(op.Src)) != srcDir {
			continue
		}
		s := strings.ToLower(strings.TrimSuffix(filepath.Base(op.Src), filepath.Ext(op.Src)))
		if s != stem {
			continue
		}
		exts = append(exts, strings.ToLower(strings.TrimPrefix(filepath.Ext(op.Src), ".")))
	}
	has := func(e string) bool {
		for _, x := range exts {
			if x == e {
				return true
			}
		}
		return false
	}
	raw := has("cr2") || has("cr3") || has("nef") || has("dng") || has("arw")
	jpeg := has("jpg") || has("jpeg")
	heic := has("heic") || has("heif")
	mov := has("mov")
	sidecar := has("xmp") || has("aae") || has("thm")
	return (raw && jpeg) || (heic && mov) || (sidecar && (raw || jpeg || heic))
}
