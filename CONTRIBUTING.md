# Contributing

Thanks for considering a contribution.

## Before opening a pull request

- Keep changes focused and explain the invariant they preserve.
- Add tests for behavior and failure paths.
- Run gofmt on changed Go files.
- Run go test ./... and go vet ./....
- Do not claim OS isolation unless it is enforced by the operating system and covered by tests.

## Engineering principles

- Prefer the Go standard library until a dependency is justified.
- Never use hard links for writable snapshots.
- Do not follow symlinks during recursive traversal.
- Reject unsupported file types rather than silently omitting them.
- Document platform-specific behavior and limitations.
