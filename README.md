# ChronosBox

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.22 or newer" />
  <img src="https://img.shields.io/badge/License-MIT-yellow.svg?logo=opensourceinitiative&logoColor=white" alt="MIT License" />
  <img src="https://github.com/salmanchrayti/chronosbox/actions/workflows/ci.yml/badge.svg" alt="CI" />
</p>

**Git-like transactions for commands that change your filesystem.**

ChronosBox is a Go-first CLI for creating a separate working copy, reviewing filesystem changes, and applying or discarding those changes.

> **Early development:** this is not a security sandbox. It does not yet provide OS-enforced filesystem or network isolation, or protection from hostile commands. Process supervision is best-effort and has documented platform limits. Use only trusted code.

## 🧭 Design invariants

1. **No hard-link snapshots.** Writes to a staged file cannot mutate the source through a shared inode.
2. **Do not follow symlinks while walking.** Preserve symlinks as links and reject unsupported special files.
3. **Fail closed on unsupported filesystem objects.** Do not silently skip sockets, devices, or FIFOs.
4. **Make side effects explicit.** A filesystem copy is not a network, process, or OS sandbox.
5. **Review before apply.** Commit checks that the source still matches the transaction baseline before applying staged changes.

## 🧰 Current capabilities

| Capability | Status |
|---|---|
| Independent staging copy (no hard links) | Implemented |
| Symlink preservation / special-file rejection | Implemented |
| Deterministic file-level diff with SHA-256 | Implemented |
| Transaction workspace with baseline and worktree | Implemented |
| Source-conflict check before commit | Implemented |
| Commit rollback for ordinary returned errors | Implemented; not crash-atomic |
| Discard staged workspace | Implemented |
| Worktree command runner with optional clean environment | Implemented; not sandboxed |
| Process supervision | Unix process groups and Windows Job Objects; Windows has a brief post-start assignment race |
| OS isolation and network policy | Not implemented |

## 🔄 Transaction workflow

Start a transaction. The workspace must be a new directory outside the source tree:

```sh
chronos begin --source . --workspace ../my-project.chronos-tx
```

ChronosBox creates:
- `baseline/` — the source snapshot used for conflict detection.
- `worktree/` — the independent copy you edit or run trusted commands in.
- `transaction.json` — transaction source and lifecycle state.

Review staged changes:

```sh
chronos tx-diff --workspace ../my-project.chronos-tx
chronos tx-diff --workspace ../my-project.chronos-tx --json
```

Run a command directly inside the transaction worktree:

```sh
chronos run --workspace ../my-project.chronos-tx -- npm install
chronos run --workspace ../my-project.chronos-tx --clean-env -- ./build.sh
```

Everything after `--` is passed to the executable as command arguments; ChronosBox does not invoke a shell implicitly. The command's current working directory is the transaction's `worktree/`. By default it inherits the current environment. `--clean-env` retains only `PATH`, home-directory variables, temporary-directory variables, and essential Windows system variables. Standard input, output, and error are connected to the terminal.

Apply staged changes:

```sh
chronos commit --workspace ../my-project.chronos-tx
```

Commit is refused if the source tree has changed since the transaction began. Changes are applied path by path, with an in-process undo log for ordinary errors. This is **not crash-atomic**: power loss or process termination during application can leave a partially updated tree. Do not treat the undo log as a durable recovery journal.

Discard an active transaction without changing the source:

```sh
chronos rollback --workspace ../my-project.chronos-tx
```

Rollback removes the transaction workspace. A committed transaction cannot be rolled back by this command.

## 🛠️ Low-level commands

Create a standalone copy:

```sh
chronos snapshot --source . --dest ../chronosbox-stage
```

Compare two trees:

```sh
chronos diff --before . --after ../chronosbox-stage
chronos diff --before . --after ../chronosbox-stage --json
```

Diff reports added, modified, and deleted paths, SHA-256 hashes, permission changes, and symlink-target changes. Results are sorted by relative path. `.git` and `.chronosbox` control directories are excluded.

## 🧪 Development

Requirements: Go 1.22 or newer.

```sh
go test ./...
go vet ./...
```

## 🛡️ Security

Read [SECURITY.md](SECURITY.md) before use. The command runner does not prevent a process from accessing files outside the worktree, using the network, spawning background processes, or changing user/system state. `--clean-env` reduces inherited environment variables; it is not an isolation boundary. On Linux, macOS, and the listed BSD Unix targets, commands run in a fresh process group: interruption sends a graceful termination signal and then force-kills the group after a grace period. Windows uses a kill-on-close Job Object to terminate assigned descendants. Assignment happens immediately after process creation, so descendants spawned before assignment may escape. Processes that deliberately break away are outside the guarantee. Processes that deliberately escape their process group are not guaranteed to be stopped. Do not run hostile code with the expectation that ChronosBox contains it.

## 👤 Author

**Salman Chrayti** — [@salmanchrayti](https://github.com/salmanchrayti)

## ⚖️ License

MIT. See [LICENSE](LICENSE).
