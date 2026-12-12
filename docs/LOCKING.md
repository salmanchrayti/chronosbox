# Cooperative transaction locking

## Status

This document defines the locking contract to implement and test. It does not claim that the current transaction engine enforces these locks. Until the implementation is merged, concurrent ChronosBox processes must not commit or recover transactions against the same source tree.

## Goals

- Serialize cooperating ChronosBox operations that can read or mutate a transaction's source or workspace.
- Release locks automatically when a process exits or is terminated, including after a crash.
- Use operating-system advisory locks rather than lock-file existence as the ownership signal.
- Fail closed when a required lock cannot be acquired or the platform lock implementation is unavailable.
- Keep the existing source-conflict check; locking does not replace it.

## Lock domains

Two independent resources need coordination:

1. **Source tree:** all ChronosBox operations that snapshot a source or apply, restore, or recover source paths must acquire the same source lock.
2. **Transaction workspace:** operations that mutate transaction metadata, the journal, backups, or workspace lifecycle must acquire the same workspace lock.

A transaction operation that needs both locks must acquire them in a single global order: source lock first, workspace lock second. No code path may acquire them in the reverse order. This prevents deadlocks between cooperating processes.

Read-only inspection may remain unlocked only when it does not read files that can be concurrently replaced in a way that would produce an unsafe decision. Before exposing such a command as race-safe, its consistency behavior must be documented and tested.

## Lock identity and location

Lock identity must be derived from a canonical resource identity, not from a user-supplied spelling of a path. The implementation must resolve the source directory sufficiently to make ordinary relative/absolute aliases converge, and must reject a source that cannot be safely canonicalized.

Lock files must live outside both the source tree and transaction workspace so that snapshot, commit, rollback, and workspace deletion cannot remove the lock inode while it is held. The location must be stable for cooperating processes running as the same user, created with restrictive permissions, and must not be writable by untrusted users.

A lock file's existence or contents must never be interpreted as proof that a lock is held. The kernel lock is authoritative. Lock metadata, if written, is diagnostic only. Do not automatically break a lock based on a PID or age: PID reuse, namespaces, and clock changes make those heuristics unsafe.

## Platform behavior

Use native process-lifetime advisory locking on each supported platform. The lock must be released by the operating system when the owning process exits. The implementation must document whether locks are advisory and identify the filesystem types on which the guarantees are tested.

If a platform or filesystem cannot provide the required semantics, operations that require locking must return a clear error rather than silently falling back to an existence-only lock file.

## Required integration points

- Begin: hold the source lock while creating baseline and worktree copies.
- Commit: acquire source then workspace locks before checking the journal or source conflicts; hold both through source application, committed metadata, and journal cleanup.
- Recover: acquire source then workspace locks before reading recovery records; hold both through restoration/finalization and cleanup.
- Rollback: acquire the same locks before recovery checks and workspace removal. The lock location must remain valid even as the workspace is removed.
- Any future command that mutates source or workspace state must follow the same lock order and contract.

The implementation must avoid nested acquisition when one public operation calls another. Prefer internal helpers that explicitly accept an already-held lock set, or make lock acquisition re-entrant only within one process with a documented, tested mechanism. Do not rely on accidental re-entrancy of OS locks.

## Required tests

- Two processes cannot hold the same source lock simultaneously.
- Two processes cannot hold the same workspace lock simultaneously.
- Different source trees can be operated on concurrently.
- Relative and absolute spellings of the same source resolve to one lock.
- A symlink alias is either canonicalized to the same lock or rejected consistently.
- A process terminated while holding a lock releases it; a second process can then acquire it without stale-lock cleanup.
- Lock acquisition failure leaves source, journal, backups, and metadata unchanged.
- Begin, Commit, Recover, and Rollback are serialized against competing cooperating processes.
- Concurrent operations do not deadlock; all multi-lock paths obey source before workspace ordering.
- Run the tests on Linux, macOS, and Windows CI.

## Non-goals and limits

- Advisory locks do not stop editors, scripts, or other programs that ignore ChronosBox locks.
- Locks do not make commits crash-atomic and do not guarantee power-loss durability.
- Locks do not protect against a malicious process running as the same user that can modify lock storage or bypass the API.
- Network filesystems and unusual mount configurations are unsupported until their lock semantics are independently tested.

The source-conflict check remains necessary because external writers do not participate in the lock protocol. The README and recovery documentation must continue to state that external concurrent writers can race with ChronosBox.
