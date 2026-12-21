# Known limitations

This page describes the deliberate limits of `fotorefile` v0.1.0. Some are
trade-offs, some are not implemented yet, and some depend on the filesystem.
Read this before pointing the tool at an archive you cannot restore from a
backup.

## Dates are naive wall-clock values

`fotorefile` treats the capture date as the reading of the camera clock, without
a time zone:

- EXIF `DateTimeOriginal` and dates parsed from filenames keep their recorded
  date and time components exactly.
- `mtime` is interpreted using the local components of the scanning machine.
- A video date with a recorded UTC offset uses that offset's local components.
- A video date without an offset uses the local components of the scanning
  machine.
- The database stores the value with a `Z` suffix only as a container for
  ordering; it is not a UTC instant. Do not convert it to another zone.
- Plausibility checks compare against the local wall clock.

Reports, folder names, and filenames all show the same wall-clock components.
`fotorefile` never rewrites EXIF or edits media content in place: a copy leaves
the source bytes unchanged, and a move relocates the source only after verified
placement.

### Video without an offset

Many containers store a creation time without a time zone, or with an offset
that the extractor cannot recover. In that case the local time zone of the
machine running `scan` is used. If the machine is in a different zone from the
place where the video was recorded, the date can be off by hours and, near
midnight, by a day. Re-scan on a machine in the expected zone if this matters, or
correct the plan manually.

EXIF dates and filename dates do not have this problem because they are already
naive.

## Metadata coverage without exiftool

`fotorefile` is most accurate with [`exiftool`](https://exiftool.org/) in
`PATH`. Without it, the native fallback is intentionally narrower:

- JPEG/TIFF EXIF `DateTimeOriginal` is read natively.
- ISO-BMFF video (`mp4`, `mov`, and similar) is read through the `mvhd` box.
- HEIC/HEIF EXIF is **not** parsed by the native provider: its metadata lives in
  the ISO-BMFF `meta` box. Without `exiftool`, a HEIC file falls back to a
  filename date or `mtime`, and is likely to be treated as an unreliable date.
- Some containers, codecs, and vendor-specific tags are not covered natively.
- A missing `exiftool` produces a warning about reduced format coverage.

Scanning with `exiftool` is recommended for mixed photo/video archives,
especially HEIC, and for anything where the filename does not contain a date.

## Filesystem support and exclusive rename

`move` within one filesystem and the final placement of a copied file both rely
on an atomic rename that refuses to overwrite an existing destination:

- Linux uses `renameat2(..., RENAME_NOREPLACE)`.
- macOS uses `renamex_np(..., RENAME_EXCL)`.
- Other platforms use a best-effort check followed by `os.Rename`, which has a
  time-of-check/time-of-use window and is not a supported release target.

There is **no code fallback** for a filesystem that does not implement the
exclusive rename. exFAT is the known open question:

- exFAT has not been validated in v0.1.0.
- If the filesystem returns `EINVAL`/`ENOTSUP` (or the platform equivalent),
  the operation fails with a rename error instead of overwriting anything.
- The source file is not deleted when the operation fails.
- `copy` can fail at the same final rename step, so "use copy instead" is not a
  guaranteed workaround on exFAT.
- Verify exFAT behavior manually with the checklist in
  [manual-testing.md](manual-testing.md). Prefer APFS or HFS+ for the target
  archive until then.

Network filesystems are also not supported for the database; see below.

## Path and component length

Filesystem limits vary. A common limit is 255 bytes per path component on APFS
and ext4 (HFS+ and exFAT count UTF-16 code units instead), and 4096 bytes for a
full path on Linux. macOS `PATH_MAX` is 1024 bytes. Other filesystems have their
own limits.

The `{orig}` token is sanitized and truncated to at most **200 UTF-8 bytes**,
cut on a valid UTF-8 boundary. Truncation is by bytes, not characters: a name in
Cyrillic or CJK reaches the 200-byte budget with fewer visible characters than
an ASCII name, and an emoji may use 4 bytes. The cut never splits a UTF-8
sequence.

Date and name tokens add bytes around `{orig}`. In the default filename template
`{yyyy}-{mm}-{dd}_{hhmmss}_{orig}`, the date and time portion adds 18 bytes, and
the extension is appended after the rendered basename. A custom template with
long literals can therefore exceed the 255-byte component limit even though
`{orig}` fits. Similarly, a deep target directory or a long `{orig}` in a folder
component can exceed the full-path limit.

When a path is too long, the operation fails and is reported; the source is left
in place. There is no automatic shortening of templates or parent paths beyond
the `{orig}` budget.

Unicode normalization is another filesystem concern: APFS and HFS+ may treat
different byte sequences as the same name. Plan collision handling compares
targets case-insensitively, but it cannot make every filesystem's normalization
rules identical. Check the plan report if your archive contains names that
differ only by Unicode normalization.

## Copy metadata is partial

A verified copy preserves:

- file contents,
- the source modification time,
- the source mode (permission bits) in v0.1.0.

A copy does **not** preserve:

- extended attributes (`xattr`), including macOS resource forks and quarantine
  attributes,
- ACLs,
- ownership and group,
- birth time / creation time,
- hard links or other inode relationships.

If you rely on Finder tags, color labels, ACLs, or resource forks, copy the
archive with a tool that preserves them, or reapply them afterwards. The
verification hash covers content only.

## The database must be on a local disk

The state database uses `flock` through a `<db>.lock` file for inter-process
exclusion. `flock` is unreliable or unsupported on NFS, SMB, and some other
network filesystems, even when the filesystem claims POSIX compatibility.

- Keep the database on a local disk. If the database path is on a known
  network filesystem, the tool refuses to start with a clear error instead of
  opening SQLite or taking the lock.
- Do not put it in a cloud-synced folder (iCloud Drive, Dropbox, etc.).
- On POSIX, the database file is set to mode `0600` and the default
  `~/.fotorefile` directory is created with mode `0700`.
- The source and target media may be on external or network disks; only the
  database must be local.

A lock failure is reported as a database-in-use error rather than risking two
writers. See [recovery.md](recovery.md) for lock behavior.

## Archive inventory is a cache

The archive inventory lives in the SQLite database and is a cache of what is on
disk, not an authority of its own. It is updated by `apply` and verified against
the filesystem before a file is skipped as already present. If files are copied,
deleted, renamed or changed inside an archive by hand, run
`fotorefile archive verify <archive-path>` before the next top-up plan; `verify`
adds missing rows, marks deleted files `missing`, and records changed files as
`changed`. `verify` and `apply` never move, rename, delete or overwrite
existing archive files: if a top-up plan lands on a path already occupied in the
archive (including by a `changed` copy), `plan` gives the incoming file the next
free `_01`, `_02`, … suffix and leaves the existing file untouched. If an
unrelated file appears at a planned destination between `plan` and `apply`, that
operation fails with `destination already exists`, both files stay intact, and
the remaining operations continue. `verify` never reports missing files as
zero-exit errors — discrepancies are exit code `0` with details on `stderr`.

If the database is lost, the archive inventory is lost with it; register it
again with `archive verify <archive-path>` instead of retyping years of
metadata. Inventory uniqueness is exact per relative path: paths that differ
only by letter case are stored separately, and `archive verify` reports them as
a conflict on case-sensitive filesystems. Deduplication is scoped to one
archive; there is no cross-archive deduplication, and `--archive-source` has
been removed (use `--archive <path>`).

## Windows is not supported

Release archives are built for Linux and macOS only. Windows code may compile,
but it is not tested, the exclusive-rename path is only implemented for Linux
and macOS, and no Windows binary is published. Do not use it on Windows.

## Scope limits

The following are intentional non-goals for v0.1.0:

- No GUI; the CLI and interactive prompts are the only interface.
- No JSON output or machine-readable protocol.
- No undo command. `apply` can resume, but files removed by `cleanup` or by a
  successful `move` can only be restored from your own backup; the journal
  records what happened but does not restore content. See [recovery.md](recovery.md).
- No xattr/owner/birth-time preservation during copy.
- No code fallback for exFAT or other filesystems without an exclusive rename.
- No support for Windows.
- No benchmark thresholds.
- No trademark registration or CLA.

`cleanup` is the only command whose purpose is deleting user files. It only
deletes candidates that were skipped by `apply` because identical content
already exists in the archive, and only after re-reading and re-hashing both
files. `plan` never deletes anything; `apply` removes a source only as part of a
successful `move` after verified placement.

## macOS unsigned binaries

macOS release binaries are not signed or notarized in v0.1.0. Gatekeeper may
quarantine a downloaded archive or binary. Remove the quarantine attribute after
verifying the release checksum:

```bash
xattr -d com.apple.quarantine ./fotorefile
```

See the README for the full installation note. Notarization is planned for a
later release.
