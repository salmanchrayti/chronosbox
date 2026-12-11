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
| Deterministic file-level diff with SHA-256 | Initial implementation |
| Interactive commit and rollback | Planned |
| OS-level isolation / network namespace | Not implemented |
| Native CoW snapshots | Not implemented |

## Available command

Build and create a separate filesystem copy:

```sh
go run ./cmd/chronos snapshot --source . --dest ../chronosbox-stage
```

The destination must not already exist. The copy excludes Git metadata and ChronosBox's own state directory. This command does not execute the staged project.

Compare the original and staged trees:

```sh
 go run ./cmd/chronos diff --before . --after ../chronosbox-stage
```

Add `--json` for structured output. The diff reports added, modified, and deleted paths, file SHA-256 values, permission changes, and symlink target changes. Results are sorted by relative path. `.git` and `.chronosbox` are excluded.

## Available commands

```sh
chronos run -- npm install some-package
chronos diff
chronos commit
chronos rollback
```

These transaction commands are not implemented yet. Until OS isolation is implemented and audited, treat any future command execution as trusted code only; a filesystem copy does not imply network or process isolation.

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
