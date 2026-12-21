package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/template"
)

type planFlags struct {
	sources        []string
	archive        string
	target         string
	mode           string
	layout         string
	name           string
	dupPolicy      string
	unsortedPolicy string
	yes            bool
	dryRun         bool
	sourceSet      bool
	archiveSet     bool
	targetSet      bool
	modeSet        bool
	layoutSet      bool
	nameSet        bool
	dupPolicySet   bool
	unsortedSet    bool
	yesSet         bool
}

func (a *app) newPlanCmd() *cobra.Command {
	f := &planFlags{}
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Interactively plan how scanned media should be organized",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			f.sourceSet = cmd.Flags().Changed("source")
			f.archiveSet = cmd.Flags().Changed("archive")
			f.targetSet = cmd.Flags().Changed("target")
			f.modeSet = cmd.Flags().Changed("mode")
			f.layoutSet = cmd.Flags().Changed("layout")
			f.nameSet = cmd.Flags().Changed("name")
			f.dupPolicySet = cmd.Flags().Changed("dup-policy")
			f.unsortedSet = cmd.Flags().Changed("unsorted-policy")
			f.yesSet = cmd.Flags().Changed("yes")
			return newPlanRunner(a.db, f).run(cmd)
		},
	}

	addPlanFlags(cmd, f)
	cmd.AddCommand(a.newPlanShowCmd())
	cmd.AddCommand(a.newPlanExportCmd())
	cmd.AddCommand(a.newPlanListCmd())
	cmd.AddCommand(a.newPlanRmCmd())
	return cmd
}

func addPlanFlags(cmd *cobra.Command, f *planFlags) {
	cmd.Flags().StringSliceVarP(
		&f.sources,
		"source",
		"s",
		nil,
		"organizing source id or path (repeatable)",
	)
	cmd.Flags().StringSlice("archive-source", nil, "removed: use --archive")
	_ = cmd.Flags().MarkHidden("archive-source")
	cmd.Flags().StringVarP(
		&f.target,
		"target",
		"t",
		"",
		"archive directory (compatibility alias for --archive; uses archive inventory)",
	)
	cmd.Flags().StringVar(
		&f.archive,
		"archive",
		"",
		"archive directory; target and inventory-backed dedup root",
	)
	cmd.Flags().StringVar(
		&f.mode,
		"mode",
		string(plan.ModeCopy),
		"transfer mode: copy|move",
	)
	cmd.Flags().StringVar(
		&f.layout,
		"layout",
		template.DefaultStructure,
		"folder layout template or preset: year|year-month|year-month-day",
	)
	cmd.Flags().StringVar(
		&f.name,
		"name",
		template.DefaultName,
		"filename template or preset: datetime-orig|datetime|orig",
	)
	cmd.Flags().StringVar(
		&f.dupPolicy,
		"dup-policy",
		string(plan.DupKeepInPlace),
		"duplicate policy (move): keep-in-place|move-to-duplicates",
	)
	cmd.Flags().StringVar(
		&f.unsortedPolicy,
		"unsorted-policy",
		string(plan.UnsortedUseMtime),
		"unreliable dates: use-mtime-as-date|unsorted-dir|unsorted-parent",
	)
	cmd.Flags().BoolVarP(
		&f.yes,
		"yes",
		"y",
		false,
		"confirm without interactive prompt",
	)
	cmd.Flags().BoolVar(
		&f.dryRun,
		"dry-run",
		false,
		"build and print the plan without writing it to the database",
	)
}

// validateEarlyUsage runs before the database is opened so rejected flags
// cannot create, migrate, or otherwise modify the state database.
func validateEarlyUsage(cmd *cobra.Command) error {
	if cmd.Name() != "plan" {
		return nil
	}
	if flag := cmd.Flags().Lookup("archive-source"); flag != nil && flag.Changed {
		return UsageErrorf(
			"--archive-source was removed; use --archive <path> instead " +
				"(archive mode reads existing files from the archive inventory)",
		)
	}
	if cmd.Flags().Changed("archive") && cmd.Flags().Changed("target") {
		return UsageErrorf(
			"--archive and --target cannot be used together; pass the archive directory with --archive <path>",
		)
	}
	return nil
}

// nonInteractive requires every planning choice, including confirmation, to
// have been set explicitly on the command line.
func (f *planFlags) nonInteractive() bool {
	return f.sourceSet && (f.targetSet || f.archiveSet) && f.modeSet && f.layoutSet &&
		f.nameSet && f.dupPolicySet && f.unsortedSet && f.yesSet && f.yes
}

func parseMode(s string) (plan.Mode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "copy":
		return plan.ModeCopy, nil
	case "move":
		return plan.ModeMove, nil
	default:
		return "", fmt.Errorf("invalid mode %q (want copy|move)", s)
	}
}

func parseDupPolicy(s string) (plan.DupPolicy, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "keep-in-place":
		return plan.DupKeepInPlace, nil
	case "move-to-duplicates":
		return plan.DupMoveToDuplicates, nil
	default:
		return "", fmt.Errorf("invalid dup-policy %q (want keep-in-place|move-to-duplicates)", s)
	}
}

func parseUnsortedPolicy(s string) (plan.UnsortedPolicy, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "unsorted-dir":
		return plan.UnsortedDir, nil
	case "unsorted-parent":
		return plan.UnsortedParent, nil
	case "use-mtime-as-date":
		return plan.UnsortedUseMtime, nil
	default:
		return "", fmt.Errorf("invalid unsorted-policy %q (want unsorted-dir|unsorted-parent|use-mtime-as-date)", s)
	}
}

func resolveLayoutTpl(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "year":
		s = template.StructureYear
	case "year-month", "default":
		s = template.StructureYearMonth
	case "year-month-day", "day":
		s = template.StructureYearMonthDay
	}
	if err := template.Validate(s, template.KindPath); err != nil {
		return "", fmt.Errorf("layout: %w", err)
	}
	return s, nil
}

func resolveNameTpl(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "datetime-orig", "default":
		s = template.NameDateTimeOrig
	case "datetime":
		s = template.NameDateTime
	case "orig", "original":
		s = template.NameKeepOriginal
	}
	if err := template.Validate(s, template.KindName); err != nil {
		return "", fmt.Errorf("name: %w", err)
	}
	return s, nil
}

func optionsFromFlags(f *planFlags, sourceIDs []int64) (plan.Options, error) {
	mode, err := parseMode(f.mode)
	if err != nil {
		return plan.Options{}, err
	}
	layout, err := resolveLayoutTpl(f.layout)
	if err != nil {
		return plan.Options{}, err
	}
	name, err := resolveNameTpl(f.name)
	if err != nil {
		return plan.Options{}, err
	}
	dup, err := parseDupPolicy(f.dupPolicy)
	if err != nil {
		return plan.Options{}, err
	}
	unsorted, err := parseUnsortedPolicy(f.unsortedPolicy)
	if err != nil {
		return plan.Options{}, err
	}
	target := strings.TrimSpace(f.target)
	if f.archiveSet {
		target = strings.TrimSpace(f.archive)
	}
	if target == "" {
		return plan.Options{}, fmt.Errorf("archive is required (use --archive <path>)")
	}
	if len(sourceIDs) == 0 {
		return plan.Options{}, fmt.Errorf("at least one --source is required")
	}
	return plan.Options{
		TargetRoot:     target,
		Mode:           mode,
		LayoutTpl:      layout,
		NameTpl:        name,
		DupPolicy:      dup,
		UnsortedPolicy: unsorted,
		SourceIDs:      sourceIDs,
	}, nil
}
