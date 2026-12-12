# Performance baseline

ChronosBox records a reproducible starting point before storage-engine changes.

## Benchmarks

The benchmark suite currently measures:

- `BenchmarkCopyTree`: copies a tree containing 128 regular files of 4 KiB each (512 KiB total).
- `BenchmarkDiff`: hashes and compares two identical trees with the same 128-file fixture.
- `BenchmarkBegin`: creates a transaction, including its baseline and worktree copies, for the same 128-file fixture.

All benchmarks report allocations. Copy and transaction setup benchmarks also report throughput. The fixture is intentionally synthetic and small; it is a stable regression workload, not a claim that it represents every real repository.

## Reproduction

Use the repository's pinned Go toolchain version (currently Go 1.22.x):

```sh
go test -run '^$' -bench '^(BenchmarkCopyTree|BenchmarkDiff|BenchmarkBegin)$' -benchmem -count=3 ./...
```

Run on an otherwise idle machine and retain the full output together with OS, architecture, CPU, filesystem, Go version, and whether the filesystem supports reflinks. Compare like-for-like environments. GitHub-hosted runner measurements are useful as a CI smoke baseline, but they are noisy and must not be treated as universal performance guarantees.

## Interpretation and limitations

- The fixture is generated in temporary directories; filesystem cache state and the temporary-directory filesystem affect results.
- Linux may use reflinks where supported; other systems or filesystems may use byte copies.
- Benchmark results are not a security or isolation measurement.
- Do not claim constant-time transaction creation or a performance improvement without measurements against this baseline on representative repositories.

The CI workflow runs these benchmarks on Ubuntu, macOS, and Windows. The run log is the raw source for each runner's measurements; record the runner image, Go version, and benchmark output when establishing a comparison.
