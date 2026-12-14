# AGENTS

Instructions for AI coding agents working in this repository.

Default branch: `master`. Work on a branch and open a pull request; never push to
`master` and never merge. Before reporting done run `make fix`, `make lint`, and
`make test`; never disable, skip, or weaken tests to get green.

# Go Backend

## Core Principles

- Write idiomatic, clean Go code following **Effective Go**
- Prefer simplicity and clarity over cleverness
- Use standard library and Go idioms whenever possible
- After development, always run `make fix`, then ensure the code passes `make lint` and `make test`

## Code Style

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

## Architecture

- A long-lived dependency (DB, logger, client, config) is a struct field set in the constructor. Methods use it from the receiver: `s.Scan(ctx, root)`, not `Scan(ctx, db, root)` passed down the call chain. Package functions are only for logic that does not need that dependency. Apply this to new and touched code even when neighboring packages still pass the dependency as a parameter.
- `context.Context` propagated through all layers; it must always be the first parameter of a function
- Layered flow: handler → service → repository 
- Define interfaces on the consumer side (where they are used), not on the producer side. Accept interfaces, return concrete structs.
- Keep `cmd/*/main.go` as a thin composition layer only (flags/config/wiring/startup); business/orchestration logic belongs to internal packages
- Do not unit-test `cmd/*/main.go`; test services and handlers in `internal/*`
- Use `errgroup.Group` where concurrent work needs shared cancellation/error propagation
- Do not nil-check every constructor dependency in `internal/*`; required deps are guaranteed by composition root and tests. Validate in constructors only for public API or when nil is a realistic caller input

## Naming Conventions

- Use `snake_case` for JSON tags
- Prefer descriptive locals; single-letter names only for method receivers (`func (s *T)`), not for values that live across several statements
- Prefix constants of a specific type with the type name

## Error Handling

- Check errors with `errors.Is()` / `errors.As()`
- Wrap every error that comes from another package or an interface method (including `ctx.Err()`): `fmt.Errorf("tag: %w", err)`. An error created in the same function, or returned by a same-package helper that already adds context, may be returned as is. Default to a short action tag (`get user`, `parse config`); extend only when the action alone cannot locate the failure (e.g. `fmt.Errorf("process item %d: %w", i, err)`)
- Handle each error once: return wrapped errors or log at the boundary layer — never ignore; do not log and return the same error unless the log adds context that should not go into the error text (fields, IDs, request metadata)
- Reuse `err` for sequential error checks in the same function; do not invent alternative names (`err2`, `cerr`, `fooErr`) when the previous `err` is already checked and no longer needed
- Keep a short call in the `if` initializer: no arguments, or one or two short ones (`if err := tx.Commit(); err != nil`). Split a long call — assign, then `if err != nil`. Long means more than three arguments, or a bulky argument (field chain, composite expression). A long string in an otherwise simple call (`fmt.Fprintln(w, "…")`) stays in the `if`

## Logging

- Prefer `log/slog` with typed attributes (`slog.String`, `slog.Int`, `slog.Int64`,
  `slog.Bool`, `slog.Duration`, `slog.Any`). Log errors with `slog.Any("error", err)`.
  If the codebase already uses `go.uber.org/zap`, keep using it consistently there —
  do not mix zap and slog in the same package.
- Pass logger via constructors when the package holds long-lived dependencies;
  package-level `slog` defaults are fine for CLI/internal tools that configure
  the default logger once at startup.
- **Message text starts with an uppercase letter** (English sentence case, no
  trailing period). Examples: `"Source registered"`, `"Scan finished"`,
  `"Failed to close database"`. Do not use lowercase Kubernetes-style messages
  (`"started pool"`).
- For error / failure logs where it fits, prefer `Failed to ...`
  (e.g. `Failed to close metadata provider`).
- If the same fields are logged more than once in a function or scope, bind them
  once with `logger.With(...)` / `slog.With(...)` and reuse that logger

## Database

- Use `sqlx` for database access
- Name repository layer structs as `Storage`
- Prefer `NamedExec` / `NamedQuery` when a query has many parameters; for one or two parameters, plain `Exec` / `Query` is fine
- Use transactions for atomic operations
- Pass `context.Context` to all DB calls

## Testing

- Use `github.com/stretchr/testify/assert` for assertions
- Prefer `assert` over `require` when checks are independent and it is useful to see multiple failures in one run; use `require` only for hard preconditions
- Use `github.com/vektra/mockery` for mocks
- Use table-driven tests for multiple cases; a single-case test does not need a table
- Write short `want` values inline. Name one only if it is long or shared; do not build it from the code under test
- Test primarily business logic and critical behavior paths; avoid tests for every integration/wiring detail
- Do not write tests "for everything"; skip low-value coverage-only tests
- Do not add production abstractions/seams only to make tests easier
- If tests require significant production-code complexity, prefer reducing test scope to critical scenarios

## Imports

- Group imports into three sections separated by a blank line:
  1. Standard library packages
  2. Third-party packages
  3. Internal project packages (starting with the module name)
- Use `goimports` to automatically format imports
- Package aliases must be lowercase only (Go style); do not use `camelCase` or `snake_case` aliases

### Vertical spacing

- One blank line between logical steps; avoid consecutive blank lines without a reason
- Blank line after `if err != nil { return ... }` before the next independent step
- Separate top-level groups in a file with a blank line (same idea as **Imports**)

### Function order

- Prefer exported functions and types above unexported helpers; keep private helpers toward the bottom of the file
- Prefer callees below callers: place a function under the functions that use it

## HTTP Handlers

- Use Go 1.22+ routing patterns
- HTTP handlers should only be responsible for parsing requests, calling the service layer, and formatting responses. No business logic in handlers.

## Preferred Libraries

- Prefer well-maintained, community-standard libraries

## Configuration

- Validate and parse configuration inside `Config`
