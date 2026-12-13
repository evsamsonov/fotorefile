package plan

import (
	"github.com/evsamsonov/fotorefile/internal/template"
)

type Prepared struct {
	Options Options
	Result  Result
}

// Copy mode never transfers duplicates, so DupPolicy is stored as keep-in-place.
func Prepare(files []File, opts Options) (Prepared, error) {
	if opts.Mode == ModeCopy {
		opts.DupPolicy = DupKeepInPlace
	}
	res, err := Build(files, opts)
	if err != nil {
		return Prepared{}, err
	}
	return Prepared{
		Options: opts,
		Result:  res,
	}, nil
}

type DupScale struct {
	Groups int
	Files  int
	Bytes  int64
}

// ScaleDuplicates counts duplicate groups (identical non-empty full_hash,
// count ≥ 2) among files from sourceIDs.
func ScaleDuplicates(files []File, sourceIDs []int64) DupScale {
	want := toIDSet(sourceIDs)
	byHash := make(map[string][]File)
	for _, f := range files {
		if !want[f.SourceID] || f.FullHash == "" {
			continue
		}
		byHash[f.FullHash] = append(byHash[f.FullHash], f)
	}

	var scale DupScale
	for _, group := range byHash {
		if len(group) < 2 {
			continue
		}
		scale.Groups++
		scale.Files += len(group)
		for _, f := range group {
			scale.Bytes += f.Size
		}
	}
	return scale
}

// PreviewNames renders nameTpl for up to n organizing files (order as given).
// Extension is lower-cased as in Build.
func PreviewNames(files []File, sourceIDs []int64, nameTpl string, n int) []string {
	if n <= 0 {
		return nil
	}
	if nameTpl == "" {
		nameTpl = template.DefaultName
	}
	want := toIDSet(sourceIDs)
	out := make([]string, 0, n)
	for _, f := range files {
		if !want[f.SourceID] {
			continue
		}
		base := originalBasename(f.RelPath)
		rendered := template.JoinName(template.Render(nameTpl, f.TakenAt, base, f.Parent), fileExt(f.RelPath))
		out = append(out, rendered+"  ←  "+f.RelPath)
		if len(out) >= n {
			break
		}
	}
	return out
}
