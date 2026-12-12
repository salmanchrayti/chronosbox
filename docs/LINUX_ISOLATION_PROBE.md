# Linux isolation capability probe

## Purpose

The CI probe checks whether unprivileged Linux user namespaces can be created on the hosted Ubuntu runners, and whether they can be combined with mount and PID namespaces. It runs on Ubuntu 22.04 and 24.04.

The probe is diagnostic. A restricted runner is reported as `UNAVAILABLE`; that result does not fail CI. This lets the project record host-policy differences without confusing runner restrictions with a ChronosBox regression.

## What is tested

- `unshare --user --map-root-user`: unprivileged user namespace creation and UID/GID mapping.
- Adding `--mount`: mount namespace creation inside that user namespace.
- Adding `--pid --fork`: PID namespace creation with a child process.

The script records the kernel release, architecture, and whether each operation is available.

## What this does not prove

A successful namespace creation is only a prerequisite. It does not implement or demonstrate a ChronosBox sandbox. In particular, it does not test:

- mount propagation or a safe filesystem view;
- Landlock rules or path traversal/symlink escape resistance;
- network isolation, DNS, or inherited sockets;
- credential visibility;
- process descendant containment or resource limits;
- behavior on distributions or kernels outside the tested CI matrix.

No command-runner behavior is changed by this probe. ChronosBox must continue to describe its current runner as unsandboxed until enforcement and adversarial tests exist.

## Interpreting results

- `AVAILABLE`: the hosted runner permitted that namespace operation during this run.
- `UNAVAILABLE`: the host, kernel configuration, container policy, or installed tooling prevented the operation.

An unavailable result is not silently treated as a weaker isolation mode. Any future `--require-isolation` mode must refuse to launch the target command when required controls cannot be enforced.

## Observed hosted-runner results

The first CI probe on 2026-12-12 reported:

| Runner image | Kernel | User namespace | User + mount | User + mount + PID |
|---|---|---:|---:|---:|
| Ubuntu 22.04.5 | 6.8.0-1073-azure | Available | Available | Available |
| Ubuntu 24.04.5 | 7.0.0-1018-aws | Unavailable | Unavailable | Unavailable |

Both probe jobs completed successfully. These are observations about the specific GitHub-hosted runner images and their policies on that date, not universal claims about Ubuntu releases. The difference is precisely why runtime capability detection is required; ChronosBox must not assume namespace support from the distribution name or kernel version alone.
