package plan

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestRenameMates_CounterExhausted(t *testing.T) {
	const dst = "/archive/2019/name.jpg"
	placed := []placedFile{{
		file: File{AbsPath: "/src/a.jpg"},
		op:   PlannedOp{DstPath: dst},
	}}
	counts := map[string]int{pathKey(dst): 1}
	dir, stem, ext := splitDest(dst)
	for n := 1; n < 10000; n++ {
		suffix := fmt.Sprintf("_%02d", n)
		counts[pathKey(filepath.Join(dir, stem+suffix+ext))] = 1
	}

	_, err := renameMates(placed, []int{0}, counts)
	if err == nil {
		t.Fatal("expected collision resolution to fail")
	}
}
