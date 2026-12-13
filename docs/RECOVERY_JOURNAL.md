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

Transaction metadata updates use a unique temporary file, flush its contents,
close it, and atomically rename it into place. The transaction workspace
directory is then flushed on platforms that support syncing directory handles
(POSIX builds). On Windows, directory-entry flushing is best-effort because
Go's portable file API does not expose an equivalent operation.

These are best-effort process-interruption guarantees. They do not provide
whole-tree atomic visibility, a filesystem lock, or uniform power-loss
durability. Journal and backup directory creation, and all source-tree directory
mutations, are not yet covered by a complete portable directory-flush protocol.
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

For an operation, `path` is a source-relative slash-separated path. Validation
uses this portable format rather than host-native path rules: rooted paths,
parent traversal, backslashes, drive-qualified paths, and NTFS alternate-data-
stream syntax are rejected on every operating system. `existed` records
whether the target existed before the operation. When true,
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

A terminal marker must be the final complete record. Duplicate terminal
markers, records after a terminal marker, duplicate operation paths, duplicate
backup references, protected control-directory paths, and inconsistent
operation/backup fields are rejected before recovery mutates the source tree.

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

The current journal reader accepts JSON records using the standard decoder
and does not enforce a separately versioned journal schema. It validates the
append-only state machine, terminal-marker placement, operation path uniqueness,
backup reference uniqueness, and protected path rules before recovery. It
ignores an unterminated final fragment, but does not provide checksums or
sequence numbers for complete records. The writer flushes the journal file and regular backup
files. Transaction metadata replacement additionally flushes the metadata
file and, on POSIX, its containing directory. Journal/backup directory entries
and source-tree directory mutations are not yet flushed consistently; Windows
metadata directory-entry durability remains best-effort. Deterministic interruption tests cover the commit protocol's
observable persistence transitions: journal creation, backup flush, operation
record flush, source mutation, committed marker, transaction metadata save, and
backup/journal cleanup. These tests model process interruption; they do not
simulate storage-controller lies, power loss, torn sectors, or directory-entry
durability on every filesystem.

These gaps must be addressed before strengthening the documented
durability or atomicity guarantees. Journal checksums/sequence numbers, strict
versioned schemas, and complete directory-entry durability across journal,
backup, and source mutations remain future work.
The interruption hooks are internal test seams and do not alter the public
transaction API. The journal reader and validator also have a Go fuzz target
(`FuzzReadAndValidateJournal`) for malformed and adversarial record streams.

## G1 durability hardening status

The current implementation additionally synchronizes the workspace directory
when the journal is first created, synchronizes the workspace after creating
the backup directory, synchronizes backup directory entries after recursively
flushing backup contents, and synchronizes the workspace directory after
backup/journal cleanup. Source parent directories are synchronized after
commit mutations and recovery/rollback restoration on platforms where the
platform helper supports directory synchronization. Metadata serialization
uses a write-all loop and rejects a zero-length short write before syncing and
replacing the metadata file.

These measures improve ordering and error detection; they are not proof of
power-loss durability on every filesystem or storage device. On Windows,
directory synchronization remains a documented no-op in this implementation,
so directory-entry durability is weaker than on POSIX platforms. The source
mutation and recovery paths still use path-based checks and operations rather
than descriptor-relative, race-free traversal. A concurrent non-cooperating
process may therefore create TOCTOU symlink races. G1 is not complete until
those remaining risks, the full failure-boundary matrix, and cross-platform
runtime behavior have been independently addressed and verified.

## G1.1 recovery preflight and parser hardening

Recovery now performs a read-only preflight across all journaled operations before
removing or restoring any source path. It verifies the source root, rejects
currently existing symlink/non-directory parent components, and verifies every
referenced backup directory and backup object exists and has a supported object
type. This prevents a missing later backup from being discovered only after an
earlier source target has already been removed. A missing source parent is
permitted during preflight because a prior commit operation may have removed it;
recovery recreates required parents during restoration.

The JSONL decoder rejects unknown fields and trailing JSON values in complete
records. The append writer is isolated behind a small internal file interface,
allowing deterministic tests for short writes, write errors, sync errors, and
close errors. These tests exercise the journal append boundary only; they are
not yet a complete injectable filesystem layer for metadata replacement,
backup creation, source mutation, rollback, directory sync, and cleanup.

Preflight and subsequent path-based mutation are not atomic with respect to a
hostile non-cooperating process. A process able to replace parent directories
between validation and use can still race the path-based implementation.
Descriptor-relative, no-follow mutation remains a required security task.

## G1.1 descriptor-confined commit and in-process rollback

The commit/apply path and its ordinary-error rollback now open the source
directory once as an `os.Root` and route source-tree mutations through that
handle. Target paths are validated in the portable journal format, parent
components are checked through the root, removals are performed without
following symlinks, and staged objects/backups are recreated relative to the
root. Directory permissions, modification times, and parent-directory syncs
also use the opened root wherever the platform helper supports them.

The in-process undo log stores source-relative paths rather than absolute
source paths. If a parent is replaced with a symlink during commit, a later
mutation or rollback cannot use that link to reach outside the opened source
root. If rollback cannot safely complete, the original error is retained and
the journal and backups are left available for explicit recovery.

The same platform limitation documented for recovery applies here: symlink
creation and modification-time updates use a descriptor-anchored implementation
on Linux when `/proc/self/fd` is available. On non-Linux platforms, or Linux
without `/proc`, those operations fall back to path-based calls after parent
validation and retain a residual TOCTOU window. Backup source reads and staged
workspace reads remain path-based; the transaction workspace is outside the
hostile-writer model. These changes do not provide whole-tree crash atomicity
or uniform power-loss durability.

Adversarial commit and in-process rollback tests have been added for parent
replacement. Their cross-platform runtime results must be taken from the
corresponding CI run; no platform guarantee should be inferred from a
cross-compile alone.

## G1.1 descriptor-confined recovery mutation

Recovery (`chronos recover` and automatic recovery) now mutates the source tree
through a Go `os.Root` opened once on the source directory, after confirming the
source root is a real directory and is the same file as the opened handle.
Removal of partially applied paths, directory creation, regular-file creation
(`O_EXCL`), permission changes, and directory flushes all resolve relative to
that handle. A symlink may not lead outside the root, so a non-cooperating
process that swaps a parent directory for a symlink after preflight cannot make
recovery delete or write outside the source tree. Before each operation every
parent component is also checked with `Lstat`, and a symlink or non-directory
parent aborts recovery with the journal and backups preserved.

Verified by `recovery_toctou_test.go` (parent swapped between preflight and use;
the first test fails against the previous path-based implementation) and
`sourceroot_test.go` (relative-symlink escape, no symlink-following during
tree removal, metadata fidelity, refusal to overwrite). Tests ran on Linux only.

Remaining limits, stated plainly:

- **Confinement, not exclusion.** A swap that lands between the per-operation
  `Lstat` check and the use can redirect an operation to another location
  *inside* the same source root; it cannot escape the root.
- **Symlink creation and modification times** are descriptor-anchored on Linux
  (through `/proc/self/fd`). On other platforms, or Linux without `/proc`, they
  fall back to path-based calls after the parent check, so those two operations
  keep a residual TOCTOU window. Windows runtime behavior of the new code has
  not been tested; only cross-compilation was checked.
- **Backup reads** remain path-based. The workspace is outside the hostile-writer
  model documented above.
- **Windows permissions:** Windows does not expose POSIX owner/group/other mode
  bits through Go's portable `os.FileMode` API. Recovery preserves the metadata
  that the platform API can represent; exact modes such as `0751` and `0750` are
  only asserted on platforms that support POSIX permission bits. Modification
  times are checked as instants, independent of their displayed local timezone.
- **The commit path (`applyChanges`) and in-process rollback are not yet
  converted.** They still use path-based mutation and keep the TOCTOU exposure
  described in the G1 status section. G1.1 is therefore not complete.
- Fault injection across backup, source mutation, rollback, directory-sync and
  cleanup boundaries is still open.
- The module's `go` directive is now 1.24 (required for `os.Root`).
