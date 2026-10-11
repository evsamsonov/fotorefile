package cli

import (
	"fmt"
	"path/filepath"

	"github.com/evsamsonov/fotorefile/internal/plan"
)

type wizardState struct {
	sourceIDs    []int64
	archiveIDs   []int64
	target       string
	mode         plan.Mode
	layoutChoice string
	customLayout string
	nameChoice   string
	customName   string
	dupPolicy    plan.DupPolicy
	unsorted     plan.UnsortedPolicy
	confirm      bool
}

func (s wizardState) resolvedLayout() string {
	if s.layoutChoice == customSentinel {
		return s.customLayout
	}
	return s.layoutChoice
}

func (s wizardState) resolvedName() string {
	if s.nameChoice == customSentinel {
		return s.customName
	}
	return s.nameChoice
}

func (s wizardState) toOptions() (plan.Options, error) {
	if !s.confirm {
		return plan.Options{}, fmt.Errorf("plan cancelled")
	}
	if overlap := intersectIDs(s.sourceIDs, s.archiveIDs); len(overlap) > 0 {
		return plan.Options{}, fmt.Errorf("source and archive-source overlap: %v", overlap)
	}
	layout, err := resolveLayoutTpl(s.resolvedLayout())
	if err != nil {
		return plan.Options{}, err
	}
	name, err := resolveNameTpl(s.resolvedName())
	if err != nil {
		return plan.Options{}, err
	}
	absTarget, err := filepath.Abs(s.target)
	if err != nil {
		return plan.Options{}, fmt.Errorf("abs path: %w", err)
	}
	return plan.Options{
		TargetRoot:       absTarget,
		Mode:             s.mode,
		LayoutTpl:        layout,
		NameTpl:          name,
		DupPolicy:        s.dupPolicy,
		UnsortedPolicy:   s.unsorted,
		SourceIDs:        s.sourceIDs,
		ArchiveSourceIDs: s.archiveIDs,
	}, nil
}
