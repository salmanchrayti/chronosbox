# ChronosBox Roadmap

This roadmap separates completed capabilities from proposed work. A checkbox is complete only after implementation, tests, and documentation are verified. A workstream is not complete by an interface stub or a green build alone.

## Existing baseline

### v0.1.0 — reviewable filesystem transactions
- [x] Go module and repository structure
- [x] Independent staging copy (no hard links)
- [x] Preserve symlinks; reject unsupported special files
- [x] Deterministic file-level diff and SHA-256 hashes
- [x] Transaction workspace with baseline and working tree
- [x] Source-conflict check before commit
- [x] Commit undo on ordinary returned errors (not crash-atomic)
- [x] Rollback by discarding an active workspace
- [x] Command runner with explicit working directory and optional clean environment
- [x] Unix process-group supervision with graceful then forced termination
- [x] Windows Job Object supervision with kill-on-close (post-start assignment race documented)
- [x] Durable recovery journal (explicit recovery; not crash-atomic)
- [x] End-to-end tests on Linux, macOS, and Windows

### v0.2.0 — review and portable performance
- [x] Unified text diffs (bounded UTF-8 text; binary/large-file fallback)
- [x] Linux copy-on-write reflink acceleration when supported (portable byte-copy fallback)
- [x] Root-level .chronosignore rules and bounded parallel hashing
- [x] Preserve regular-file and directory permission bits and modification times
- [x] Document unsupported metadata and platform limitations

## Repository foundation and audit
- [x] Verify the existing repository and tests on all supported CI platforms (latest reviewed CI checkpoint: 14/14 checks successful)
- [x] Make gofmt a failing CI gate (all Go files checked in the main CI workflow)
- [x] Add race-detector coverage on supported CI runners (Linux CI job; locally exercised in the G1.1 validation)
- [x] Establish and document the threat model
- [x] Document the actual isolation status per platform (no OS sandbox currently implemented)
- [x] Fix documentation defects found during the audit
- [x] Record reproducible performance baselines before storage redesign (historical CI baseline plus a separately labelled local three-sample baseline)

**Acceptance criteria:** formatting, tests, vet, and race checks pass; threat model and isolation status are reviewed; baseline measurements and unresolved limitations are recorded.

## Transaction engine and data model
- [x] Version transaction metadata and define stable transaction identifiers/timestamps
- [x] Define and implement a deterministic manifest/index format ([version 1 specification and Go API](MANIFEST_FORMAT.md); transaction persistence remains separate)
- [x] Specify journal states and recovery invariants before changing commit behavior ([recovery journal specification](RECOVERY_JOURNAL.md); implementation behavior and known durability gaps documented)
- [x] Add cooperative source/workspace locking with platform-specific tests
- [x] Add deterministic process-interruption tests at journal creation, backup flush, operation-record flush, source mutation, committed marker, metadata save, and cleanup boundaries
- [x] Validate recovery-journal state transitions and reject records after terminal markers, duplicate paths/backups, and protected control paths before source mutation
- [x] Add a fuzz target for recovery-journal parsing and validation
- [x] G1.1: confine recovery mutation to a source `os.Root` (Linux-tested; see [descriptor-confined recovery](RECOVERY_JOURNAL.md#g11-descriptor-confined-recovery-mutation))
- [x] G1.1: confine commit/apply and in-process rollback mutations to an opened source root; Windows uses retained NT directory handles for anchored operations. Platform-specific fallbacks and limits remain documented.
- [ ] G1.1: inject failures across backup, source mutation, rollback, directory sync, and cleanup boundaries
- [x] G1.1: preflight all journal backups and existing source parents before recovery mutation; reject unknown journal fields
- [x] Specify conflict classification and three-way merge policy ([design and implementation contract](CONFLICTS_AND_MERGE.md); implementation remains pending)
- [x] Implement read-only three-tree conflict preview with structural-conflict detection and tests
- [x] Add stable JSON schemas and documented exit codes ([CLI contract](CLI_CONTRACT.md); Draft 2020-12 schemas and CLI exit-status tests)
- [ ] Add a guided chronos try workflow only after the underlying API is stable

**Acceptance criteria:** recovery tests demonstrate the documented before/after guarantees across injected interruption points; cooperating transactions are serialized; schemas and exit codes are tested and versioned. Do not claim whole-tree crash atomicity unless the implementation provides it.

## Linux operating-system isolation
- [x] Prototype unprivileged namespace availability on Ubuntu 22.04 and 24.04 CI runners ([probe and observed results](LINUX_ISOLATION_PROBE.md); support differs by hosted-runner policy)
- [x] Add a non-executing re-exec namespace bootstrap experiment with UID/GID mappings and private mount propagation ([prototype and limits](LINUX_NAMESPACE_BOOTSTRAP.md))
- [ ] Implement a re-exec sandbox bootstrap with explicit mount and PID isolation ([design and test gates](LINUX_SANDBOX_DESIGN.md))
- [x] Prototype a thread-synchronized Landlock directory policy with symlink-resistant path opening and adversarial path tests ([prototype and limitations](LINUX_LANDLOCK_PROTOTYPE.md))
- [ ] Integrate filesystem restrictions into the isolated launcher with a minimal read-only runtime view
- [ ] Add seccomp policy only after syscall compatibility testing
- [ ] Add network isolation and explicit policy semantics
- [ ] Add resource limits and descendant lifecycle handling
- [ ] Add chronos doctor capability diagnostics
- [ ] Add --require-isolation fail-closed behavior
- [ ] Add adversarial escape tests and record tested kernel/configuration matrix

**Acceptance criteria:** required isolation tests pass on the declared Linux matrix; unavailable controls cause pre-execution refusal when strong isolation is required; effective guarantees are reported honestly.

## Storage backends and performance
- [ ] Define a storage backend interface without changing transaction semantics
- [ ] Benchmark current copy/reflink behavior on representative project sizes
- [ ] Prototype overlayfs only where permissions and filesystem support are validated
- [ ] Evaluate APFS clonefile and other platform-specific copy-on-write options
- [ ] Add manifest-assisted change detection with safe invalidation rules
- [ ] Optimize diff generation and add contextual hunks
- [ ] Add three-way text merge for non-overlapping changes
- [ ] Publish reproducible benchmarks and regression thresholds

**Acceptance criteria:** performance improvements are measured against the initial baseline; fallback behavior is tested; backend choice and limitations are observable. No claim of constant-time begin without measurements.

## Platform support and integrations
- [ ] Design and test macOS sandbox enforcement independently
- [ ] Close the Windows process-assignment race or document a tested alternative
- [ ] Design and test Windows filesystem/network/credential restrictions independently
- [ ] Stabilize a public Go API before moving packages out of internal
- [x] Publish versioned JSON schemas and exit-code contract ([CLI contract](CLI_CONTRACT.md))
- [ ] Add an MCP server with explicit approval/policy gates for commit
- [ ] Add a GitHub Action only after CLI and policy contracts stabilize

**Acceptance criteria:** each platform reports only guarantees its tests prove; public API compatibility is documented; MCP cannot commit without the configured approval mechanism.

## Release engineering and 1.0 readiness
- [x] Pin GitHub Actions to reviewed immutable commit SHAs
- [x] Add dependency and vulnerability scanning with reviewed tooling versions ([dependency security checks](DEPENDENCY_SECURITY.md); govulncheck is pinned and Dependabot checks Go modules and Actions weekly)
- [ ] Produce checksums and signed release artifacts
- [ ] Generate an SBOM for each release
- [ ] Generate provenance and claim only the SLSA level actually achieved
- [ ] Publish architecture, invariants, threat model, isolation, format, and performance docs
- [ ] Define vulnerability response and disclosure timelines
- [ ] Complete an independent security review and resolve critical findings

**Acceptance criteria:** release artifacts are verifiable; SBOM/provenance are published; critical security findings are closed; every security and performance claim has supporting evidence.

## Non-goals unless separately approved
- Defending against kernel or hypervisor compromise
- Containing a host administrator/root adversary
- Providing a general-purpose virtual machine or container runtime
- Promising whole-tree crash atomicity across arbitrary filesystems without a proven mechanism
- Adding automatic network allowlisting or secret forwarding by default

A feature is complete only when its implementation, tests, platform behavior, and documented limitations agree.
