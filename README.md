# ChronosBox

**Git-like transactions for commands that change your filesystem.**

ChronosBox is a Go-first CLI intended to run commands in a separate working copy, compare the result with the original tree, and let users review changes before applying them.

> **Early development:** this repository is an initial foundation, not a security boundary. The current prototype provides a filesystem staging primitive only. It does not yet provide OS-level sandboxing, network isolation, process containment, or an atomic commit into the original tree. Do not run hostile code with the expectation that this prototype contains it.

## Design invariants

1. **No hard-link snapshots.** A write to a staged file must never mutate the source through a shared inode.
2. **Do not follow symlinks while walking.** Preserve symlinks as links and reject special files the implementation cannot safely reproduce.
3. **Fail closed on unsupported filesystem objects.** Never silently skip sockets, devices, or FIFOs.
4. **Make side effects explicit.** A filesystem copy is not a network, process, or OS sandbox.
5. **Review before apply.** A future commit operation must validate paths and apply changes with recoverable semantics.

## Current status

| Capability | Status |
|---|---|
| Go module and repository layout | Present |
| Independent staging copy (no hard links) | Initial implementation |
| Symlink preservation / special-file rejection | Initial implementation |
| Deterministic file-level diff | Planned |
| Interactive commit and rollback | Planned |
| OS-level isolation / network namespace | Not implemented |
| Native CoW snapshots | Not implemented |

## Planned CLI

```sh
chronos run -- npm install some-package
chronos diff
chronos commit
chronos rollback
```

Until OS isolation is implemented and audited, treat commands as trusted code only. A future run command will not imply network or process isolation.

## Development

Requirements: Go 1.22 or newer.

```sh
go test ./...
go vet ./...
```

## Project layout

- cmd/chronos/ — CLI entry point
- internal/snapshot/ — filesystem copy and comparison
- internal/transaction/ — transaction lifecycle
- internal/sandbox/ — execution policy and future OS isolation
- docs/ — security model and roadmap

## Security

Read SECURITY.md before using the prototype. Please report vulnerabilities privately as described there; do not include secrets or exploit payloads in public issues.

## Author

**Salman Chrayti** — [@salmanchrayti](https://github.com/salmanchrayti)

## License

MIT. See LICENSE.
