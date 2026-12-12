# Manual testing checklist

Run this checklist against a release candidate, not a development snapshot.
Use synthetic or backed-up media only. Several tests are destructive by design
(`move`, `cleanup`), so use a disposable target and a copy of the database.

Record the OS version, filesystem, `fotorefile --version`, and the exact command
output for each item. File a bug if an expected result does not match.

## Preparation

```bash
make build
./bin/fotorefile --version
./bin/fotorefile --help
./bin/fotorefile plan --help
./bin/fotorefile plan list --help
./bin/fotorefile cleanup --help
```

Expected: `--version` prints a version, commit, and build date; help lists
`scan`, `plan`, `apply`, `cleanup`, and `sources`; `plan` lists `list`, `rm`,
`show`, and `export`; `cleanup` lists `--dry-run` and `--yes`; the global flags
include `--db`, `--verbose`, and `--version`.

Use a dedicated database for the whole checklist:

```bash
export FOTO_DB=/tmp/fotorefile-manual.sqlite
export FOTO_BIN="$PWD/bin/fotorefile"
```

## 1. HFS+ volume: copy and move

Create or attach a disposable HFS+ volume. On macOS, a disk image is enough:

```bash
hdiutil create -size 8g -fs HFS+ -volname FotoHFS /tmp/foto-hfs.dmg
hdiutil attach /tmp/foto-hfs.dmg
```

Create a small source tree with the fixtures and a duplicate:

```bash
mkdir -p /tmp/foto-src /Volumes/FotoHFS/archive
cp testdata/media/with_exif.jpg /tmp/foto-src/IMG_0001.jpg
cp testdata/media/with_exif.jpg /tmp/foto-src/IMG_0001-copy.jpg
cp testdata/media/with_createdate.mp4 /tmp/foto-src/clip.mp4
```

Run:

```bash
"$FOTO_BIN" --db "$FOTO_DB" scan /tmp/foto-src
"$FOTO_BIN" --db "$FOTO_DB" plan \
  --source /tmp/foto-src \
  --target /Volumes/FotoHFS/archive \
  --mode move \
  --layout year-month-day \
  --name datetime-orig \
  --dup-policy keep-in-place \
  --unsorted-policy unsorted-dir \
  --yes
"$FOTO_BIN" --db "$FOTO_DB" plan list
"$FOTO_BIN" --db "$FOTO_DB" apply
```

Expected:

- the plan is created and listed with its id, mode, target, status, and op count;
- `apply` moves the canonical files into `2019/2019-04/2019-04-12/`;
- the duplicate remains in the source under `keep-in-place`;
- hashes in the report match, no destination is overwritten;
- source mode and mtime are preserved on moved/copied files;
- the journal records each operation;
- `apply` on an already completed plan (for example `apply <id>`) does not
  duplicate or overwrite files.

Repeat with `--mode copy` into a different target. Expected: source tree is
unchanged, target gets verified copies, duplicates are not copied.

## 2. exFAT USB stick: exclusive rename

Use a spare USB stick; this erases it. On macOS:

```bash
diskutil list
diskutil eraseDisk ExFAT FOTOTEST MBR /dev/diskN   # replace diskN
```

`eraseDisk` wipes the whole stick and writes a partition table; `MBR` keeps it
readable on cameras and Windows. Confirm the disk is the external one with
`diskutil info /dev/diskN` before erasing.

Scan a small source and plan a `move` into the exFAT volume. Run `apply`.

Expected, in order of preference:

- the move succeeds and no existing destination is overwritten; record the
  filesystem and OS; or
- the operation fails with a clear rename/`EINVAL`/`ENOTSUP` error;
- in both cases the source of a failed operation is still present and readable;
- a pre-existing destination with different content is never overwritten;
- `apply` reports the failed operation, continues with the others, and exits
  non-zero.

There is no code fallback for exFAT in v0.1.0. If it fails, record the exact
error and try `--mode copy` only to determine whether the final rename also
fails. Do not claim exFAT support based on a single success; repeat with a
destination path that already exists.

## 3. Network disk: database and target

Mount an SMB or NFS share and try the database on it:

```bash
"$FOTO_BIN" --db /Volumes/NetworkShare/foto.sqlite scan /tmp/foto-src
```

Then try two processes at once (for example two `scan` runs, or `scan` during
`apply`).

Expected:

- the database on a network share is **not supported** and is refused before
  SQLite is opened, for example:

  ```text
  database path "/Volumes/NetworkShare/foto.sqlite" is on a network filesystem (smbfs); the database must be on a local disk
  ```
- no silent corruption or partial write is acceptable;
- the documented guidance is to keep the database on a local disk.

A network **target** for media is allowed, but test a copy into it and record
whether rename, permissions, and mtime behave as expected. If the network
filesystem cannot do an exclusive rename, the operation must fail without
deleting the source.

## 4. Video larger than 4 GB

Use a real video larger than 4 GB, or generate one with `ffmpeg` if available:

```bash
ffmpeg -f lavfi -i testsrc2=size=1920x1080:rate=30 -t 7200 \
  -c:v libx264 -preset ultrafast -crf 35 /tmp/foto-src/large.mp4
ls -lh /tmp/foto-src/large.mp4
```

Increase the duration or lower the CRF if the file is still under 4 GB.

Scan and copy it to a target with enough free space:

```bash
"$FOTO_BIN" --db "$FOTO_DB" scan /tmp/foto-src
"$FOTO_BIN" --db "$FOTO_DB" plan \
  --source /tmp/foto-src \
  --target /Volumes/FotoHFS/archive \
  --mode copy \
  --layout year-month-day \
  --name datetime-orig \
  --dup-policy keep-in-place \
  --unsorted-policy unsorted-dir \
  --yes
"$FOTO_BIN" --db "$FOTO_DB" apply
```

Expected:

- scan records the full size, not a 32-bit-truncated value;
- copy completes and the hash matches;
- the target file has the same byte size as the source and plays correctly;
- free-space reporting is plausible;
- on a filesystem with a 4 GB limit, the operation fails cleanly, the source
  remains, and no partial file is left in place.

## 5. HEIC without exiftool

Hide `exiftool` from `PATH` (use a restricted `PATH`, or rename it temporarily
in a test environment; do not uninstall a system tool you need):

```bash
mkdir -p /tmp/foto-heic-src
cp testdata/media/with_exif.heic /tmp/foto-heic-src/IMG_0001.heic
env PATH=/usr/bin:/bin "$FOTO_BIN" --db /tmp/foto-heic.sqlite scan /tmp/foto-heic-src
```

Verify that `exiftool` is really hidden from the restricted `PATH` with
`PATH=/usr/bin:/bin command -v exiftool`; if it is installed in `/usr/bin`, use
a temporary `PATH` directory instead.

Expected:

- a warning that metadata coverage is reduced;
- the native provider does not read HEIC EXIF;
- the HEIC file falls back to a filename date or `mtime`, and is marked
  unreliable if the date came only from `mtime`;
- with `exiftool` in `PATH`, scanning the same file into a fresh database picks
  up `2019-04-12 14:30:59` from EXIF. A plain incremental rescan may skip the
  unchanged file, so use a separate database for this comparison.

## 6. `Ctrl+C` during scan and apply

Use a large source tree (thousands of files or a few large videos).

Scan:

```bash
"$FOTO_BIN" --db /tmp/foto-interrupt.sqlite scan /Volumes/BigSource
# press Ctrl+C after a few seconds
```

Expected: the process stops promptly, the database remains readable, already
processed files stay recorded. Rerun the same command and confirm it resumes
instead of starting over.

Apply:

```bash
mkdir -p /tmp/foto-target
"$FOTO_BIN" --db /tmp/foto-interrupt.sqlite plan \
  --source /Volumes/BigSource \
  --target /tmp/foto-target \
  --mode copy \
  --layout year-month-day \
  --name datetime-orig \
  --dup-policy keep-in-place \
  --unsorted-policy unsorted-dir \
  --yes
"$FOTO_BIN" --db /tmp/foto-interrupt.sqlite apply
# press Ctrl+C during the run
"$FOTO_BIN" --db /tmp/foto-interrupt.sqlite plan list
"$FOTO_BIN" --db /tmp/foto-interrupt.sqlite apply
```

Expected:

- after the interruption the plan is still pending;
- completed operations are not repeated;
- rerunning `apply` finishes the remaining operations;
- no source is lost, no destination is overwritten, and the final journal is
  complete;
- leftover `.fotorefile-tmp-*` files, if any, are not treated as finished files.

## 7. macOS quarantine

Download a release archive, verify its checksum, extract it, and inspect the
quarantine attribute (replace the example path with the downloaded file):

```bash
ARCHIVE=/path/to/downloaded-fotorefile-archive.tar.gz
shasum -a 256 "$ARCHIVE"
tar -xzf "$ARCHIVE"
xattr -l ./fotorefile
./fotorefile --version
```

Expected:

- if Gatekeeper blocks the unsigned binary, macOS shows a quarantine warning;
- after `xattr -d com.apple.quarantine ./fotorefile`, `--version` runs;
- the checksum matches the published checksum;
- no notarization is claimed for v0.1.0.

## 8. `cleanup --dry-run`

Build a case with a confirmed duplicate: scan a source with two identical files,
plan `copy`, apply, then run:

```bash
"$FOTO_BIN" --db "$FOTO_DB" cleanup --dry-run
```

Expected:

- the same candidate report as a normal cleanup run;
- no confirmation prompt;
- no file is deleted and no journal entry is written;
- exit code `0` whether or not candidates exist;
- with no candidates, a "nothing to delete" message and exit code `0`;
- works without a TTY, for example `... cleanup --dry-run | cat`;
- after a real `"$FOTO_BIN" --db "$FOTO_DB" cleanup --yes`, the candidate is gone
  and the journal has the deletion.

Also test `cleanup --dry-run` while another process is applying a plan. The
database lock must prevent concurrent modification; the dry-run should either
wait briefly and fail with a clear "database in use" error, or run only if it
can take the lock. It must never delete anything.

## 9. Database file permissions

On macOS:

```bash
stat -f '%Sp %Lp %N' ~/.fotorefile ~/.fotorefile/db.sqlite
```

On Linux:

```bash
stat -c '%A %a %n' ~/.fotorefile ~/.fotorefile/db.sqlite
```

Expected:

- directory mode `700` (`drwx------`) when the directory was created by
  `fotorefile` v0.1.0;
- database file mode `600` (`-rw-------`);
- the `.lock` file may exist; it is not a database copy;
- after a manual restore, `chmod 700` the directory and `chmod 600` the file.

## 10. Plan management and version (smoke test)

```bash
"$FOTO_BIN" --db "$FOTO_DB" plan list
"$FOTO_BIN" --db "$FOTO_DB" plan rm 1 --yes
"$FOTO_BIN" --db "$FOTO_DB" plan list
"$FOTO_BIN" --db "$FOTO_DB" plan rm 999999
"$FOTO_BIN" --version
"$FOTO_BIN" --verbose --db "$FOTO_DB" plan list
```

Expected:

- `plan list` shows id, created, mode, target, status, and ops;
- `plan rm 1 --yes` removes the plan and its operations, leaves files on disk
  untouched, and keeps journal rows (their plan id becomes null);
- removing a nonexistent id fails with a clear error and changes nothing;
- `--version` prints version, commit, and date;
- `--verbose` adds debug logs without changing the result.

## v0.1.0 verification log

Recorded before the first public tag (macOS, arm64; 2026-12-08 and 2026-12-12):

| Check | Environment | Result |
| --- | --- | --- |
| `apply` copy onto HFS+ | 64 MiB HFS+ disk image | Pass: both files copied and hashed |
| `apply` copy onto exFAT | 64 MiB exFAT disk image | Expected refusal: `destination filesystem does not support exclusive (no-replace) rename (e.g. exFAT/FAT)`; no destination file published, source unchanged |
| `apply` move and copy onto physical exFAT | macOS 27.2, arm64, 8.1 GB ExFAT USB stick, dev build `c349792` | Expected refusal for both modes: `... operation not supported`; sources unchanged, no `.fotorefile-tmp-*` left; a pre-existing destination with different content was not overwritten; macOS adds its own `._*` sidecar files on exFAT |
| HEIC metadata without exiftool | macOS 27.2, arm64 | Expected fallback: warning about reduced coverage, the HEIC date comes from `mtime` and is marked unreliable, destination under `_unsorted/`; with exiftool the same file lands in `2019/2019-04/2019-04-12/2019-04-12_143059_IMG_0001.heic` |
| Video larger than 4 GiB | 9.50 GiB 1080p30 H.264 on APFS | Pass: scan stored the full 64-bit size, copy succeeded, SHA-256 matched, `ffprobe` reports 7200 s, mode and mtime preserved, no temporary files |
| Database and media target on an SMB share | macOS 27.2, arm64, Samba in Docker, `smbfs` mount | Pass (safe failure): a database on the share is rejected with exit 1 and no partial writes; a media target fails with `destination filesystem does not support exclusive (no-replace) rename`, sources and a pre-existing destination stay unchanged |
| `@small-disk` apply out-of-space | 1 MiB FAT32 disk image, `E2E_SMALL_DISK` | Pass: plan succeeds, apply reports `no space left on device`, source unchanged |
| `cleanup --dry-run` without a TTY | Piped stdout | Pass: report printed, nothing deleted, exit 0 |
| Interrupted `apply` resume | Unit test with cancelled context | Pass: plan stays `pending`, rescan/apply resumes |
| Database permissions | New database in a new directory | Pass: database `0600`, directory `0700` |

Not executed in this environment: NFS (SMB was verified above) and the
small-filesystem failure case for a video larger than 4 GB (no FAT32/exFAT
volume with a 4 GB limit was available). Run those on the release machine if
they matter for the release notes.
