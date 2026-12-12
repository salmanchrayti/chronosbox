# Linux Landlock filesystem restriction prototype

## Status

ChronosBox now has an experimental Linux-only Landlock primitive in `internal/isolation`. It is not connected to the transaction command runner and does not launch workloads.

## Policy implemented

`LandlockABI` queries the kernel directly; support is not inferred from the kernel release string. `RestrictToDirectory`:

- requires Landlock ABI 8 or newer because the kernel only introduced thread-synchronized restriction at ABI 8;
- opens the allowlisted directory with `openat2` and rejects symlink and magic-link traversal in every path component;
- handles the filesystem access rights supported by the detected ABI;
- grants those rights only beneath the opened directory;
- sets `no_new_privs` and applies the ruleset with thread synchronization;
- returns an error if a required syscall or capability is unavailable.

The API is irreversible for the calling process and must only run inside a dedicated child. It is not safe to call from the long-lived Chronos process.

## Adversarial test

The focused test runs in a separate copy of the test executable. It verifies that writes inside the allowed directory succeed, while reads and writes outside it, writes through a symlink to an outside file, and parent-directory traversal writes are denied.

CI executes the namespace and Landlock tests on Ubuntu 22.04 and 24.04. Kernels without ABI 8 are reported as unsupported by the focused test; they must not be treated as isolated. The current Ubuntu 22.04 runner does not support the required synchronization flag, so its Landlock enforcement test must skip rather than claim success; Ubuntu 24.04 exercises the enforcement path.

## Limitations

This is a single-directory filesystem policy primitive, not a complete sandbox. In particular:

- it does not create a mount namespace or a minimal filesystem root;
- it does not expose runtime libraries, interpreters, or executables through a read-only allowlist;
- it does not isolate networking, credentials, devices, or resource usage;
- already-open file descriptors remain usable and must be controlled by the eventual launcher;
- it does not protect against kernel vulnerabilities or a privileged host adversary;
- it is not wired to `chronos run`.

The runner remains explicitly unsandboxed. Workload execution must wait until the namespace bootstrap, minimal mount view, Landlock policy, inherited-descriptor policy, and adversarial escape tests are integrated in one fail-closed child launcher.
