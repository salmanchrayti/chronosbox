# Security policy

ChronosBox is experimental. The current staging-copy design is **not a sandbox** and must not be used to contain untrusted code.

## Threat model boundaries

A copied working tree can reduce accidental damage to files in the source tree, but it does not prevent a child process from accessing the network, reading files outside the staged directory when OS permissions allow it, modifying files through absolute paths, spawning background processes, changing user or system state, or accessing inherited handles and credentials.

Environment-variable filtering alone is not a security boundary. A robust implementation needs OS-enforced filesystem, process, network, and credential restrictions.

## Reporting

Please do not publish exploitable vulnerabilities or sensitive data in public issues. Contact the maintainer through the GitHub profile: https://github.com/salmanchrayti

## Safe use

Use only trusted commands in the prototype. Run with least privilege, in a disposable checkout or VM, and keep backups of important data.
