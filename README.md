<p align="center">
  <img src="assets/brand/chronosbox-mark.svg" alt="ChronosBox logo" width="160" />
</p>

<h1 align="center">ChronosBox</h1>

<p align="center">
  <strong>Git-like transactions for commands that change your filesystem.</strong>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.25%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.25 or newer" />
  <img src="https://img.shields.io/badge/License-MIT-yellow.svg?logo=opensourceinitiative&logoColor=white" alt="MIT License" />
  <img src="https://github.com/salmanchrayti/chronosbox/actions/workflows/ci.yml/badge.svg" alt="CI" />
  <a href="https://gitdiagram.com/salmanchrayti/chronosbox?utm_source=readme&utm_medium=badge"><img src="https://gitdiagram.com/diagram-badge.svg" alt="View interactive ChronosBox architecture diagram" /></a>
</p>

ChronosBox is a Go-first CLI for creating a separate working copy, reviewing filesystem changes, and applying or discarding those changes.

> **Early development:** this is not a security sandbox. It does not yet provide OS-enforced filesystem or network isolation, or protection from hostile commands. Process supervision is best-effort and has documented platform limits. Use only trusted code.

## Demo — Real Windows Run

The following screenshots document a real ChronosBox transaction on Windows: starting a transaction, reviewing filesystem changes, and committing the result.

**1. Start a transaction**

![ChronosBox transaction started](assets/screenshots/01-begin.jpeg)

**2. Review filesystem changes**

![ChronosBox filesystem diff](assets/screenshots/02-diff.jpeg)

**3. Commit the transaction**

![ChronosBox transaction committed](assets/screenshots/03-commit.jpeg)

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
| Copy-on-write acceleration | Linux reflink (`FICLONE`) when supported; safe byte-copy fallback elsewhere |
| Ignore rules | Root-level `.chronosignore` patterns shared by copy and diff |
| Large-tree diff performance | Bounded parallel SHA-256 hashing (up to 8 workers) |
| File and directory permissions and modification times | Preserved in snapshots, diffs, commit, and recovery |
| Symlink preservation / special-file rejection | Implemented; symlink timestamps are not changed |
| Deterministic file-level diff with SHA-256 and modification-time detection | Implemented |
| Unified text patches | Implemented for bounded UTF-8 text files; binary/large files fall back to metadata and hashes |
| Transaction workspace with baseline and worktree | Implemented |
| Source-conflict check before commit | Implemented |
| Durable commit recovery journal | Implemented; manual recovery, not crash-atomic |
| Discard staged workspace | Implemented |
| Worktree command runner with optional clean environment | Implemented; not sandboxed |
| Process supervision | Unix process groups and Windows Job Objects; Windows has a brief post-start assignment race |
| OS isolation and network policy | Not implemented |

## 🏗️ Architecture

The diagram below summarizes the current project structure and the main relationships between its components. The Linux isolation area is shown as a prototype and should not be interpreted as a completed OS-enforced security boundary.

<p align="center">
  <img src="assets/diagrams/chronosbox-architecture.png" alt="ChronosBox architecture diagram" width="100%" />
</p>

Explore the interactive version: [ChronosBox on GitDiagram](https://gitdiagram.com/salmanchrayti/chronosbox?utm_source=readme&utm_medium=badge).

## 🔄 Transaction workflow

Start a transaction. The workspace must be a new directory outside the source tree:

```sh
chronos begin --source . --workspace ../my-project.chronos-tx
```

ChronosBox creates:
- `baseline/` — the source snapshot used for conflict detection.
- `worktree/` — the independent copy you edit or run trusted commands in.
- `transaction.json` — versioned transaction metadata, including a stable ID, source, lifecycle state, and UTC lifecycle timestamps. See [the metadata format](docs/TRANSACTION_FORMAT.md).

Review staged changes:

```sh
chronos tx-diff --workspace ../my-project.chronos-tx
chronos tx-diff --workspace ../my-project.chronos-tx --json
chronos tx-diff --workspace ../my-project.chronos-tx --unified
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

Commit is refused if the source tree has changed since the transaction began. Before each source mutation, ChronosBox stores the original path under `recovery-backups/` and appends a flushed operation record to `recovery.jsonl`. A durable commit marker distinguishes a completed commit from an interrupted one.

If the process stops during commit, keep the workspace intact and run:

```sh
chronos recover --workspace ../my-project.chronos-tx
```

Without a committed marker, recovery restores the recorded paths in reverse order. If the committed marker exists, recovery finalizes the transaction metadata instead. Recovery is repeatable if it is interrupted while restoring.

This is still **not crash-atomic**: the source may be partially updated until recovery is run. The journal and regular backup files are flushed, but directory-entry durability is not guaranteed uniformly across operating systems and filesystems, so this is not a guarantee against sudden power loss or storage failure. The source-conflict check is not a lock; concurrent external writers can still race with commit or recovery. Keep independent backups and preserve the transaction workspace until recovery or commit has completed.

Discard an active transaction without changing the source:

```sh
chronos rollback --workspace ../my-project.chronos-tx
```

Rollback removes the transaction workspace. If a commit journal is pending, it first attempts recovery; a committed transaction cannot be rolled back by this command.

## 🛠️ Low-level commands

Create a standalone copy:

```sh
chronos snapshot --source . --dest ../chronosbox-stage
```

Compare two trees:

```sh
chronos diff --before . --after ../chronosbox-stage
chronos diff --before . --after ../chronosbox-stage --json
chronos diff --before . --after ../chronosbox-stage --unified
```

On Linux, regular files are cloned with the filesystem `FICLONE` reflink ioctl when the source filesystem supports it; this is copy-on-write, not a hard link. Unsupported filesystems fall back to a normal independent byte copy. Other operating systems currently use the portable byte-copy path. A clone failure never leaves a partial destination that is treated as a completed copy.

Snapshots and commits preserve regular-file and directory permission bits and modification times. Diffs report timestamp-only changes as modifications. Directory timestamps are restored after their children are copied or committed. Results are sorted by relative path. `.git` and `.chronosbox` control directories are excluded. With `--unified`, regular UTF-8 text changes also show a unified patch. Binary files, invalid UTF-8, files over 1 MiB, and inputs whose line-diff matrix would exceed the work limit retain the ordinary path/hash summary instead. This bounded implementation avoids unbounded memory and CPU use; it currently emits a whole-file hunk rather than context-trimmed hunks.

## 🧹 Ignore rules and large trees

A root-level `.chronosignore` file can keep generated or irrelevant paths out of snapshots and diffs:

```gitignore
# Build outputs and temporary files
/build/
*.tmp
!important.tmp
.cache/
```

Rules are applied in order; the last matching rule wins. Supported syntax is blank lines, `#` comments, `!` negation, `*`, `?`, and `**`. A leading slash anchors a pattern to the tree root, a pattern containing a slash is root-relative, a pattern without a slash matches a basename at any depth, and a trailing slash matches directories. The root `.chronosignore` file itself is retained and included in diffs. The before-tree's rules are used consistently on both sides of a comparison. Negation cannot re-include a child beneath an excluded directory because ignored directories are pruned; nested ignore files and character classes are not supported. The built-in `.git` and `.chronosbox` exclusions cannot be overridden.

For large trees, regular-file hashes are computed with a bounded worker pool (up to eight workers), rather than opening a goroutine for every file. Paths and final changes remain deterministically sorted.

## 📄 Machine-readable contracts

Versioned JSON schemas and the stable CLI exit-status contract are documented in [docs/CLI_CONTRACT.md](docs/CLI_CONTRACT.md).

## 🧪 Development

Requirements: Go 1.25 or newer (the minimum version declared by `go.mod`).

```sh
go test ./...
go vet ./...
```

## 🛡️ Security

Read [SECURITY.md](SECURITY.md) before use. The command runner does not prevent a process from accessing files outside the worktree, using the network, spawning background processes, or changing user/system state. `--clean-env` reduces inherited environment variables; it is not an isolation boundary. On Linux, macOS, and the listed BSD Unix targets, commands run in a fresh process group: interruption sends a graceful termination signal and then force-kills the group after a grace period. Windows uses a kill-on-close Job Object to terminate assigned descendants. Assignment happens immediately after process creation, so descendants spawned before assignment may escape. Processes that deliberately break away are outside the guarantee. Processes that deliberately escape their process group are not guaranteed to be stopped. Do not run hostile code with the expectation that ChronosBox contains it.

## 👤 Creator and Maintainer

**Created and maintained by Salman Chrayti** — [@salmanchrayti](https://github.com/salmanchrayti).

## ⚖️ License

MIT. See [LICENSE](LICENSE).
