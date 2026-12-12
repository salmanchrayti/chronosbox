# Conflict detection and three-way merge policy

## Status

This document specifies the intended conflict model. It does not change the
current commit behavior and does not enable automatic merging. The current
implementation remains fail-closed: if the source differs from the transaction
baseline, `chronos commit` refuses to apply any staged changes.

The transaction package now exposes a read-only `PreviewConflicts` operation. It
classifies ours-only, theirs-only, identical, concurrent, and parent/descendant
structural changes while holding the existing cooperative source/workspace
locks. It does not write to the source, baseline, or worktree. The CLI does not
yet expose this API, and the preview is not an apply plan or a merge operation.

## The three trees

A transaction has three relevant snapshots:

- **Base (B):** the immutable `baseline/` captured by `chronos begin`.
- **Ours (W):** the transaction `worktree/`, containing staged user changes.
- **Theirs (S):** the current source tree at commit time, which may have been
  changed by another process since the transaction began.

All comparisons use the same scanner and ignore rules as the existing
snapshot diff. A path's identity is its normalized relative path. The current
entry equality includes object kind, permission bits, content hash, symlink
target, size, and modification time. The manifest format may provide a
canonical representation for future acceleration, but it must not weaken
validation or change comparison semantics.

## Conflict classification

For each path in the union of B, W, and S, compare the path's complete entry
(or absence) in all three trees:

| Condition | Classification | Proposed action |
|---|---|---|
| W equals B | Unchanged by this transaction | Preserve S; do not overwrite it. |
| S equals B | Changed only in W | Apply W to S. |
| W equals S | Both sides reached the same result | Treat as already satisfied; do not rewrite the path. |
| W differs from B and S differs from B and W differs from S | Concurrent change | Report a conflict; do not apply this path automatically. |

Equality is exact under the scanner's current entry semantics. In particular,
timestamp- or mode-only changes count as changes. A future policy may distinguish
metadata conflicts from content conflicts, but must do so explicitly and with
tests; it must not silently ignore them.

A path-level decision is not sufficient by itself for parent/child structural
changes. If one side replaces a directory with a file or symlink while the
other side changes a descendant, the entire overlapping path region is a
structural conflict. The planner must detect ancestor/descendant overlap before
producing an apply plan.

## Three-way text merge

Automatic merging is a later, opt-in capability for regular UTF-8 text files
only. It must not be inferred from the existing unified-diff renderer: that
renderer is for review and is not a merge algorithm.

A merge candidate is eligible only when all three entries exist, are regular
files, are valid UTF-8, contain no NUL bytes, and are within documented input
and computational limits. The initial implementation should use a
deterministic line-based three-way merge:

1. Compute edits from B to W and independently from B to S.
2. Combine edits whose base ranges do not overlap.
3. If both sides make identical edits to the same range, accept the edit once.
4. If edits overlap and are not identical, report a content conflict with the
   path and conflicting ranges; do not choose a side.
5. Preserve line-ending bytes and final-newline state. Do not normalize text.
6. If resource limits are exceeded or the input is not eligible, report a
   non-mergeable conflict rather than falling back to a lossy rewrite.

Binary files, symlinks, directories, type changes, permission-only changes,
timestamp-only changes, and delete/modify pairs are not text-merge candidates.
They use the path-level rules above or become conflicts.

## Planning and application invariants

- Build and validate the complete plan before mutating the source.
- A conflict anywhere aborts the whole plan; no partial merge is applied.
- Revalidate the source against the exact snapshot used to build the plan
  while holding the existing cooperative source and workspace locks.
- External writers that do not honor ChronosBox locks remain outside the
  serialization guarantee. The implementation must not claim to eliminate
  that race.
- Apply planned changes through the existing write-ahead journal and backup
  protocol. Never bypass recovery journaling for merged output.
- Keep the baseline immutable. Write merged results into a separate candidate
  area or the worktree only under a documented workflow; never destroy the
  user's staged version while resolving conflicts.
- On any validation or merge error, preserve the source and transaction
  workspace. Report conflicts deterministically, sorted by path.
- Do not mark the transaction committed until the durable committed marker
  and metadata transition have completed under the existing protocol.

## User-facing behavior

The current `commit` command remains strict and unchanged. A future preview
command should show, per path, whether a change is ours-only, theirs-only,
already identical, automatically mergeable, or conflicting. A future merge
operation must require explicit user invocation; it must never silently
rewrite the worktree or source during ordinary `commit`.

The JSON representation returned by `transaction.PreviewConflicts()` is
specified by [conflict-preview-v1.schema.json](../schemas/conflict-preview-v1.schema.json).
The stable CLI exit statuses and all published JSON contracts are documented
in [CLI_CONTRACT.md](CLI_CONTRACT.md). The preview remains a Go API only; no
CLI preview command or machine-readable conflict command is implied. Error
messages are for humans and must not be treated as a machine interface.

## Required tests before implementation is considered complete

- Ours-only, theirs-only, unchanged, and identical concurrent outcomes.
- Concurrent content, mode, timestamp, type, add/add, delete/modify, and
  modify/delete conflicts.
- Directory/file and parent/descendant structural conflicts.
- Non-overlapping text edits merge deterministically.
- Identical overlapping edits are accepted once.
- Different overlapping edits are rejected without changing either input.
- UTF-8, binary, NUL, oversized, invalid UTF-8, CRLF, and missing-final-newline
  cases.
- A source change between planning and application is detected.
- Any conflict leaves source, baseline, worktree, and recovery artifacts in
  a documented, retryable state.
- Successful application remains recoverable at every existing journal
  interruption boundary on Linux, macOS, and Windows.
