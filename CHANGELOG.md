# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.1](https://github.com/evsamsonov/fotorefile/compare/v0.1.0...v0.1.1) (2026-12-13)


### Bug Fixes

* **deps:** bump the go-minor-patch group across 1 directory with 3 updates ([#2](https://github.com/evsamsonov/fotorefile/issues/2)) ([4bb3163](https://github.com/evsamsonov/fotorefile/commit/4bb31633816501bcfaeb3d503eeedb110a4fbf04))

## [Unreleased]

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
