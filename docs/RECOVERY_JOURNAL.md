# Recovery journal states and invariants

This document describes the recovery protocol implemented by the current
transaction engine. It is a specification of the existing behavior, not a
claim that commits are atomic or that every storage failure is recoverable.
The journal is stored in the transaction workspace as `recovery.jsonl`.

## Scope and guarantees

A commit applies filesystem paths one at a time. Before each source mutation,
ChronosBox copies the current object (when it exists) into the workspace backup
area, flushes regular backup files, and appends a newline-terminated operation
record to the journal. The journal file is flushed before the corresponding
source mutation begins.

If no durable `committed` record exists, recovery attempts to restore the
source paths recorded in the journal, in reverse operation order. If a
`committed` record exists, recovery treats the source update as committed and
finishes saving transaction metadata. Recovery can be retried after an
interruption because backups are copied rather than moved and each restore
replaces the target with the saved pre-operation object.

These are best-effort process-interruption guarantees. They do not provide
whole-tree atomic visibility, a filesystem lock, or uniform power-loss
durability. Directory-entry durability and directory-handle flushing are not
guaranteed consistently across supported operating systems and filesystems.
Storage corruption, lost or damaged backups, external concurrent writers, and
hostile modification of a workspace are outside the guarantee.

## Persistent artifacts

- `transaction.json` identifies the transaction, its source directory, and
  lifecycle state (`active` or `committed`).
- `recovery.jsonl` is an append-only sequence of JSON records for one
  in-progress commit or its recovery.
- `recovery-backups/` contains copies of original source objects. Backup names
  are generated as zero-padded operation indexes; the journal stores paths
  relative to this directory.
- `baseline/` and `worktree/` remain the transaction's comparison and staged
  trees. Recovery does not reconstruct either tree.

The workspace must be retained until commit or recovery has finished. Removing
it while a journal is pending removes the only recorded backups.

## Journal record format

Each line is one JSON object:

- Operation: `{"type":"operation","path":"relative/path","backup":"recovery-backups/000000","existed":true}`
- Commit marker: `{"type":"committed"}`
- Rollback marker: `{"type":"rolled_back"}`

For an operation, `path` is a source-relative slash-separated path.
`existed` records whether the target existed before the operation. When true,
`backup` names the saved original object. When false, recovery removes the
partially applied target and does not restore an object. Marker records have
no path or backup fields.

Only newline-terminated records are considered complete. A final fragment
without a newline is ignored as an interrupted append. A malformed complete
record, unknown record type, or unsafe path/backup causes recovery to stop with
an error rather than guessing. The journal is not a general-purpose interchange
format; callers must not synthesize or edit records.

## State model

The state is derived from the journal contents and transaction metadata; there
is no separate persisted state field in the journal header.

| State | Durable evidence | Required behavior |
|---|---|---|
| No pending commit | No `recovery.jsonl` | No journal recovery is required. |
| Prepared | Journal exists; no complete operation or terminal marker | Source has not been changed by a journaled operation. Recovery records rollback completion and cleans up. |
| Applying | One or more operation records; no terminal marker | Commit may have changed some source paths. Recovery restores recorded paths in reverse order. |
| Committed, metadata pending | A `committed` record exists | Do not undo source changes. Save transaction metadata as `committed`, then clean up. |
| Rolled back, cleanup pending | A `rolled_back` record exists and no `committed` record exists | Source restoration has completed; clean up the journal and backups. |
| Recovery blocked | Journal cannot be parsed or a record/path/backup fails validation | Stop without deleting evidence. Preserve the workspace for inspection and retry after the underlying issue is resolved. |

If both terminal markers are present, the current reader gives precedence to
`committed`. Writers must therefore never append `committed` after
`rolled_back`, or `rolled_back` after `committed`.

## Write ordering and invariants

The current commit path follows this ordering for each changed path:

1. Validate the source-relative target and protected control-directory rules.
2. If the target exists, copy the complete original object into its numbered
   backup location. A backup is a copy; the source remains in place.
3. Flush regular backup files before referring to them from the journal.
4. Append one complete operation record and call `Sync` on the journal.
5. Only after the journal append succeeds, mutate the source path.
6. After all path operations and deferred directory mode/timestamp updates
   succeed, append and flush the `committed` marker.
7. Save `transaction.json` with state `committed`.
8. Remove the journal and backup directory.

The invariants are:

- **Write-ahead:** no source mutation for an operation may begin before its
  operation record has been successfully appended and flushed.
- **Backup-before-reference:** an operation record with `existed: true` may
  be written only after its backup is complete and its regular files have been
  flushed.
- **Reverse restoration:** operations are undone in reverse journal order so
  overlapping parent/child changes restore correctly.
- **Repeatable restore:** recovery copies from backups and does not consume
  them; an interrupted restore can be attempted again.
- **Commit decision:** the durable `committed` marker is the decision point.
  Once present, recovery finalizes metadata instead of undoing source changes.
- **Evidence preservation:** parse, validation, or restore failures must not
  trigger journal/backup cleanup.
- **Protected paths:** recovery must reject paths that address `.git` or
  `.chronosbox` components and must validate target parents and backup paths
  before touching them.
- **No inferred atomicity:** a pending journal means the source may be
  partially updated until recovery completes.

## Interruption and recovery behavior

| Interruption point | Expected recovery action |
|---|---|
| Before journal creation | No source operation from this commit has run; no recovery journal exists. |
| After journal creation, before an operation record | No corresponding source mutation has run; clean up the empty journal/backups. |
| During backup creation or before its operation record | The source target has not been mutated for that operation. Ignore the unreferenced/incomplete backup while restoring earlier journaled operations. |
| After operation record, before source mutation | Restore the original object (or remove the target if it did not previously exist); this is safe even if the mutation never started. |
| During or after source mutation, before the next operation record | Restore this operation and all earlier operations in reverse order. |
| During deferred directory metadata updates | Restore the recorded directory objects and earlier operations in reverse order. |
| After all mutations, before a complete committed marker | Treat as uncommitted and restore the source. A torn final marker is ignored. |
| After the committed marker, before metadata save | Keep source changes and save committed metadata. |
| After metadata save, before cleanup | Keep source changes and retry cleanup. |
| During rollback/recovery | Preserve backups and journal until a terminal rollback marker is flushed; rerunning recovery repeats the reverse restoration. |
| After the rollback marker, before cleanup | Source restoration is complete; retry cleanup only. |

A complete malformed line is not treated like a torn final fragment. Recovery
must stop and preserve the workspace so an operator can investigate it.

## Operational rules

- Run `chronos recover --workspace DIR` for a workspace with a pending journal
  before attempting another commit.
- Do not delete, rename, or hand-edit `recovery.jsonl` or
  `recovery-backups/` while recovery is pending.
- `Begin`, `Commit`, `Recover`, and `Rollback` acquire cooperative OS advisory
  locks in source-before-workspace order. Workspace-only operations (`Open`,
  `Diff`, and `Run`) acquire the workspace lock.
- These locks coordinate cooperating ChronosBox processes only. External
  programs that ignore the lock protocol can still modify the source tree.
- Keep an independent backup of important source data. The journal is not a
  substitute for backups or a guarantee against power loss or storage failure.

## Known implementation gaps

The current journal reader accepts JSON records using the standard decoder and
does not enforce a separately versioned journal schema. It ignores an
unterminated final fragment, but does not provide checksums or sequence numbers
for complete records. The writer flushes the journal file and regular backup
files, but does not guarantee durable directory-entry updates on every
platform. Deterministic interruption tests cover the commit protocol's
observable persistence transitions: journal creation, backup flush, operation
record flush, source mutation, committed marker, transaction metadata save, and
backup/journal cleanup. These tests model process interruption; they do not
simulate storage-controller lies, power loss, torn sectors, or directory-entry
durability on every filesystem.

These gaps must be addressed before strengthening the documented
durability or atomicity guarantees. Journal checksums/sequence numbers, strict
versioned schemas, and portable directory-entry durability remain future work.
The interruption hooks are internal test seams and do not alter the public
transaction API.
