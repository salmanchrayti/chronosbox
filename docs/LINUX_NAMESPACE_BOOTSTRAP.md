# Linux namespace bootstrap prototype

## Status

The first re-exec bootstrap experiment is implemented in `internal/isolation`. It is a diagnostic primitive only and is not connected to `chronos run`.

## What it does

On Linux, `isolation.Probe` starts a fresh copy of the current executable with unprivileged user, mount, and PID namespaces requested. The child receives an explicit one-entry UID/GID mapping, makes mount propagation recursively private, and reports its namespace identities. The parent verifies that all three namespace identities differ from its own.

The helper accepts no workload command and cannot launch user-supplied code. If the host policy prevents namespace creation or setup, the probe returns `Available=false` with a reason. Non-Linux platforms report that this Linux-specific capability is unavailable.

CI runs the focused test on Ubuntu 22.04 and 24.04. A host-policy restriction is an expected unsupported result, not a false claim of isolation.

## Security boundary

This prototype does **not** provide filesystem confinement. The child still sees the host filesystem; no mount tree is constructed, no Landlock rules are installed, and no network, credential, or resource restrictions are applied. The helper does not execute a workload and must not be described as a sandbox.

The production command runner remains unchanged and explicitly unsandboxed. The next implementation must build a restricted filesystem view, detect and enforce the required Landlock ABI, and add adversarial tests before any workload can be launched inside an isolation mode.
