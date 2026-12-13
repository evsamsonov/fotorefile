# Contributing

Thanks for your interest in improving `fotorefile`.

This project uses the [Developer Certificate of Origin (DCO)](https://developercertificate.org/)
instead of a Contributor License Agreement. By contributing, you certify that
you have the right to submit the contribution under the project's Apache-2.0
license.

## Ways to contribute

- Report a reproducible bug with the
  [bug report template](https://github.com/evsamsonov/fotorefile/issues/new?template=bug_report.yml).
- Propose a feature with the
  [feature request template](https://github.com/evsamsonov/fotorefile/issues/new?template=feature_request.yml).
- Improve documentation, tests, or code with a pull request.
- Report security issues privately as described in [SECURITY.md](SECURITY.md);
  do not open a public issue.

## Development setup

Requirements:

- The Go version declared in `go.mod`.
- `git`.
- Optional: Docker, for `make e2e` and the container-based `make lint`.
- Optional but recommended: [`exiftool`](https://exiftool.org/), for the
  widest metadata coverage and for scenarios tagged `@exiftool`.

Build and run the binary:

```bash
make build
./bin/fotorefile --help
```

Or run directly:

```bash
go run ./cmd/fotorefile --help
```

The state database defaults to `~/.fotorefile/db.sqlite`. Use a temporary
database when experimenting:

```bash
./bin/fotorefile --db /tmp/fotorefile-dev.sqlite scan testdata/media
```

`testdata/media` contains small synthetic fixtures; see
[testdata/README.md](testdata/README.md).

## Before opening a pull request

Run the checks locally and make sure they pass:

```bash
make fix
make lint
make test
```

`make fix` runs `go fix ./...`. `make lint` runs golangci-lint v2.15 in Docker
with the repository configuration. If Docker is unavailable, run the equivalent
`golangci-lint run` locally with the same version.

End-to-end tests drive the real binary through godog scenarios. Prefer native
execution while developing:

```bash
make e2e-local
```

For the fully isolated Docker runs:

```bash
make e2e          # with exiftool and @small-disk
make e2e-native   # without exiftool
```

Scenarios tagged `@exiftool` need `exiftool` in `PATH`. Scenarios tagged
`@small-disk` need `E2E_SMALL_DISK` pointing at a tiny volume; Docker provides
`/small`. You can filter scenarios with `GODOG_TAGS`, for example:

```bash
GODOG_TAGS='~@small-disk && ~@exiftool' make e2e-local
```

## DCO sign-off

Every commit in a pull request must be signed off. Create commits with:

```bash
git commit -s
```

This adds a trailer using your configured Git identity:

```text
Signed-off-by: Your Name <you@example.com>
```

If you forgot a sign-off, amend the commit or rebase interactively and add it.
CI checks the DCO and a pull request without a valid `Signed-off-by` will fail.
There is no CLA to sign.

## Pull request requirements

- Keep the change focused. Separate unrelated refactors from behavior changes.
- Add or update tests for behavior changes.
- Update user-facing documentation (`README.md`, `docs/`) when commands, flags,
  formats, or limitations change.
- Add a `CHANGELOG.md` entry under `Unreleased` for user-visible changes.
- Keep documentation in English. `openspec/` is intentionally in Russian.
- Describe how you tested the change, including the OS and filesystem when the
  change touches file operations.
- Do not include generated binaries, database files, or media from a real
  archive.
- Make sure `make fix`, `make lint`, `make test`, and the relevant e2e suite
  pass.
- Sign off every commit and follow the [Code of Conduct](CODE_OF_CONDUCT.md).

Maintainers may ask for changes or close contributions that do not fit the
project scope. Opening an issue before a large change is recommended.

## Commit and review style

- Write imperative, descriptive commit subjects.
- Explain why a change is needed in the commit body when it is not obvious.
- Keep each commit reviewable; squash fixup commits before review if asked.
- Do not force-push over review comments without addressing them.

## Project layout

| Path | Contents |
| --- | --- |
| `cmd/fotorefile` | Binary entry point and wiring |
| `internal/cli` | Cobra commands and interactive prompts |
| `internal/scan` | Directory walk, classification, grouping, hashing |
| `internal/media` | Metadata providers, date extraction, plausibility |
| `internal/plan` | Plan construction and collision resolution |
| `internal/apply` | Verified copy/move execution |
| `internal/cleanup` | Verified duplicate deletion |
| `internal/storage` | SQLite state, migrations, journal |
| `internal/template` | Folder and filename templates |
| `e2e` | godog scenarios and Docker harness |
| `openspec` | Specifications and change history (Russian) |
| `testdata` | Synthetic media fixtures |

## License

By contributing, you agree that your contribution is licensed under the
Apache License 2.0, as described in [LICENSE](LICENSE).
