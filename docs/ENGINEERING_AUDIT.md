# ChronosBox engineering audit — 2026-12-12

## Scope and provenance

This audit was performed against the supplied `chronosbox-main(1).zip` archive, extracted into a separate working directory. The archive contains 90 entries, 47 Go source files, and 20 Go test files. It does not contain `.git` metadata, so this copy has no verifiable commit history or branch state. The uploaded archive was preserved unchanged.

The audit environment is Linux/amd64 with Go 1.23.2. The repository README currently states Go 1.26 or newer, and CI tests Go 1.26.x and 1.27.x. Consequently, local results below are useful source-level checks but do not substitute for the declared CI toolchain matrix.

## Architecture inventory

- `cmd/chronos`: CLI entry point, command behavior, end-to-end and exit-code tests.
- `internal/snapshot`: tree copying, Linux reflink support, scanning, ignore rules, hashing, and diff generation.
- `internal/manifest`: deterministic manifest representation and tests.
- `internal/transaction`: transaction lifecycle, metadata, recovery journal, locks, command process supervision, conflict preview, and interruption tests.
- `internal/isolation`: Linux namespace bootstrap and Landlock prototypes plus non-Linux stubs; these prototypes are not integrated into a workload sandbox.
- `schemas`: versioned JSON schema artifacts and validation tests.
- `.github/workflows`: cross-platform CI, formatting/recovery check, Linux isolation capability probes, namespace prototype tests, and vulnerability scanning.
- `docs`: CLI contract, conflict/merge contract, dependency security, isolation, Linux prototypes/design, locking, manifest, performance baseline, recovery journal, roadmap, threat model, and transaction format.

## Baseline and verification results

| Check | Result | Notes |
|---|---|---|
| `go test ./...` | PASS | All six packages passed. |
| `go vet ./...` | PASS | No diagnostics. |
| `go test -race ./...` | PASS | All six packages passed on Linux/amd64. |
| `go build ./...` | PASS | Native Linux build. |
| `gofmt -l .` before repair | FAIL | Eleven Go files required formatting. |
| `gofmt -l .` after repair | PASS | No unformatted Go files remain. |
| Cross-build `windows/amd64` | PASS | `CGO_ENABLED=0 go build ./...`; compilation only. |
| Cross-build `darwin/amd64` | PASS | `CGO_ENABLED=0 go build ./...`; compilation only. |
| Cross-build `darwin/arm64` | PASS | `CGO_ENABLED=0 go build ./...`; compilation only. |
| Cross-build `linux/arm64` | PASS | `CGO_ENABLED=0 go build ./...`; compilation only. |
| Linux isolation package tests | PASS with one SKIP | Landlock enforcement test skipped because the running kernel/container returned `function not implemented` for the Landlock ABI query. |
| Shell syntax | PASS | `.github/scripts/probe-linux-isolation.sh` passed `bash -n`. |
| Workflow YAML parsing | PASS | All five workflow YAML files parsed with PyYAML. |
| JSON schema syntax | PASS | All schema JSON files parsed. |
| Benchmark smoke / three samples | PASS | Results recorded in `PERFORMANCE_BASELINE.md`; environment-specific only. |

Cross-compilation does not establish runtime behavior on Windows or macOS. No hosted GitHub Actions run was triggered from this archive, and no live remote repository state was inferred.

## Findings

### Addressed in this audit

1. Eleven Go files were formatted with `gofmt`.
2. The main CI formatting step previously checked only Go files changed relative to a base commit and contained unnecessary index manipulation. It now checks every Go file with `gofmt -l .`, making formatting a direct, repository-wide failing gate.
3. The performance baseline's reproduction guidance said the current pinned Go toolchain was 1.22.x, while README and CI specify Go 1.26+ and a 1.26.x/1.27.x matrix. The documentation now distinguishes the `go.mod` compatibility directive from the CI toolchain matrix.
4. A local three-sample benchmark observation was added separately from historical GitHub-hosted measurements.
5. Recovery now validates the journal's append-only state machine before changing the source: terminal markers must be final; duplicate operation paths and backup references, protected control paths, malformed operation/backup fields, and records after a terminal marker are rejected. Tests cover these cases and verify an invalid journal is rejected before source mutation.
6. Added a fuzz target for journal parsing/validation; a three-second fuzz run completed 1,799 executions without a crash or newly discovered input.
7. Roadmap checkboxes were updated only for work inspected or executed in this audit.

### Important remaining risks and gaps

1. **No OS-enforced command sandbox is implemented.** The command runner's working directory is not a security boundary. Filesystem, network, credential, and resource confinement remain unimplemented.
2. **Landlock is a prototype, not an integrated execution restriction.** Its enforcement test could not run in this environment because the kernel/container does not expose the required interface.
3. **Linux namespace bootstrap is a non-executing experiment.** It must not be described as a sandbox.
4. **Commit is not crash-atomic.** The journal supports explicit recovery, but source files may be partially updated until recovery completes; directory-entry durability is not guaranteed uniformly.
5. **External writers are not serialized by cooperative locks.** Advisory/cooperative locking does not eliminate races with non-cooperating processes.
6. **Windows Job Object assignment has a documented post-start race.** A child may spawn a descendant before assignment.
7. **Platform runtime verification remains outstanding.** Windows and macOS were cross-compiled here, not executed on their native operating systems.
8. **Declared Go versions were not available locally.** Tests ran with Go 1.23.2, not the README/CI Go 1.26.x and 1.27.x matrix.
9. **Vulnerability scanning was not run locally.** The repository's pinned `govulncheck` CI workflow was inspected, but this audit did not claim a fresh vulnerability-database scan.
10. The supplied archive has no `.git` directory; a proper development branch and a source-history-aware diff require the actual Git repository or a clone.

## Current gate assessment

- **G0 — Foundation:** PARTIALLY VERIFIED. Formatting, Linux tests, vet, race checks, native build, schema parsing, workflow syntax, and a local benchmark record pass. Native Windows/macOS runtime checks and execution on the declared Go matrix remain outstanding.
- **G1 — Transaction integrity:** IN PROGRESS, NOT ACCEPTED. Journal transition validation, adversarial tests, and a parser/validator fuzz target are implemented; the documented durability limitations remain, and additional invariant review and fault-injection coverage are still required before claiming stronger guarantees.
- **G2 — Isolation:** NOT ACCEPTED. The current implementation is explicitly not a sandbox.
- **G3 — Performance:** BASELINE RECORDED; optimization work not started.
- **G4 — Integration:** NOT STARTED. Public Go API, MCP server, and GitHub Action are not implemented.
- **G5 — Release:** NOT STARTED. Signed artifacts, SBOM, provenance, and independent security review are outstanding.

## Next engineering priority

Proceed to G1 by auditing transaction state transitions, journal ordering/durability, path handling, backup restoration, and interruption behavior. Preserve the current documented limitations; do not broaden crash-consistency claims until the relevant guarantees are demonstrated on supported filesystems and operating systems.

## G1 follow-up verification (checkpoint hardening)

- [x] Metadata writes detect zero-length short writes and sync the temporary
  file before replacement; POSIX workspace-directory sync follows replacement.
- [x] Journal creation and backup-directory creation request workspace-directory
  synchronization; backup directory entries are synchronized recursively on
  platforms supporting directory sync.
- [x] Commit mutations and rollback/recovery restoration synchronize affected
  source parent directories where supported.
- [ ] Replace path-based source traversal with descriptor-relative operations
  to close TOCTOU symlink races.
- [ ] Add injectable failures for every OS persistence primitive (write, file
  sync, close, rename/replace, directory sync) rather than relying only on
  process-interruption hooks.
- [ ] Verify native Windows and macOS runtime behavior and power-loss semantics
  on representative filesystems. Cross-compilation alone is not runtime proof.
- [ ] Add a versioned/checksummed journal format and strict duplicate-key/
  unknown-field validation before changing the on-disk format.

The checked items describe code paths present in this checkpoint; they do not
mean G1 has passed its acceptance gate.

## G1.1 implementation checkpoint

The G1.1 work in this checkpoint adds a read-only recovery preflight that checks
all referenced backup objects and existing source parent components before
any source mutation. Recovery also rejects unknown JSON fields and trailing
JSON values in complete journal lines. Journal append persistence is factored
behind a small internal interface, with deterministic tests for short writes,
write failures, sync failures, and close failures. Additional tests verify
that a missing backup and an observed symlink parent are rejected without
changing the protected source/outside file.

This does not complete G1.1. The remaining path-based validation/use race is
not closed; there is no full descriptor-relative source mutation layer. The
failure-injection seam covers journal append only, not every requested
filesystem boundary. Full backup/source mutation/rollback/cleanup failure
injection and actual macOS/Windows runtime verification remain outstanding.
The ZIP input contains no Git metadata, so no branch or commit history can be
verified or created from its provenance.
