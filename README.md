# fotorefile

[![tests](https://img.shields.io/github/actions/workflow/status/evsamsonov/fotorefile/test.yml?branch=master&style=flat-square&label=tests&logo=githubactions&logoColor=white)](https://github.com/evsamsonov/fotorefile/actions/workflows/test.yml)
[![lint](https://img.shields.io/github/actions/workflow/status/evsamsonov/fotorefile/lint.yml?branch=master&style=flat-square&label=lint&logo=githubactions&logoColor=white)](https://github.com/evsamsonov/fotorefile/actions/workflows/lint.yml)
[![e2e](https://img.shields.io/github/actions/workflow/status/evsamsonov/fotorefile/e2e.yml?branch=master&style=flat-square&label=e2e&logo=githubactions&logoColor=white)](https://github.com/evsamsonov/fotorefile/actions/workflows/e2e.yml)
[![codeql](https://img.shields.io/github/actions/workflow/status/evsamsonov/fotorefile/codeql.yml?branch=master&style=flat-square&label=codeql&logo=githubactions&logoColor=white)](https://github.com/evsamsonov/fotorefile/actions/workflows/codeql.yml)
[![release](https://img.shields.io/github/v/release/evsamsonov/fotorefile?style=flat-square&label=release)](https://github.com/evsamsonov/fotorefile/releases/latest)
[![Go version](https://img.shields.io/github/go-mod/go-version/evsamsonov/fotorefile?style=flat-square&logo=go&logoColor=white)](https://github.com/evsamsonov/fotorefile/blob/master/go.mod)
[![Go Reference](https://img.shields.io/badge/go.dev-reference-007d9c?style=flat-square&logo=go&logoColor=white)](https://pkg.go.dev/github.com/evsamsonov/fotorefile)
[![license](https://img.shields.io/github/license/evsamsonov/fotorefile?style=flat-square)](https://github.com/evsamsonov/fotorefile/blob/master/LICENSE)

`fotorefile` is a Go command-line tool for organizing a large photo and video
archive (for example a multi-terabyte disk accumulated over years): messy
folders, meaningless filenames, duplicates, and split RAW+JPEG or Live Photo
pairs. It scans a source, extracts metadata and file hashes, helps you plan a
predictable layout (for example `year/year-month/`) with meaningful names, and
executes the plan as copy or move with verification — without losing data.
Files leave the source only through an explicit `move`; duplicate deletion is a
separate explicit command after a second check.

All process state (sources, file metadata, the operation plan, and the journal)
lives in a single SQLite database, so each phase can resume after an
interruption. The database is a cache: the media on disk is the source of truth.

This is the `v0.1.0` release. See [CHANGELOG.md](CHANGELOG.md) for the release
notes and [docs/limitations.md](docs/limitations.md) before using the tool on an
archive you cannot restore from a backup.

## Demo

![fotorefile demo](docs/demo.gif)

The scripted terminal demo lives in [`docs/demo.tape`](docs/demo.tape). It
creates a small synthetic tree, scans it, creates a plan, applies it, and shows
`cleanup --dry-run`. Re-render it with
[VHS](https://github.com/charmbracelet/vhs):

```bash
vhs docs/demo.tape
```

## Command pipeline

The main workflow is four commands, each reading and writing the shared
database:

```text
fotorefile scan <path>  →  fotorefile plan  →  fotorefile apply  →  fotorefile cleanup
```

- **`scan <path>`** walks the given directory, registers it as a source in the
  database, extracts file metadata (primarily capture date), and computes hashes
  for duplicate detection. Related files (RAW+JPEG, Live Photo, sidecars) are
  grouped. Scans are incremental and resumable: a rerun does not reread files
  that have not changed.
- **`plan`** is an interactive wizard that, using previous scans, helps choose
  the destination, copy/move mode, folder-layout and filename templates, and
  policies for duplicates and files without a reliable capture date. The result
  is an operation plan stored in the database; nothing on disk is changed. Use
  `plan --archive <path>` to treat the destination as an inventory-tracked
  archive: files already present in its inventory are excluded from the plan
  without scanning the archive directory.
- **`apply`** executes the plan: copies or moves files, verifies the hash after
  writing, keeps an operation journal, and can resume after an interruption.
  A move deletes a source only after verified placement. Existing destination
  files are never overwritten. If any operation fails, `apply` continues with
  the rest, prints the report, and exits non-zero.
- **`cleanup`** is a separate explicit command that deletes confirmed duplicates
  left behind by an applied plan. It first prints a report of candidates (files
  skipped by `apply` because identical content already exists in the target
  archive), re-reading and re-hashing both the candidate and its canonical copy.
  Any mismatch skips that file with a reason. Deletion happens only after
  explicit confirmation (`--yes` for scripts), and every deletion is journaled.
  This is the only command whose purpose is deletion; `apply` removes a source
  only as part of a successful `move`.

Plan and source management:

- **`plan list`** — list saved plans with id, creation time, mode, target,
  status, and operation count.
- **`plan show [id]`** — print a human-readable report for a saved plan.
- **`plan export [id]`** — export operations as TSV (`src`, `dst`, `op`,
  `category`).
- **`plan rm <id>`** — delete a saved plan and its operations after confirmation
  (`--yes` for scripts). Files on disk are not touched; journal records of
  completed operations are kept.
- **`sources`** / **`sources rm <source>`** — list registered sources and remove
  a finished source from the database (files on disk are not touched).
- **`archive list`** — list tracked archives with file count, size and inventory
  state. On a terminal it prints an aligned table; in a pipe it prints
  `path<TAB>files<TAB>size<TAB>state` rows.
- **`archive verify <path>`** — reconcile the archive inventory with the files
  on disk (add missing rows, mark deleted files missing, re-hash changed files).
  It never deletes, renames or overwrites archive files and exits `0` even when
  discrepancies are found; problem details go to `stderr`.
- **`--archive-source`** was removed in favour of `--archive <path>`. Passing it
  fails with a hint to use `--archive`.

The archive inventory is a cache of what is physically in each archive. It is
filled by `apply` in the same transaction as the operation journal, seeded from
saved plans during the schema migration, and repaired by `archive verify` after
manual edits to the archive. Before skipping an incoming file, `plan` confirms
that the archive copy exists and matches size/mtime or its full hash; a missing
or changed copy is never treated as already present.

Existing archive files are never moved, renamed or overwritten. When an incoming
file's computed destination is occupied in the archive (including by a changed
or unverified copy), `plan` assigns the incoming file the next free `_01`, `_02`,
… suffix using the same collision resolver as name collisions, and reports the
archive collision count in the summary and dry-run report. `apply` writes only
the planned path: if a file appears there between `plan` and `apply`, an
identical file counts as completed, while different content or a directory
fails that operation with `destination already exists` without overwriting
anything or losing the source.

Run `fotorefile --help` or `fotorefile <command> --help` for the exact flags.

## Installation

### Prebuilt release archives

Download the archive for your OS and architecture from the
[Releases page](https://github.com/evsamsonov/fotorefile/releases), verify the
published checksum, and extract it. Archives contain the `fotorefile` binary,
`LICENSE`, `NOTICE`, and `THIRD_PARTY_LICENSES.md`.

Supported release targets:

| Platform | Architectures | Status |
| --- | --- | --- |
| Linux | `amd64`, `arm64` | Supported and tested in CI |
| macOS | `amd64`, `arm64` | Supported and tested in CI |
| Windows | — | **Not supported or tested; no release archives** |

The code may compile on Windows, but the atomic no-replace rename used by `move`
is only implemented for Linux and macOS. Do not use Windows for a real archive.

### `go install`

With the Go version from `go.mod`:

```bash
go install github.com/evsamsonov/fotorefile/cmd/fotorefile@v0.1.0
fotorefile --version
```

### Build from source

```bash
git clone https://github.com/evsamsonov/fotorefile.git
cd fotorefile
make build
./bin/fotorefile --version
```

Or with `go build` directly:

```bash
go build -o bin/fotorefile ./cmd/fotorefile
```

### macOS quarantine workaround

The macOS binaries in `v0.1.0` are not signed or notarized. If macOS quarantines
a downloaded binary, verify the checksum from the release page first, then
remove the quarantine attribute:

```bash
xattr -d com.apple.quarantine ./fotorefile
./fotorefile --version
```

If the attribute is on the extracted directory or archive instead, apply the
command to that path. Do not disable Gatekeeper globally.

## Quick start

Scan a source, create a plan non-interactively, apply it, and inspect cleanup
candidates without deleting anything:

```bash
# 1. Scan one or more source trees.
fotorefile scan /Volumes/OldPhotos

# 2. Create a copy plan. All choices are explicit, so the wizard is skipped.
fotorefile plan \
  --source /Volumes/OldPhotos \
  --archive /Volumes/Archive \
  --mode copy \
  --layout year-month-day \
  --name datetime-orig \
  --dup-policy keep-in-place \
  --unsorted-policy unsorted-dir \
  --yes

# 3. Inspect the saved plan and execute it.
fotorefile plan list
fotorefile plan show 1
fotorefile apply 1

# 4. Report duplicate candidates without deleting them.
fotorefile cleanup --dry-run

# 5. Delete only after reviewing the report.
fotorefile cleanup --yes
```

For an interactive plan, omit the flags and run `fotorefile plan`. The wizard
asks for the same choices and shows a summary before saving.

Use `--mode move` to move files instead of copying. In move mode, duplicates can
be left in place or moved to `_duplicates/` inside the target. `--target` is
still accepted as a compatibility alias for the archive destination and uses the
same archive inventory semantics; prefer `--archive <path>` as the documented
spelling.

Folder-layout and filename templates accept date tokens (`{yyyy}`, `{mm}`,
`{dd}`, `{hhmmss}`, `{hh}`, `{min}`, `{ss}`), `{orig}` for the original
basename, and `{parent}` for the file's immediate source folder (or the source
root's name for files at the root). Layout templates must still contain a date
token.

Files whose capture date falls back to `mtime` are laid out by that date by
default (`--unsorted-policy use-mtime-as-date`). `unsorted-dir` keeps them under
`_unsorted/`, and `unsorted-parent` keeps them under
`_unsorted/<source folder>/`; both preserve the original filename and never
fabricate a date.

Try the workflow on the synthetic fixtures:

```bash
fotorefile --db /tmp/fotorefile-demo.sqlite scan testdata/media
```

## Global options

| Flag | Meaning |
| --- | --- |
| `--db <path>` | SQLite state database. Default: `~/.fotorefile/db.sqlite`. |
| `--verbose` | Enable debug logging, including parser panic stacks; `archive verify` prints all discrepancies. |
| `--quiet` | Show only errors and the final result. |
| `--no-color` | Disable ANSI color (also disabled by `NO_COLOR` or a non-TTY stream). |
| `--version` | Print version, commit, and build date. |
| `-h`, `--help` | Print help. |

The database path can also be set per archive:

```bash
fotorefile --db /path/to/archive.sqlite scan /Volumes/Photos
```

## State database

Every command uses the shared SQLite database. The default is:

```text
~/.fotorefile/db.sqlite
```

The database is a **cache**, not a backup. Keep it on a **local disk**: a path
on a known network filesystem is refused with a clear error. The inter-process
lock uses `flock` through a `<db>.lock` file; `flock` is unreliable on NFS, SMB,
and cloud-synced folders. On POSIX, the database file is mode `0600` and the
default `~/.fotorefile` directory is created with mode `0700`.

Every command takes an exclusive lock for the whole run, including read-only
commands. If another process holds the lock, the command waits briefly and exits
with a database-in-use error instead of modifying data. The lock is released by
the kernel when the process exits, including a crash.

See [docs/recovery.md](docs/recovery.md) for rescanning, interrupted `apply`,
lock files, and how to restore a database. The migration and backup policy is
described in [Schema versions and migrations](docs/recovery.md#schema-versions-and-migrations).

## Metadata: exiftool recommended

For metadata extraction (primarily capture date), `fotorefile` prefers the
external [`exiftool`](https://exiftool.org/) utility, which covers nearly all
photo and video formats, including HEIC and video containers. Install it with:

```bash
# macOS
brew install exiftool

# Debian/Ubuntu
sudo apt-get install libimage-exiftool-perl
```

If `exiftool` is not in `PATH`, the tool falls back to native metadata parsing.
Format coverage is then limited: JPEG/TIFF EXIF and the `mvhd` box of ISO-BMFF
video are supported, but HEIC EXIF is not. For best results, install `exiftool`.
See [docs/limitations.md](docs/limitations.md#metadata-coverage-without-exiftool).

## Documentation

| Document | Contents |
| --- | --- |
| [docs/limitations.md](docs/limitations.md) | Date semantics, metadata coverage, exFAT, path length, copy metadata, network disks, Windows, scope. |
| [docs/recovery.md](docs/recovery.md) | Database rebuild, rescan, interrupted `apply`, `Ctrl+C`, locks, migration policy and backups, cleanup journal. |
| [docs/manual-testing.md](docs/manual-testing.md) | Release checklist for HFS+, exFAT, network disks, large video, HEIC, interruption, quarantine, dry-run, permissions. |
| [testdata/README.md](testdata/README.md) | Origin, license, and expected dates of the synthetic fixtures. |
| [CHANGELOG.md](CHANGELOG.md) | Release history, including breaking changes. |
| [CONTRIBUTING.md](CONTRIBUTING.md) | Development setup, DCO, checks, and pull request requirements. |
| [SECURITY.md](SECURITY.md) | Private vulnerability reporting and supported versions. |
| [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) | Community standards and enforcement. |
| [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md) | Runtime dependency licenses. |

`openspec/` contains the project specifications and change history. It is
intentionally written in Russian; user-facing documentation and code comments
are in English.

## Tests

Unit tests (default):

```bash
make test
```

End-to-end tests drive the real `fotorefile` binary with
[godog](https://github.com/cucumber/godog) scenarios under `e2e/features/`
(English Gherkin). They assert user-visible behavior such as the scan report,
`plan export` TSV, disk changes, `apply`, and `cleanup`, and run plan-invariant
checks after each scenario that creates a plan.

Locally, preferred isolation is Docker (read-only root FS, no network, tmpfs
only):

```bash
make e2e          # with exiftool + @small-disk
make e2e-native   # without exiftool
```

Native run (also what CI uses):

```bash
make e2e-local
# optional: GODOG_TAGS='~@small-disk && ~@exiftool' make e2e-local
```

Scenarios tagged `@exiftool` need `exiftool` in `PATH`. `@small-disk` needs
`E2E_SMALL_DISK` pointing at a tiny volume (Docker provides `/small`).

E2E coverage focuses on user-visible CLI behavior. Interactive wizard steps,
progress-bar formatting, and filesystem-specific checks still need the manual
checklist at [docs/manual-testing.md](docs/manual-testing.md).

## CI

GitHub Actions:

| Workflow | When | What |
| --- | --- | --- |
| `lint.yml` | push to `master` / PR | golangci-lint `v2.16.0` (including gosec) and `go mod tidy -diff` |
| `test.yml` | push to `master` / PR | `go test -race` on Ubuntu and macOS with a coverage artifact, plus a build of every release target |
| `e2e.yml` | push to `master` / PR | godog e2e on Ubuntu and macOS, with and without exiftool |
| `govulncheck.yml` | PR / weekly / manual | pinned `govulncheck` over the full module graph |
| `codeql.yml` | push to `master` / PR / weekly | CodeQL for Go; skipped while the repository is private |
| `dco.yml` | PR | every commit must carry a matching `Signed-off-by` trailer |
| `release.yml` | GitHub Release published / manual | GoReleaser builds Linux/macOS `amd64`/`arm64`, attaches archives with `LICENSE`, `NOTICE`, `THIRD_PARTY_LICENSES.md`, and `checksums.txt`; build provenance is attested on public repositories |

Dependabot keeps Go modules and Actions up to date.

## Contributing

Contributions are welcome. Every commit must be signed off with
`git commit -s` (DCO, no CLA). Before opening a pull request, run:

```bash
make fix
make lint
make test
make e2e-local
```

See [CONTRIBUTING.md](CONTRIBUTING.md) and [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md).
Report security issues privately through [SECURITY.md](SECURITY.md), not in a
public issue.

## License

`fotorefile` is licensed under the [Apache License 2.0](LICENSE). See
[NOTICE](NOTICE) for the copyright notice and
[THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md) for dependency licenses.

Copyright 2026 Evgeny Samsonov.
