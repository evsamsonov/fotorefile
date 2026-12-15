# AGENTS

Instructions for AI coding agents working in this repository.

## Repository facts

- `fotorefile` is a Go CLI for organizing large photo and video archives.
- All process state lives in a single SQLite database; the media on disk is the
  source of truth.
- Layout: `cmd/fotorefile` (thin main), `internal/*` (business logic), `e2e`,
  `testdata`, `docs`, `openspec/specs` (behavior specs).
- Default branch: `master`.
- Development setup and contribution rules: `CONTRIBUTING.md`, `README.md`.

## Commands

| Task | Command | Notes |
|---|---|---|
| Modernize | `make fix` | runs `go fix ./...` |
| Lint and format | `make lint` | Docker; golangci-lint from `.golangci-lint-version` (v2.16.0) with `--fix`; formats with gofmt/goimports/gofumpt |
| Lint locally | `golangci-lint run --fix --timeout=5m` | use when Docker is unavailable; same pinned version |
| Unit tests | `make test` | `go test ./...`, excludes e2e |
| Build | `make build` | binary in `bin/` |
| E2E | `make e2e` | Docker + exiftool; optional, only when asked |
| E2E native | `make e2e-local` | no Docker; optional |

Run `make fix`, `make lint`, and `make test` before reporting done. Never
disable, skip, or weaken tests to get green.

`make lint` runs with `--fix`. CI runs the same linter without `--fix`, so any
autofix must be committed: after linting, review `git diff` and commit the
changes. Report done only when a repeated run is clean.

## Docker

`make lint`, `make e2e`, and `make e2e-native` run inside Docker. Docker Desktop
must be running; the first lint run pulls the linter image.

If `docker info` does not answer, or a Docker command does not start within a
minute, stop waiting and run the pinned linter locally instead. If the local
binary version differs from `.golangci-lint-version`, stop and report it; do not
install an unpinned version. `make e2e` is never part of the default checks.

## Git and pull requests

- Work on a branch and open a pull request; never push to `master` and never merge.
- Commit subjects follow Conventional Commits: `feat:`, `fix:`, `docs:`,
  `refactor:`, `test:`, `chore:`. Release notes are built from commit history.
- Every commit must be signed off: `git commit -s`. CI enforces DCO and requires
  that `Signed-off-by` matches the commit author email.
- Fill the repository pull request template: what changed, why, how it was
  verified, and open risks.
- Never commit secrets, credentials, or large media fixtures.

## Product invariants

- The media archive on disk is the source of truth; the database is a cache.
- `scan` and `plan` never modify the source. Only an explicit `apply` with
  `move` removes files from the source.
- Duplicate deletion is a separate explicit command and requires a second check.
- Never delete or overwrite media without an explicit command in the task.
- Preserve resumability: every phase must survive interruption and resume from
  the database and journal.
- When behavior is ambiguous or data loss is possible, stop and ask instead of
  choosing a default.

## Behavior specs

The specs in `openspec/specs/` are the behavior contract. Read the relevant spec
before changing behavior.

Use the OpenSpec skills; do not improvise the workflow:

- `openspec` — entry point and routing
- `openspec-propose` — create a change proposal with all artifacts
- `openspec-apply-change` — implement tasks from a change
- `openspec-update-change` — revise planning artifacts
- `openspec-sync-specs` — sync deltas to main specs
- `openspec-archive-change` — archive a completed change

CLI fallback, same workflow: `openspec new change <name>` →
`openspec change validate <name>` → implement → `openspec archive <name>`.
Use `openspec list --specs` and `openspec spec show <id>` to read specs.

Never hand-edit `openspec/specs/` or `openspec/changes/archive/`. Never sync
specs by hand.

A change is implemented in the same branch and pull request that carries it:
`openspec/changes/<id>/` and the code land together. If implementation surfaces
something that changes the design, update the change and its deltas in the same
PR instead of opening a follow-up. A change proposal is never merged on its own,
without the implementation it describes.

## Go conventions

### Core Principles

- Write idiomatic, clean Go code following **Effective Go**
- Prefer simplicity and clarity over cleverness
- Use standard library and Go idioms whenever possible
- After development, always run `make fix`, then ensure the code passes `make lint` and `make test`

### Code Style

- Use small, focused packages; prefer composition over inheritance
- Struct literals put each field on its own line. In tests, the whole literal may stay on one line when it fits. Do not pack several fields onto one line of a multi-line literal
- In a multi-line function signature, put each parameter on its own line with its own type. Do not group names: `mediaCount int` and `nonMedia int`, not `mediaCount, nonMedia int`
- In multi-line function calls, put each argument on its own line; never pack several arguments onto one continuation line. A log call with two or more attributes is always multi-line, even if it fits on one line
- Write godoc for exported APIs. For internal code, comment only non-obvious behavior (invariants, edge cases, algorithms, trade-offs)
- Be concise: capture the essence — the why, constraint, or policy — not what the name, signature, or body already show. If removing the comment loses no insight, remove it; if it loses the reason the code is shaped this way, keep or trim until the essence remains
- Add a concise comment where code alone cannot convey why a value or implementation choice exists—especially for opaque constants, protocol values, units, external limits, compatibility constraints, and deliberate asymmetries. A descriptive name may explain what a value represents, but not why that exact value is used
- One explanation per idea: do not repeat the same scenario in a test doc, helper doc, and inline comment — pick the single best place. Document a symbol's own contract, not how callers use it elsewhere
- Comments in English. Explain behavior or trade-offs directly; do not cite internal specifications, design docs, requirement titles, or scenario names. Links to external documentation (RFCs, public API docs, library references) are fine
- Do not add trivial pass-through wrappers without real behavior
- Do not widen production APIs only to simplify tests: no package-level mutable func vars for stubbing, no dependency structs on every method call, no extra parameters or interfaces used solely for mocks
- When mocks are needed: consumer-side interface, inject via constructor, generate with `github.com/vektra/mockery` — not pass-through wrapper types

### Architecture

- Command flow: `cmd/fotorefile/main.go` (wiring) → `internal/cli` (commands,
  flags, input/output) → domain packages (`scan`, `plan`, `apply`, `cleanup`) →
  `internal/storage` (SQLite).
- A long-lived dependency (DB, logger, client, config) is a struct field set in the constructor. Methods use it from the receiver: `s.Scan(ctx, root)`, not `Scan(ctx, db, root)` passed down the call chain. Package functions are only for logic that does not need that dependency. Apply this to new and touched code even when neighboring packages still pass the dependency as a parameter.
- `context.Context` propagated through all layers; it must always be the first parameter of a function
- Accept interfaces, return concrete structs. Declare new interfaces next to their consumer. Existing domain interfaces such as `media.Provider` stay where they are; do not move them without a separate task.
- Keep `cmd/*/main.go` as a thin composition layer only (flags/config/wiring/startup); business/orchestration logic belongs to internal packages

### Naming Conventions

- Prefer descriptive locals; single-letter names only for method receivers (`func (s *T)`), not for values that live across several statements
- Prefix constants of a specific type with the type name

### Error Handling

- Check errors with `errors.Is()` / `errors.As()`
- Wrap every error that comes from another package or an interface method (including `ctx.Err()`): `fmt.Errorf("tag: %w", err)`. An error created in the same function, or returned by a same-package helper that already adds context, may be returned as is. Default to a short action tag (`get user`, `parse config`); extend only when the action alone cannot locate the failure (e.g. `fmt.Errorf("process item %d: %w", i, err)`)
- Handle each error once: return wrapped errors or log at the boundary layer — never ignore; do not log and return the same error unless the log adds context that should not go into the error text (fields, IDs, request metadata)
- Reuse `err` for sequential error checks in the same function; do not invent alternative names (`err2`, `cerr`, `fooErr`) when the previous `err` is already checked and no longer needed
- Keep a short call in the `if` initializer: no arguments, or one or two short ones (`if err := tx.Commit(); err != nil`). Split a long call — assign, then `if err != nil`. Long means more than three arguments, or a bulky argument (field chain, composite expression). A long string in an otherwise simple call (`fmt.Fprintln(w, "…")`) stays in the `if`

### Logging

- Use `log/slog` with typed attributes (`slog.String`, `slog.Int`, `slog.Int64`, `slog.Bool`, `slog.Duration`, `slog.Any`). Log errors with `slog.Any("error", err)`.
- Use package-level `slog`, as the existing code does. Inject a logger through a constructor only when a package needs isolated output, for example in tests.
- **Message text starts with an uppercase letter** (English sentence case, no trailing period). Examples: `"Source registered"`, `"Scan finished"`, `"Failed to close database"`. Do not use lowercase Kubernetes-style messages (`"started pool"`).
- For error and failure logs where it fits, prefer `Failed to ...` (e.g. `Failed to close metadata provider`).
- If the same fields are logged more than once in a function or scope, bind them once with `slog.With(...)` and reuse that logger.

### Database

- Use `sqlx` for database access
- Name repository layer structs as `Storage`
- Prefer `NamedExec` / `NamedQuery` when a query has many parameters; for one or two parameters, plain `Exec` / `Query` is fine
- Use transactions for atomic operations
- Pass `context.Context` to all DB calls

### Testing

- Use `github.com/stretchr/testify/assert` for assertions
- Prefer `assert` over `require` when checks are independent and it is useful to see multiple failures in one run; use `require` only for hard preconditions
- Use `github.com/vektra/mockery` for mocks
- Use table-driven tests for multiple cases; a single-case test does not need a table
- Write short `want` values inline. Name one only if it is long or shared; do not build it from the code under test
- Test primarily business logic and critical behavior paths; avoid tests for every integration/wiring detail
- Do not write tests "for everything"; skip low-value coverage-only tests
- Do not add production abstractions/seams only to make tests easier
- If tests require significant production-code complexity, prefer reducing test scope to critical scenarios

### Imports

- Group imports into three sections separated by a blank line:
  1. Standard library packages
  2. Third-party packages
  3. Internal project packages (starting with the module name)
- Use `goimports` to automatically format imports
- Package aliases must be lowercase only (Go style); do not use `camelCase` or `snake_case` aliases

#### Vertical spacing

- One blank line between logical steps; avoid consecutive blank lines without a reason
- Blank line after `if err != nil { return ... }` before the next independent step
- Separate top-level groups in a file with a blank line (same idea as **Imports**)

#### Function order

- Prefer exported functions and types above unexported helpers; keep private helpers toward the bottom of the file
- Prefer callees below callers: place a function under the functions that use it

### Preferred Libraries

- Prefer well-maintained, community-standard libraries

### Configuration

- Parse and validate flags and configuration in `internal/cli` before running
  work; domain packages receive already validated values.

## Definition of done

- `make fix && make lint && make test` pass.
- Tests cover the changed behavior; no weakened or skipped tests.
- The relevant spec is updated through OpenSpec, and validation passes.
- The pull request body states what changed, how it was verified, and open risks.
