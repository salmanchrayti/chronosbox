# Security policy

ChronosBox is experimental. The current staging-copy design is **not a sandbox** and must not be used to contain untrusted code.

## Threat model boundaries

A copied working tree can reduce accidental damage to files in the source tree, but it does not prevent a child process from accessing the network, reading files outside the staged directory when OS permissions allow it, modifying files through absolute paths, spawning background processes, changing user or system state, or accessing inherited handles and credentials.

Environment-variable filtering alone is not a security boundary. A robust implementation needs OS-enforced filesystem, process, network, and credential restrictions.

## Copy-on-write snapshot behavior\n\nOn Linux, ChronosBox may use the filesystem reflink (`FICLONE`) operation to create a copy-on-write clone of a regular file. Reflinks are not hard links: later writes are expected to diverge through the filesystem copy-on-write mechanism. If the filesystem does not support reflinks, ChronosBox removes the incomplete clone destination and falls back to a normal byte copy. Other platforms currently use the byte-copy implementation. This is a performance optimization, not a security boundary; it does not provide isolation from processes with access to the source or destination paths.\n\n## Reporting

Please do not publish exploitable vulnerabilities or sensitive data in public issues. Contact the maintainer through the GitHub profile: https://github.com/salmanchrayti

## Safe use

Use only trusted commands in the prototype. Run with least privilege, in a disposable checkout or VM, and keep backups of important data.

## Transaction commit limitations

The transaction manager compares the source tree with its baseline before applying staged changes and refuses a commit when it detects a difference. This check is not a filesystem lock: another process can still change files between the check and application.

Commit applies paths individually. Before each mutation, it copies the original path into the transaction workspace and appends a flushed record to `recovery.jsonl`. If the process terminates before a committed marker is recorded, `chronos recover --workspace DIR` restores recorded paths in reverse order. If a committed marker is present, recovery finalizes transaction metadata. Recovery can be retried if interrupted.

This is not crash-atomic: the source can remain partially changed until recovery is run. Journal records and regular backup files are flushed, but directory-entry durability is not guaranteed uniformly across operating systems and filesystems. Do not interpret this as protection against power loss, failing storage, corrupted backups, or all filesystem failure modes. The source-conflict check is not a lock, so concurrent external writers can race with commit and recovery. Preserve the workspace and independent backups until the transaction is settled.

The diff intentionally excludes `.git` and `.chronosbox`. Commit also refuses to replace or delete a directory containing either protected control directory. The transaction manager preserves permission bits and modification times for regular files and directories. It does not preserve ownership, ACLs, extended attributes, creation/birth times, access times, or symlink timestamps. Filesystem timestamp precision varies by platform and filesystem.


## Command runner limitations

The command runner sets the child process working directory to the transaction worktree, but does not restrict filesystem access. Commands run with the caller's OS privileges and can read or modify files outside the worktree, access the network, and start background or descendant processes. On Linux, macOS, and supported BSD Unix targets, the runner starts commands in a new process group and sends a graceful termination signal followed by a force-kill after a grace period when canceled. This does not contain descendants that deliberately detach or move to another process group. On Windows, the command is assigned to a kill-on-close Job Object immediately after process creation; cancellation terminates the job, and closing the job also terminates remaining assigned descendants. There is a brief race before assignment in which a very early-spawned descendant may escape; breakaway processes are not contained. This mechanism is not a security boundary.

By default the child inherits the caller's environment. The optional `--clean-env` mode retains a small cross-platform allowlist (PATH, home, temporary-directory, and essential Windows system variables). This is convenience hardening only, not a security boundary: executables and scripts can still access other resources available to the user.
