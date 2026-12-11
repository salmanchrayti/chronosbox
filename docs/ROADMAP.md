# Roadmap

## v0.1.0 — reviewable filesystem transactions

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
- [x] Durable crash-recovery journal (explicit recovery; not crash-atomic)
- [x] End-to-end tests on Linux, macOS, and Windows

## v0.2.0 — better review and performance

- [x] Unified text diffs (bounded UTF-8 text; binary/large-file fallback)
- [x] Linux copy-on-write reflink acceleration when supported (portable byte-copy fallback)
- [x] Root-level `.chronosignore` rules and bounded parallel hashing for large trees
- [x] Preserve regular-file and directory permission bits and modification times; document unsupported metadata

## v0.3.0 — operating-system enforcement

- [ ] Linux namespaces and mount isolation
- [ ] macOS sandbox integration
- [ ] Network policy
- [ ] OS-enforced process, filesystem, and network containment
- [ ] Structured JSON output for automation and agents

A feature is not complete merely because its interface exists. It needs implementation, tests, and documented limitations.
