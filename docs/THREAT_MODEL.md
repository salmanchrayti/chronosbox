# Threat model

## Status
This document describes the current prototype and the security properties required by planned isolation work. It does not claim that ChronosBox currently contains untrusted commands.

## Assets to protect
- Files outside the transaction worktree, especially the source project and user data.
- Credentials, authentication sockets, environment secrets, and user configuration.
- Network-reachable services and data accessible to the invoking user.
- Integrity of the transaction workspace, recovery journal, and commit decision.

## Adversaries and failure scenarios
- A buggy command that writes to an absolute path or traverses outside the worktree.
- A malicious build script or dependency install hook.
- A compromised automation tool that runs destructive commands or attempts to disclose credentials.
- A command that spawns background descendants, consumes excessive resources, or attempts to bypass process supervision.
- Unexpected process termination during commit or recovery.

## Current security posture
ChronosBox currently creates an independent staging copy and runs commands with the caller's OS privileges. Setting the working directory to the worktree does not restrict filesystem access. The runner does not currently enforce filesystem, network, credential, or resource isolation.

The transaction journal supports explicit recovery after an interrupted commit, but commit is not crash-atomic. The source can be partially updated until recovery completes. The source conflict check is not a lock and does not eliminate races with external writers.

Copy-on-write reflinks, clean-environment mode, and process supervision are useful implementation features, not security boundaries.

## Out of scope
- Kernel, hypervisor, firmware, or hardware side-channel vulnerabilities.
- A hostile actor with host root or administrator privileges.
- Denial of service against resources explicitly granted by policy.
- Data intentionally exposed through allowed paths, environment variables, network destinations, or inherited handles.
- Vulnerabilities in the host OS or trusted host services.

## Security requirements for future isolation
1. Apply an explicit, inspectable policy before executing the target command.
2. Deny access by default outside declared readable and writable paths.
3. Default to no network access unless a separately tested policy enables it.
4. Restrict process creation and resource consumption where the OS supports it.
5. Fail closed when a requested isolation level cannot be enforced.
6. Report the effective isolation level and any unavailable controls.
7. Test filesystem, network, credential, process, and resource escape attempts.
8. Avoid describing a platform or mode as strongly isolated until tests demonstrate the stated guarantees.

## Required adversarial test categories
- Absolute-path reads and writes outside the worktree.
- Parent traversal and symlink escape attempts, including symlink replacement races.
- Reads of representative credential and host configuration paths.
- TCP, UDP, and DNS access when network access is disabled.
- Access to inherited sockets and host control sockets where applicable.
- Descendant processes, daemonization, process-group escape, and resource exhaustion.
- Attempts to use debugging or tracing interfaces to inspect host processes.

Tests must distinguish a control that is unavailable from a control that was successfully enforced.

## Transaction recovery race limitations

Transaction recovery validates journal paths and checks parent components with
path-based filesystem operations. Cooperative locks prevent conflicting
ChronosBox operations, but they do not stop a non-cooperating process from
replacing a checked directory with a symlink between validation and use.
Accordingly, current recovery must not be described as race-free against a
concurrent hostile local process. Descriptor-relative traversal with
no-follow semantics remains required before making that stronger claim.

## G1.1 recovery preflight status

Recovery now validates all journal-referenced backups and currently existing
source parent components before the first source mutation. This closes the
specific failure mode where a missing later backup could be discovered only
after an earlier target had already been removed. The check is read-only and
rejects observed symlink parents, but it is still path-based. It does not close
the validation/use race against a concurrent non-cooperating local process;
Linux descriptor-relative traversal and platform-specific equivalents remain
necessary before claiming race-free containment.
