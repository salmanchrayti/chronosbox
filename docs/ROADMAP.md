# Roadmap

## v0.1.0 — reviewable filesystem transactions

- [x] Go module and repository structure
- [x] Independent staging copy (no hard links)
- [x] Preserve symlinks; reject unsupported special files
- [ ] Command runner with explicit working directory
- [x] Deterministic file-level diff and SHA-256 hashes
- [ ] Transaction metadata and rollback
- [ ] Safe, recoverable commit algorithm
- [ ] End-to-end tests on Linux, macOS, and Windows

## v0.2.0 — better review and performance

- [ ] Unified text diffs
- [ ] Native copy-on-write acceleration where available
- [ ] Ignore rules and large-tree performance work

## v0.3.0 — operating-system enforcement

- [ ] Linux namespaces and mount isolation
- [ ] macOS sandbox integration
- [ ] Network policy
- [ ] Process-tree supervision
- [ ] Structured JSON output for automation and agents

A feature is not complete merely because its interface exists. It needs implementation, tests, and documented limitations.
