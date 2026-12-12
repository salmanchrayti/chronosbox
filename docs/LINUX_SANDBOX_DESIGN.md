# Linux sandbox bootstrap design

## Scope

This document defines the first implementation boundary for Linux isolation. The existing command runner remains unchanged until the bootstrap and its adversarial tests are complete.

The initial prototype is a Linux-only, re-executed child process. It must not call unshare(2) in the already-running Go process: Go runtime threads make in-process namespace transitions unsafe. Namespace creation is requested at child creation, and setup happens in the fresh child before the target command is started.

## Required startup sequence

1. Resolve and validate the transaction worktree as a real directory before creating the child.
2. Start a dedicated copy of the Chronos executable with user, mount, and PID namespaces requested through Linux process attributes.
3. Install explicit UID/GID mappings; deny startup if mapping or namespace creation fails.
4. Make mount propagation private before any mount operation.
5. Construct a minimal temporary root and bind-mount only explicitly permitted paths into it.
6. Apply Landlock restrictions after the filesystem view is constructed and before the target process starts. An experimental directory-only Landlock primitive now exists ([implementation and test limits](LINUX_LANDLOCK_PROTOTYPE.md)); it is not yet wired into a workload launcher.
7. Apply a tested seccomp policy only after syscall compatibility has been measured; it is not part of the first prototype.
8. Execute the target command only after every required control reports success.

Any setup error must terminate the helper and return an error to the parent. There is no fallback to the unsandboxed runner when isolation is requested.

## Filesystem policy

The first policy is intentionally narrow: the transaction worktree is writable; runtime dependencies needed to execute the requested program are read-only and explicitly enumerated. Host home directories, credential stores, SSH agents, container sockets, arbitrary /proc views, and the host root must not be exposed by default.

Path handling must reject symlink escapes and must not rely on string-prefix checks. Bind mounts must be established from validated file descriptors or otherwise protected against path replacement races. Landlock rules must be applied to the final in-namespace paths.

The prototype must prove that absolute-path access, parent traversal, and symlink escapes cannot read or modify representative host files outside the allowlist.

## Capability detection

Namespace availability is tested at runtime, not inferred from the distribution name or kernel version. Landlock ABI is queried with the kernel version operation and the required ABI level is checked explicitly. The current prototype requires ABI 2 or newer for thread-synchronized enforcement and uses openat2 with symlink resolution disabled for the allowlisted directory. A capability probe is diagnostic; only successful installation of the actual restrictions counts as enforcement.

The hosted-runner probe documented in LINUX_ISOLATION_PROBE.md shows that namespace availability differs between runner images. Therefore a host without required capabilities must fail before the target command starts.

## Test gates before runner integration

- Re-exec helper starts and reports setup errors deterministically.
- User, mount, and PID namespaces are verified from inside the child.
- Mount propagation is private and the host mount table is unchanged.
- Worktree writes succeed; writes outside the allowlist fail. The directory-only Landlock prototype has focused tests for direct paths, parent traversal, and symlink targets.
- Absolute paths, parent traversal, symlinks, and symlink replacement races fail closed.
- Representative home, SSH, runtime socket, and host configuration paths are inaccessible.
- Descendant processes are contained and cancellation terminates the namespace process tree.
- Tests distinguish unavailable capabilities from successfully enforced controls.
- Linux CI covers a runner with namespace support and a runner without it; the latter must report unsupported and must never execute the target command.

## Non-goals of this first prototype

Network isolation, credential forwarding, seccomp, cgroup quotas, and a stable cross-platform isolation API are not claimed by this design. They require separate policy and adversarial test work.

Until all required tests pass, chronos run remains explicitly unsandboxed and no strong-isolation guarantee may be advertised.
