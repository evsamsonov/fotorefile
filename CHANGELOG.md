# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.1](https://github.com/evsamsonov/fotorefile/compare/v0.1.0...v0.1.1) (2026-12-13)


### Bug Fixes

* **deps:** bump the go-minor-patch group across 1 directory with 3 updates ([#2](https://github.com/evsamsonov/fotorefile/issues/2)) ([4bb3163](https://github.com/evsamsonov/fotorefile/commit/4bb31633816501bcfaeb3d503eeedb110a4fbf04))

## [Unreleased]

### Added

- Archive inventory: archives are registered as accounting objects and each
  placed file is recorded in `archive_files` with relative path, size, mtime,
  full hash, capture date, origin, placement time and state. `apply` writes the
  inventory row in the same transaction as the operation journal.
- `plan --archive <path>`: archive destination with inventory-backed
  deduplication; the archive directory is no longer scanned as a reference
  source. The plan summary reports files already in the archive and copies
  confirmed by the disk check.
- Two-way check before skipping an incoming file: the archive copy must exist
  and match size/mtime or be re-hashed; missing and changed rows never count as
  already present. An occupied archive path is resolved in `plan` by assigning
  the incoming file the next free `_01`, `_02`, … suffix; existing archive files
  are never moved, renamed or overwritten, and `apply` reports a safe
  `destination already exists` error if a file appears at the planned path
  between `plan` and `apply`.
- `archive list` and `archive verify <path>` commands with the `cli-output`
  contract: result on `stdout`, progress/warnings/details on `stderr`, aligned
  table on a TTY and tab-separated rows in a pipe, risk-first issue ordering,
  10-entry default detail limit with `--verbose`, `--quiet`, `--no-color`, and
  stable exit codes (`0` success including verify discrepancies, `1` runtime
  error, `2` usage error). A shared `internal/ui` package formats sizes,
  durations, pluralization, visible-width alignment, color and progress.
- Schema migration `0004`: `archives` and `archive_files` tables with indexes on
  `(archive_id, hash)` and `(archive_id, status)`; inventory is seeded from
  journaled `copy`/`move` operations of saved plans as `unverified` rows, with
  the latest journal entry winning for duplicate paths. Deleted-plan journal
  entries are not guessed and trigger an `archive verify` warning on registration.
- `cleanup` now requires a confirmed `present` archive inventory row (rechecked
  against disk) before deleting a duplicate, and reports the inventory state when
  skipping a candidate.

### Changed

- `plan` and `apply` behavior with archive inventory replaces `--archive-source`
  reference scans; `plan --target` remains accepted for compatibility and uses
  the same archive target semantics.
- `internal/plan` accepts an inventory-confirmed hash set and exposes the count
  of files confirmed by the disk check in plan summaries and dry-run reports.

### Fixed

- `apply` now reads and verifies the actual hash and metadata of the placed
  file (including same-filesystem moves) before writing a `present` inventory
  row, and fails the operation instead of committing incomplete metadata.
- Legacy `conflict` inventory rows from development databases no longer
  participate in deduplication and are repaired by `archive verify`.
- Migration seeding processes journal entries in global `journal.id` order and
  lets a later row with a `NULL` hash replace an earlier hash.
- Archive root canonicalization resolves symlinks in the longest existing path
  prefix; cleanup only treats `ErrArchiveNotFound` as an untracked archive.
- Rejected `--archive-source` is validated before the database is opened or
  migrated; exit codes no longer depend on error text; `archive verify` color
  is gated by TTY of `stderr`, its `Next` hint goes to `stderr`, and terminal
  `Still ...` clears the live progress line first.
- `plan --target` help and README now describe it as a compatibility alias
  using the same archive inventory semantics as `--archive`.

### Removed

- Automatic moving of changed archive copies aside and the `conflict` inventory
  status produced by `apply`; occupied paths now receive a suffix during
  planning instead.
- `plan --archive-source` flag; it now fails with exit code `2` and a hint to
  use `--archive <path>`.

## [v0.1.0] - 2026-12-13

First release.

### Added

- `plan list` to list saved plans with id, creation time, mode, target, status,
  and operation count.
- `plan rm <id>` to delete a saved plan and its operations after confirmation
  (`--yes` for scripts). Files on disk are not touched and journal records are
  kept.
- `cleanup --dry-run` to print the cleanup report without a confirmation prompt
  and without deleting anything. It works without a TTY and exits successfully
  whether or not candidates exist.
- Global `--verbose` for debug logging, including parser panic stacks.
- `--version` with version, commit, and build date injected at release time.
- Exclusive database locking through a `<db>.lock` file, so two processes cannot
  modify the same database at once.
- Schema compatibility checks: a database created by a newer binary is refused
  instead of being modified.
- Automatic backups before pending schema migrations:
  `<db>.bak-v<version>-<timestamp>`.
- Database file permissions `0600` and database directory permissions `0700`
  (POSIX).
- Graceful `Ctrl+C` handling during `scan` and `apply`.
- Panic recovery per file during scanning: one broken file does not abort the
  whole scan.
- UTF-8-aware byte-budget truncation for `{orig}` in filename templates.
- Project licensing and community files: Apache-2.0 `LICENSE`, `NOTICE`,
  `THIRD_PARTY_LICENSES.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`,
  `SECURITY.md`, issue and pull request templates, and this changelog.
- User documentation: known limitations, recovery and migration policy, manual
  testing checklist, test fixture description, and a VHS demo script.
- CI and release checks: Dependabot, CodeQL, `govulncheck`, a DCO check, and
  release archives that include `LICENSE`, `NOTICE`, `THIRD_PARTY_LICENSES.md`,
  and checksums.
- `{parent}` token in folder-layout and filename templates: the file's immediate
  source folder, or the source root's name for files at the root.
- `--unsorted-policy unsorted-parent` keeps files with an unreliable (mtime-only)
  date under `_unsorted/<source folder>/` without inventing a capture date.

### Changed

- The exiftool integration uses the MIT-licensed `ncruces/go-exiftool` client
  with a 30-second per-file timeout; a hung exiftool process is killed and
  restarted so one broken file cannot stall a scan.
- Copies preserve the source file mode and modification time. Extended
  attributes, ownership, and birth time are not preserved.
- `cleanup` caches the canonical copy hash per run and re-checks size, mtime, and
  inode before reuse. Files are still re-verified immediately before deletion.
- All commands take the database lock for the whole run, including read-only
  commands.
