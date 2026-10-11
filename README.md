# fotorefile

`fotorefile` is a Go command-line tool for organizing a large photo and video archive (for example a multi-terabyte disk accumulated over years): messy folders, meaningless filenames, duplicates, and split RAW+JPEG or Live Photo pairs. It scans a source, extracts metadata and file hashes, helps you interactively plan a predictable layout (for example `year/year-month/`) with meaningful names, and executes the plan as copy or move with verification — without losing data. Files are deleted only by a separate explicit command after a second check.

All process state (sources, file metadata, the operation plan, and the journal) lives in a single SQLite database, so each phase can resume after an interruption.

This project is under active development.

## Command pipeline

The main workflow is four commands, each reading and writing the shared database:

```
fotorefile scan <path>   →   fotorefile plan   →   fotorefile apply   →   fotorefile cleanup
```

- **`scan <path>`** — walks the given directory, registers it as a source in the database, extracts file metadata (primarily capture date) and computes hashes for later duplicate detection. Related files (RAW+JPEG, Live Photo, sidecars) are grouped. Scans are incremental and resumable: a rerun on the same source does not reread files that have not changed.
- **`plan`** — an interactive wizard that, using data from previous scans, helps choose the destination, copy/move mode, folder-layout and filename templates, and policies for duplicates and files without a reliable capture date. The result is an operation plan stored in the database (nothing on disk is changed).
- **`apply`** — executes the plan produced by `plan`: copies or moves files, verifies the hash after writing, keeps an operation journal, and can resume after an interruption. Source files are never deleted at this step.
- **`cleanup`** — a separate explicit command to delete confirmed duplicates left behind by an applied plan. It first prints a report of candidates (files skipped by `apply` because their content already exists in the target archive), re-reading both the candidate and its canonical copy from disk to make sure nothing has changed or corrupted since the scan — any mismatch skips that file with a reason instead of deleting it. Deletion only happens after explicit confirmation (an interactive prompt, or `--yes`/`-y` for scripts) and every deletion is recorded in the journal. This is the only command that may delete files from disk.

There is also a command for managing sources:

- **`sources`** / **`sources rm <source>`** — list sources registered in the database, and remove a finished source from the database (files on disk are not touched).

The exact commands and flags are always available via `fotorefile --help` and `fotorefile <command> --help`.

## State database (`--db`)

Every command uses the shared SQLite database. The path is set with the global `--db` flag. The default is:

```
~/.fotorefile/db.sqlite
```

Use `--db` to point at another file, for example a separate database per archive:

```bash
fotorefile --db /path/to/other.sqlite scan /Volumes/Photos
```

## Metadata: exiftool recommended

For metadata extraction (primarily capture date) `fotorefile` prefers the external [`exiftool`](https://exiftool.org/) utility, which covers nearly all photo and video formats, including HEIC and video containers. Install it with:

```bash
# macOS
brew install exiftool
```

If `exiftool` is not in `PATH`, the tool falls back to native metadata parsing. Format coverage is then limited (mainly JPEG/TIFF and basic video containers). For best results, install `exiftool`.

## Build and run

Go is required (see the version in `go.mod`).

Build the binary:

```bash
go build ./cmd/fotorefile
./fotorefile --help
```

Or run without an explicit build:

```bash
go run ./cmd/fotorefile --help
```

Example full cycle with one source:

```bash
go run ./cmd/fotorefile scan /Volumes/OldPhotos
go run ./cmd/fotorefile plan
go run ./cmd/fotorefile apply
go run ./cmd/fotorefile cleanup
```

## Tests

Unit tests (default):

```bash
make test
```

End-to-end tests drive the real `fotorefile` binary with [godog](https://github.com/cucumber/godog) scenarios under `e2e/features/` (scan + plan, English Gherkin). They assert user-visible behaviour (scan report, `plan export` TSV, disk unchanged) and run plan-invariant checks after each scenario that creates a plan.

Locally, preferred isolation is Docker (read-only root FS, no network, tmpfs only):

```bash
make e2e          # with exiftool + @small-disk
make e2e-native   # without exiftool
```

Native run (also what CI uses):

```bash
make e2e-local
# optional: GODOG_TAGS='~@small-disk && ~@exiftool' make e2e-local
```

Scenarios tagged `@exiftool` need exiftool in `PATH`. `@small-disk` needs `E2E_SMALL_DISK` pointing at a tiny volume (Docker provides `/small`).

Not covered by e2e (unit tests / out of scope): interactive TUI wizard steps, Ctrl+C mid-scan resume, progress-bar formatting.

## CI

GitHub Actions (same layout as other Go repos):

| Workflow | When | What |
| --- | --- | --- |
| `lint.yml` | push / PR | golangci-lint v2.13 |
| `test.yml` | push / PR | `go test -race` + coverage on ubuntu/macos (Codecov, soft-fail) |
| `e2e.yml` | push / PR | godog e2e on ubuntu/macos × exiftool on/off |
| `release.yml` | GitHub Release created | cross-compile `fotorefile` (linux/windows/darwin, amd64/arm64) |

## TODO

- Remove plans
