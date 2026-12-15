# ChronosBox engineering audit — 2026-12-15

## Scope and provenance

This checkpoint reviews the live GitHub repository `salmanchrayti/chronosbox` on its default branch and the merged G1.1 hardening pull request (#2), rather than treating an earlier ZIP archive as the current source of truth.

The repository is at the documentation-alignment checkpoint following the merged G1.1 work. The CI workflow declares Go 1.25.x, 1.26.x, and 1.27.x on Ubuntu, macOS, and Windows. The latest reviewed Actions checkpoint reported 14/14 checks successful. The G1.1 changes were also validated locally with Go 1.26.12 using the commands listed below.

This is a repository-state review, not an independent security audit, formal verification, or power-loss durability certification.

## Architecture inventory

- `cmd/chronos`: CLI entry point, command behavior, end-to-end and exit-code tests.
- `internal/snapshot`: tree copying, Linux reflink support, scanning, ignore rules, hashing, and diff generation.
- `internal/manifest`: deterministic manifest representation and tests.
- `internal/transaction`: transaction lifecycle, metadata, recovery journal, source-root-confined mutation, locks, process supervision, conflict preview, and interruption tests.
- `internal/isolation`: Linux namespace bootstrap and Landlock prototypes plus non-Linux stubs; these prototypes are not integrated into a workload sandbox.
- `schemas`: versioned JSON schema artifacts and validation tests.
- `.github/workflows`: cross-platform CI, formatting/recovery checks, Linux isolation capability probes, namespace prototype tests, and vulnerability scanning.
- `docs`: CLI contract, conflict/merge contract, dependency security, isolation, Linux prototypes/design, locking, manifest, performance baseline, recovery journal, roadmap, threat model, and transaction format.

## Reviewed validation evidence

| Check | Evidence | Result |
|---|---|---|
| Cross-platform CI | Latest reviewed Actions checkpoint | 14/14 checks successful |
| CI Go matrix | Ubuntu, macOS, Windows × Go 1.25.x, 1.26.x, 1.27.x | Configured in `.github/workflows/ci.yml` |
| `go test -count=1 ./...` | G1.1 local validation with Go 1.26.12 | PASS |
| `go vet ./...` | G1.1 local validation with Go 1.26.12 | PASS |
| `go build ./...` | G1.1 local validation with Go 1.26.12 | PASS |
| `go test -race -count=1 ./...` | G1.1 local validation with Go 1.26.12 | PASS |
| `govulncheck@v1.1.4 ./...` | G1.1 local validation | No vulnerabilities reported |
| Formatting | G1.1 local validation | No files required formatting |

The CI matrix is runtime testing on its hosted operating systems; it is stronger evidence than cross-compilation alone. These results are still bounded by the specific test coverage and hosted-runner environments.

## G1.1 transaction hardening reviewed

The merged G1.1 work extends source-root confinement to commit/apply and in-process rollback, in addition to recovery. The source tree is opened once as an `os.Root`; source mutations are routed through that root, and protected control directories are rejected. Windows uses retained NT directory handles for anchored operations. Linux uses descriptor-anchored operations where supported.

The implementation deliberately retains documented platform limits. On platforms or environments where an anchored symlink or modification-time operation is unsupported, fallback behavior may remain path-based after parent validation; Windows fails closed for those unsupported anchored operations. Backup-source reads and staged-workspace reads are not claimed to be protected against a hostile concurrent writer. The transaction workspace remains outside the hostile-writer model.

The merged change includes adversarial tests for directory replacement and source-root escape prevention. The local G1.1 validation passed the full Go test suite, vet, build, race detector, and govulncheck as recorded above.

## Current findings and limitations

1. **No OS-enforced command sandbox is implemented.** The command runner's working directory is not a security boundary. Filesystem, network, credential, and resource confinement remain unimplemented.
2. **Landlock is a prototype, not an integrated execution restriction.** Availability and enforcement depend on kernel and runner policy.
3. **Linux namespace bootstrap is a non-executing experiment.** It must not be described as a sandbox.
4. **Commit is not crash-atomic.** The journal supports explicit recovery, but source files may be partially updated until recovery completes. Directory-entry durability and power-loss behavior are not uniform guarantees across supported filesystems.
5. **External writers are not serialized by cooperative locks.** Advisory/cooperative locking does not eliminate races with non-cooperating processes.
6. **Descriptor confinement is not a claim that every filesystem operation is handle-relative on every OS.** The documented platform-specific fallbacks and residual windows remain relevant.
7. **Windows Job Object assignment has a documented post-start race.** A child may spawn a descendant before assignment.
8. **Failure injection remains incomplete.** Deterministic process-interruption tests and journal-append failure tests exist, but systematic injected failures across backup creation, source mutation, rollback, directory sync, and cleanup are still required.
9. **No independent security review has been completed.** Automated checks and project tests do not replace external review.

## Gate assessment

- **Repository foundation — VERIFIED at the reviewed CI checkpoint.** Cross-platform checks, formatting, vet, tests, and Linux race coverage passed in the reviewed evidence.
- **G1 — IN PROGRESS, NOT ACCEPTED.** G1.1 source-root confinement has advanced, but comprehensive filesystem-boundary failure injection and the documented durability limitations remain.
- **G2 — NOT ACCEPTED.** The current implementation is explicitly not a sandbox.
- **G3 — BASELINE RECORDED.** Further storage and diff optimization work remains.
- **G4 — NOT STARTED.** Public Go API, MCP server, and GitHub Action are not implemented.
- **G5 — NOT STARTED.** Signed artifacts, SBOM, provenance, release automation, and independent security review remain outstanding.

## Next engineering priority

Complete systematic failure injection across backup, source mutation, in-process rollback, directory synchronization, and cleanup boundaries. Preserve the current security and durability caveats. Do not claim whole-tree crash atomicity or hostile-command containment unless implementation and platform-specific tests establish those guarantees.
