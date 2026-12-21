# Recovery and database lifecycle

The SQLite state database is a **rebuildable cache**, not the source of truth
for your media. The files on disk are what matter; the journal is an audit trail
stored in the database. If the database is lost, corrupted, or outdated, you can
usually create a new one and rescan; you will lose saved plans, source
bookkeeping, and the cleanup audit history, but not the media itself.

This page covers the recovery paths and the migration policy for v0.1.x.

## What the database contains

The default database is `~/.fotorefile/db.sqlite`, overridden by `--db`:

- registered sources,
- file metadata and hashes,
- registered archives and their inventory,
- saved plans and their operations,
- the journal of applied operations and deletions.

The database is locked with a sidecar `<db>.lock` file. A path on a known
network filesystem is refused before the database is opened. On POSIX the
database file is kept at mode `0600`; the default `~/.fotorefile` directory is
created at mode `0700`. Backups contain the same paths and metadata, so treat
them as private too.

The database must be on a local disk. `flock` is unreliable on NFS, SMB, and
cloud-synced folders; see [limitations.md](limitations.md#the-database-must-be-on-a-local-disk).

## Rebuilding from scratch

If the database is corrupt, was created by an incompatible version, or you want
a guaranteed full metadata recompute:

1. Stop every running `fotorefile` process.
2. Move the old database aside instead of deleting it:

   ```bash
   mv ~/.fotorefile/db.sqlite ~/.fotorefile/db.sqlite.old
   ```

   If present, also move `db.sqlite-wal`, `db.sqlite-shm`, and `db.sqlite.lock`
   aside. They belong to the old database.

3. Scan the sources again:

   ```bash
   fotorefile scan /Volumes/Photos
   fotorefile plan ...
   ```

   Use the same `--db` path if you used a custom location. After rebuilding a
   database for existing archives, run `fotorefile archive verify <archive-path>`
   for each archive so the inventory matches the files on disk before the next
   top-up plan.

A fresh database has no plans and no deletion journal. Keep the old file until
you are sure you no longer need that history. Never copy a database while a
`fotorefile` process is using it.

## Interrupted `apply`

`apply` is designed to resume. The plan stays pending, and completed operations
are recorded in the database.

To resume:

```bash
fotorefile apply          # latest plan with pending work
fotorefile apply 42       # a specific plan
```

What happens on resume:

- Operations already recorded as done are skipped.
- A destination that already has the expected hash is treated as already
  completed.
- A destination with different content or a directory is never overwritten or
  moved; that operation is reported as `destination already exists` and an
  error, while the source and the existing file stay intact.
- Existing archive files are never moved or renamed. If a path is already
  occupied when planning, `plan` assigns the incoming file a free `_01`, `_02`,
  … suffix instead of reusing the path.
- An interrupted same-filesystem `move` is recognized when the source is gone
  and the destination has the expected hash.
- Incomplete temporary copies use the `.fotorefile-tmp-*` prefix in the target
  directory. A new run does not treat them as finished files. After confirming
  no `apply` is running, you can delete leftover temporary files manually.

Do not edit operation rows in the database to "fix" a plan. Re-run `apply`; if
an operation keeps failing, check free space, permissions, whether the source
still exists, and whether an unrelated file occupies the destination. A file
that appeared between `plan` and `apply` can be removed manually before
re-running `apply <id>`, or you can run `archive verify <archive-path>` and
build a new plan. Use `plan show <id>` and `--verbose` for details.

An interruption does not roll back operations that already completed. In
`move` mode some sources may already be gone; the journal records where they
went.

## `Ctrl+C`

`fotorefile` handles `SIGINT` and `SIGTERM` through a cancellation context:

- `scan` stops between work batches. Files already committed to the database
  stay; a rerun continues incrementally.
- `apply` stops between operations and leaves the plan pending. Rerun to resume.
- `cleanup` may have deleted some candidates before the interruption. Each
  successful deletion is journaled; a rerun builds a new report from what is
  still on disk.

Cancellation is cooperative. A large file copy or hash in progress may take a
moment to stop. Do not kill the process with `SIGKILL` unless it is unresponsive;
prefer a second `Ctrl+C` only after giving the first one time to finish the
current operation.

## Lock file and stale processes

Every command takes an exclusive lock on `<db>.lock` before opening SQLite,
including read-only commands. If another process holds it, the command waits a
short time (about two seconds) and then fails with a clear "database is in use"
error instead of modifying data.

- The lock is released when the process exits, including a crash. The kernel
  releases `flock`; a leftover `.lock` file does not by itself mean the database
  is locked.
- The `.lock` file may remain on disk after a normal exit. Leave it in place.
- If a command reports that the database is in use, check for another
  `fotorefile` process (for example `pgrep -fl fotorefile`). Wait for it to
  finish or stop it gracefully.
- Do not delete the `.lock` file while any process may still be using the
  database. Deleting the file does not release a lock held by a live process and
  can defeat the protection.
- On NFS/SMB, `flock` may not work at all. Move the database to a local disk
  rather than relying on the lock over the network.

## Schema versions and migrations

The schema version is stored in SQLite's `PRAGMA user_version`. The binary knows
the latest embedded migration.

### Policy

- Migrations are **forward only**. There is no down-migration.
- Released migrations are never edited. Every schema change is a new migration
  file.
- A database newer than the binary is **refused**: the command reports both
  versions and does not modify the file. This prevents an older binary from
  damaging a newer schema.
- Before applying pending migrations, the tool writes a backup next to the
  database:

  ```text
  <db>.bak-v<current-version>-<timestamp>
  ```

  For example: `db.sqlite.bak-v3-20261208T143059Z`.

- Each migration and its `user_version` bump run in one transaction. If a
  migration or the backup fails, the database stays at its original version and
  is not left half-migrated.
- Backups are **not rotated** in v0.1. One backup is created per migration run;
  delete old backups manually after verifying the new version works.

Every schema change after the first release follows this migration policy.
Databases created by a newer binary are refused, so a downgrade needs the
matching backup.

### Restoring a backup

If a migration fails or the new binary does not work, restore the pre-migration
backup:

1. Stop every `fotorefile` process.
2. Move the current database aside; do not overwrite the only copy:

   ```bash
   mv ~/.fotorefile/db.sqlite ~/.fotorefile/db.sqlite.failed
   ```

3. Copy the backup into place:

   ```bash
   cp ~/.fotorefile/db.sqlite.bak-v3-20261208T143059Z ~/.fotorefile/db.sqlite
   chmod 600 ~/.fotorefile/db.sqlite
   ```

4. Remove stale `db.sqlite-wal` and `db.sqlite-shm` files if they exist; they
   belong to the failed database, not the restored one:

   ```bash
   rm -f ~/.fotorefile/db.sqlite-wal ~/.fotorefile/db.sqlite-shm
   ```

5. Start the previous binary and verify that `scan` or `plan list` opens the
   database.

The lock file can stay. If you downgrade the binary after a schema migration,
restore the matching `.bak`; do not open a newer schema with an older binary.

## Cleanup journal

`cleanup` is the only command whose purpose is deleting user files, and every
successful deletion is written to the journal with the source path, time, hash,
and the canonical copy path. The journal is your audit trail for what was
removed and why. `apply` also removes a source when a `move` succeeds; that
removal is journaled as an operation.

- `cleanup --dry-run` reads and reports but does not delete or journal.
- If `cleanup` is interrupted, deletions that already happened are journaled.
  Rerun it; the new report only contains candidates still present.
- Deleting a plan with `plan rm <id>` removes the plan and its operations but
  keeps completed-operation journal rows. Their `plan_id` becomes `NULL`.
- Removing a source from the database does not touch files on disk.
- The journal lives only in the database. If you rebuild the database from
  scratch, the deletion history is lost. Back up the database before a large
  cleanup if you need that record.

Before any large destructive run, copy the database file while no process is
using it, and keep the copy on a local disk.

## Permissions

On POSIX:

- the database file is created and maintained at `0600`;
- the default `~/.fotorefile` directory is created at `0700`.

If you move or restore a database manually, reapply `chmod 600` to the file and
`chmod 700` to its directory. Do not loosen permissions to work around a lock or
ownership error; fix the ownership instead.
