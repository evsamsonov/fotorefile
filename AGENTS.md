# AGENTS.md

Guidance for AI agents working in this repository. Human-facing policies live in
`CONTRIBUTING.md`; this file covers what an agent must do differently.

## Project

`fotorefile` is a Go CLI that organizes a large photo/video archive. State lives in
a single SQLite database (`~/.fotorefile/db.sqlite`); the media on disk is the
source of truth and the database is a cache. The pipeline is
`scan → plan → apply` with `cleanup` as a separate destructive step.

## Before you change anything

- Read `openspec/specs/` for the capability you touch. Requirements there are the
  contract; code that contradicts a spec is a bug in one of them.
- Check `openspec/changes/` for an approved change covering your work. If none
  exists and the work changes behaviour, the change proposal comes first.

## Build and checks

Use the repository's own commands, documented in `Makefile`:

```bash
make fix    # gofmt + goimports + vet
make lint   # golangci-lint
make test   # unit tests
make e2e    # godog end-to-end scenarios
```

`make lint` needs Docker. Never disable, skip, or weaken a check to get green:
fix the cause instead.

## Commits

- Conventional Commits (`feat:`, `fix:`, `chore:`, `docs:`, `ci:`, `deps:` scopes).
- **Every commit carries `Signed-off-by`** — the `DCO` check is required on
  `master`. Use `git commit -s`. Bots (Dependabot, GitHub Actions) are exempt,
  human and agent commits are not.
- Do not change the Git author or committer identity: it comes from the
  workspace's managed identity.

## Pull requests

- One branch per task, name `agent/<agent>/<task-id>`.
- PR title starts with the issue identifier: `PROX-12 <short summary>`.
- Body states what changed, what was verified (commands and results), and what
  stays open. Link the issue with `Closes <ID>`.
- Squash merge only. **An agent never merges its own PR**: the human owner gives
  explicit approval. Do not use `--admin`, do not bypass required checks.
- Branch is deleted on merge; do not keep stale branches.

## OpenSpec workflow

- A change lives in `openspec/changes/<change-id>/` with `proposal.md`,
  `design.md`, `tasks.md` and spec deltas under `specs/<capability>/spec.md`.
- Validate before pushing: `openspec validate <change-id> --strict`.
  Repo-wide `--strict` currently fails on legacy requirements longer than 500
  characters — that is pre-existing, do not "fix" it as part of an unrelated
  change.
- `MODIFIED` requirements must repeat every scenario the current spec still has;
  the validator refuses a block that silently drops one.
- After the implementation is merged, archive the change with
  `openspec archive <change-id>` in its own `chore(openspec): …` commit.

## Safety rules

- Never overwrite an existing file in the target archive; a conflict is an error,
  not a silent replacement.
- Deletion happens only through an explicit destructive command after
  verification, never as a side effect of copying or moving.
- Do not touch migrations that were already released; add a new one.
- Keep secrets out of the repository. `RELEASE_PLEASE_TOKEN` lives in Actions
  **and** Dependabot secrets; releases created with `GITHUB_TOKEN` do not trigger
  workflows.

## Dependencies

Dependabot groups updates weekly. Security fixes and `semver:patch`/`semver:minor`
updates auto-merge once required checks pass; majors always need a human decision.
Dependency bumps use the `fix` prefix so they produce a patch release through
Release Please.
