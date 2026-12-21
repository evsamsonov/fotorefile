package plan

import (
	"path/filepath"

	"github.com/evsamsonov/fotorefile/internal/template"
)

type placedFile struct {
	file     File
	op       PlannedOp
	reserved bool
}

func assignDestinations(files []File, opts Options) ([]placedFile, error) {
	clusters := clusterByGroup(files)
	out := make([]placedFile, 0, len(files))
	opKind := transferOp(opts.Mode)

	for _, members := range clusters {
		cluster, err := destinationsForCluster(members, opts, opKind)
		if err != nil {
			return nil, err
		}
		out = append(out, cluster...)
	}
	return out, nil
}

func destinationsForCluster(members []File, opts Options, opKind OpKind) ([]placedFile, error) {
	takenAt, reliable := bestGroupDate(members)
	policy := unsortedPolicy(opts)

	if !reliable {
		switch policy {
		case UnsortedDir:
			return unsortedPlaced(members, opts, opKind), nil
		case UnsortedParent:
			return unsortedParentPlaced(members, opts, opKind), nil
		}
	}

	primary := primaryOf(members)
	orig := originalBasename(primary.RelPath)
	// One layout/name stem per cluster; extensions differ per member.
	baseName := template.Render(nameTpl(opts), takenAt, orig, primary.Parent)
	dirRel := template.Render(layoutTpl(opts), takenAt, orig, primary.Parent)
	dir := filepath.Join(opts.TargetRoot, filepath.FromSlash(dirRel))

	out := make([]placedFile, 0, len(members))
	for _, f := range members {
		name := template.JoinName(baseName, fileExt(f.RelPath))
		out = append(out, placedFile{
			file: f,
			op: PlannedOp{
				FileID:   f.ID,
				SrcPath:  f.AbsPath,
				DstPath:  filepath.Join(dir, name),
				Op:       opKind,
				Category: CategoryDated,
			},
		})
	}
	return out, nil
}

func unsortedPlaced(members []File, opts Options, opKind OpKind) []placedFile {
	dir := filepath.Join(opts.TargetRoot, "_unsorted")
	return unsortedUnder(members, dir, opKind)
}

// unsortedParentPlaced keeps unreliable files under _unsorted/<source folder>/
// so the original location survives without fabricating a capture date.
func unsortedParentPlaced(members []File, opts Options, opKind OpKind) []placedFile {
	primary := primaryOf(members)
	dir := filepath.Join(opts.TargetRoot, "_unsorted", primary.Parent)
	return unsortedUnder(members, dir, opKind)
}

func unsortedUnder(members []File, dir string, opKind OpKind) []placedFile {
	out := make([]placedFile, 0, len(members))
	for _, f := range members {
		out = append(out, placedFile{
			file: f,
			op: PlannedOp{
				FileID:   f.ID,
				SrcPath:  f.AbsPath,
				DstPath:  filepath.Join(dir, filepath.Base(f.RelPath)),
				Op:       opKind,
				Category: CategoryUnsorted,
			},
		})
	}
	return out
}
