# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [v0.1.0] - 2026-12-08

First public release.

### Breaking changes

- **Capture dates now use naive wall-clock semantics.** EXIF dates and dates parsed
  from filenames keep their recorded components. `mtime` uses the file's local
  components, and video dates use the recorded UTC offset when one exists,
  otherwise the local components of the machine running the scan. Previously
  `mtime` and video dates could be shifted to UTC, moving files near midnight to
  the wrong day or folder.
- **Existing databases must be rescanned.** The schema does not change, but any
  date values and plans produced before this release may use the old semantics.
  Rescan each source and recreate plans that were not applied. See
  [Upgrading from an older database](docs/recovery.md#upgrading-from-an-older-database).
- **Windows is no longer supported or released.** Release archives are built for
  Linux and macOS only. The code may compile on Windows, but it is not tested and
  the atomic no-replace rename used by `move` is only implemented for Linux and
  macOS.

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
- Panic recovery per file during scanning: one broken file no longer aborts the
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

### Changed

- The exiftool integration uses the MIT-licensed `ncruces/go-exiftool` client
  with a 30-second per-file timeout; a hung exiftool process is killed and
  restarted so one broken file cannot stall a scan.
- Copies preserve the source file mode and modification time. Extended
  attributes, ownership, and birth time are not preserved.
- `cleanup` caches the canonical copy hash per run and re-checks size, mtime, and
  inode before reuse. Files are still re-verified immediately before deletion.
- All commands take the database lock for the whole run (v0.1.0 also locks
  read-only commands).
- Release builds no longer include Windows artifacts.

### Fixed

- `mtime` and video capture dates no longer shift by the local UTC offset.
- Scanning no longer stops when a third-party metadata parser panics on a
  damaged file.
- Long original filenames are truncated on a valid UTF-8 boundary instead of
  producing invalid names.
