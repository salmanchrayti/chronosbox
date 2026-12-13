# Isolation status

## Current status

**No operating-system sandbox is implemented.** ChronosBox's command runner sets the working directory to the transaction worktree, but child processes retain the caller's operating-system permissions.

| Control | Current status | Meaning |
|---|---|---|
| Working directory | Implemented | Sets the child's current directory only |
| Clean environment | Optional | Filters inherited variables; not a security boundary |
| Unix process groups | Implemented | Best-effort cancellation; detached descendants may escape |
| Windows Job Objects | Implemented | Kill-on-close supervision with a documented post-start assignment race |
| Filesystem confinement | Not implemented | Commands may access paths outside the worktree |
| Network confinement | Not implemented | Commands may use network access available to the caller |
| Credential isolation | Not implemented | Credentials and inherited handles may remain accessible |
| Resource quotas | Not implemented | No sandbox-level CPU or memory quota is enforced |

## Planned platform strategy

The implementation is staged. Linux is the first target for OS-enforced isolation. macOS and Windows support will be designed and validated separately; no cross-platform guarantee is inferred from the Linux implementation.

Candidate Linux controls include user, mount, PID, and network namespaces; Landlock; seccomp; and cgroups or rlimits where available. These are design candidates, not implemented features or guaranteed controls. Availability depends on kernel configuration, distribution policy, container restrictions, and runtime privileges.

macOS and Windows mechanisms require their own feasibility checks, threat analysis, and adversarial test suites before implementation decisions are finalized.

## Guarantee labels

Future run results should report each dimension independently:
- strong: the control was enforced and its required tests pass on this platform/configuration.
- partial: some restrictions are enforced, but a documented escape path or unavailable control remains.
- none: no effective restriction is enforced for that dimension.

A request for a guarantee stronger than the host can provide must fail before the target command starts. The CLI must never silently downgrade the requested isolation level.

## Acceptance requirements

A platform is not marked isolated until:
- The effective policy is observable and recorded.
- The command is launched only after required controls are installed.
- Escape tests cover filesystem, network, credentials, process descendants, and resource limits.
- Unsupported capabilities produce a clear pre-execution error when required.
- Documentation lists tested OS versions and known limitations.
