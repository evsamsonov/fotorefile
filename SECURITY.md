# Security Policy

## Supported versions

| Version | Supported |
| --- | --- |
| `0.1.x` | Yes |
| Older or untagged builds | No |

Only the latest `0.1.x` release is supported with security fixes. Pre-release
builds from `master` are provided for testing and are not supported.

## Reporting a vulnerability

Please report security issues privately. Do not open a public issue, pull
request, or discussion for a vulnerability.

Preferred method: use GitHub's private vulnerability reporting on the
[Security Advisories page](https://github.com/evsamsonov/fotorefile/security/advisories/new).

If you cannot use GitHub, email **bitniks@yandex.ru**. Use a subject that starts
with `fotorefile security` and encrypt or minimize sensitive data where possible.

Please include:

- the affected version (`fotorefile --version`),
- operating system and filesystem,
- a description of the issue and its impact,
- steps to reproduce, ideally with a minimal synthetic file or tree,
- relevant logs with secrets and personal paths removed,
- any suggested fix or mitigation.

Do not include a real photo archive, personal metadata, or credentials in a
report. Small synthetic files are enough for most issues.

## What to expect

- We will try to acknowledge the report and confirm the affected versions.
- We may ask for additional reproduction details.
- We will coordinate a fix and a disclosure date with you.
- Credit will be given in the release notes unless you prefer to stay anonymous.

There is no bug bounty program.

## Scope

Security-relevant areas include, but are not limited to:

- unintended deletion, overwrite, or move of files;
- path traversal or escaping the target directory;
- unsafe handling of malformed media metadata;
- database corruption or bypass of the single-writer lock;
- privilege or permission problems with the database or output files;
- command injection through filenames or metadata.

The following are documented limitations rather than vulnerabilities:

- Windows is not supported.
- The database must live on a local disk; `flock` is unreliable on NFS/SMB.
- exFAT and other filesystems without a working exclusive rename have no code
  fallback.
- Copies preserve mode and mtime only; xattrs, ownership, and birth time are not
  preserved.
- Unsigned macOS binaries require the quarantine workaround described in the
  README.

See [docs/limitations.md](docs/limitations.md) for the full list.

## Release integrity

Release archives are published with checksums. Verify the checksum before
running a downloaded binary. macOS builds are not signed or notarized in
`v0.1.0`; if macOS quarantines the binary, follow the workaround in the README.
