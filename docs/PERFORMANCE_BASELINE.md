# Performance baseline

ChronosBox records a reproducible starting point before storage-engine changes.

## Benchmarks

The benchmark suite currently measures:

- `BenchmarkCopyTree`: copies a tree containing 128 regular files of 4 KiB each (512 KiB total).
- `BenchmarkDiff`: hashes and compares two identical trees with the same 128-file fixture.
- `BenchmarkBegin`: creates a transaction, including its baseline and worktree copies, for the same 128-file fixture.

All benchmarks report allocations. Copy and transaction setup benchmarks also report throughput. The fixture is intentionally synthetic and small; it is a stable regression workload, not a claim that it represents every real repository.

## Recorded CI measurements

First recorded cross-platform run: GitHub Actions run [#136](https://github.com/salmanchrayti/chronosbox/actions/runs/48909899257), commit `594ccf3d62b4dd7ccadcf9e46b00e93602c501f2`, Go 1.22.12, three samples per benchmark.

These are raw runner observations, not performance guarantees. Different runner hardware and filesystems make cross-platform numbers unsuitable for direct ranking.

### Ubuntu

- Runner image: `ubuntu-26.04` (Ubuntu 26.04.1)
- Architecture: `linux/amd64`
- CPU reported by Go: AMD EPYC 9V74 80-Core Processor

| Benchmark | ns/op (three samples) | MB/s (three samples) | B/op (three samples) | allocs/op |
|---|---:|---:|---:|---:|
| BenchmarkCopyTree | 10,395,214; 10,466,562; 10,454,852 | 50.44; 50.09; 50.15 | 206,866; 207,178; 207,338 | 4,026 each |
| BenchmarkDiff | 3,703,655; 3,703,504; 3,696,121 | — | 8,815,778; 8,815,613; 8,815,933 | 5,005 each |
| BenchmarkBegin | 20,974,188; 21,124,563; 21,272,410 | 25.00; 24.82; 24.65 | 466,696; 467,775; 467,398 | 8,100; 8,101; 8,100 |

### macOS

- Runner image: `macos-26-arm64`
- Architecture: `darwin/arm64`
- Go version: `go1.22.12`

| Benchmark | ns/op (three samples) | MB/s (three samples) | B/op (three samples) | allocs/op |
|---|---:|---:|---:|---:|
| BenchmarkCopyTree | 19,898,585; 19,771,119; 21,278,051 | 26.35; 26.52; 24.64 | 4,411,566; 4,411,518; 4,411,512 | 2,909 each |
| BenchmarkDiff | 4,090,132; 4,135,614; 4,209,444 | — | 8,850,865; 8,850,756; 8,850,721 | 4,263; 4,262; 4,262 |
| BenchmarkBegin | 41,044,480; 41,165,212; 41,634,676 | 12.77; 12.74; 12.59 | 8,864,665; 8,864,709; 8,860,558 | 5,883; 5,882; 5,883 |

### Windows

- Runner image: `windows-2025-vs2026`
- Architecture: `windows/amd64`
- Go version: `go1.22.12`

| Benchmark | ns/op (three samples) | MB/s (three samples) | B/op (three samples) | allocs/op |
|---|---:|---:|---:|---:|
| BenchmarkCopyTree | 119,556,131; 104,644,212; 121,601,225 | 4.39; 5.01; 4.31 | 4,744,014; 4,744,881; 4,763,320 | 3,406; 3,406; 3,395 |
| BenchmarkDiff | 11,145,349; 11,174,998; 11,266,094 | — | 9,179,732; 9,173,733; 9,181,542 | 5,011; 5,010; 5,010 |
| BenchmarkBegin | 311,750,767; 267,413,433; 237,166,117 | 1.68; 1.96; 2.21 | 9,681,750; 9,702,541; 9,736,336 | 7,190; 7,205; 7,191 |

## Reproduction

Use a Go version from the current CI matrix (Go 1.26.x and 1.27.x at the time of this audit). The `go` directive in `go.mod` is 1.24 (the compatibility floor, required for `os.Root`), not the CI test matrix:

```sh
go test -run '^$' -bench '^(BenchmarkCopyTree|BenchmarkDiff|BenchmarkBegin)$' -benchmem -count=3 ./...
```

Run on an otherwise idle machine and retain the full output together with OS, architecture, CPU, filesystem, Go version, and whether the filesystem supports reflinks. Compare like-for-like environments. GitHub-hosted runner measurements are useful as a CI smoke baseline, but they are noisy and must not be treated as universal performance guarantees.


## Local audit measurement (Linux amd64)

A three-sample smoke baseline was recorded during the repository audit. This is a separate environment-specific observation and must not be compared directly with the historical GitHub-hosted runner measurements above.

- OS/kernel: Linux, kernel `6.18.64` (container environment)
- Architecture: `linux/amd64`
- CPU reported by Go: Intel Xeon Platinum 8573C
- Go: `go1.23.2`
- Temporary filesystem: overlay filesystem (container); underlying storage characteristics are not independently known

| Benchmark | ns/op (three samples) | MB/s (three samples) | B/op (three samples) | allocs/op (three samples) |
|---|---:|---:|---:|---:|
| BenchmarkCopyTree | 28,383,196; 27,940,789; 31,039,051 | 18.47; 18.76; 16.89 | 206,396; 206,355; 206,299 | 3,994; 3,995; 3,996 |
| BenchmarkDiff | 7,220,843; 6,879,500; 6,810,105 | — | 8,826,909; 8,826,738; 8,827,276 | 4,945 each |
| BenchmarkBegin | 68,299,400; 66,998,131; 71,626,351 | 7.68; 7.83; 7.32 | 480,455; 480,578; 481,410 | 8,250; 8,251; 8,251 |

These values are a recorded baseline only, not a performance guarantee. Re-run on an idle host and record the same environment details before drawing conclusions.

## Interpretation and limitations

- The fixture is generated in temporary directories; filesystem cache state and the temporary-directory filesystem affect results.
- Linux may use reflinks where supported; other systems or filesystems may use byte copies.
- Benchmark results are not a security or isolation measurement.
- Do not claim constant-time transaction creation or a performance improvement without measurements against this baseline on representative repositories.

The CI workflow runs these benchmarks on Ubuntu, macOS, and Windows. The run log is the raw source for each runner's measurements; record the runner image, Go version, and benchmark output when establishing a comparison.
