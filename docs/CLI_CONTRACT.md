# CLI machine contract

This document defines the stable command-line exit statuses and the versioned
JSON documents emitted or returned by ChronosBox. Human-readable error text is
not a machine interface and may change between releases.

## Exit statuses

| Status | Name | Meaning |
|---:|---|---|
| 0 | Success | The requested operation completed successfully. |
| 1 | Operational error | An operation could not complete: filesystem, transaction, recovery, command execution, or JSON encoding failure. |
| 2 | Usage error | Missing or invalid command/arguments, unknown command, or flag parsing error. |

The CLI does not currently forward a child process's exit status from
`chronos run`; a failed or interrupted child execution is reported as status
1. This keeps ChronosBox's own exit contract stable and avoids collisions
between child-defined statuses and ChronosBox statuses.

Examples:

```sh
chronos diff --before ./original --after ./staged
# 0 when the comparison completes, including when there are no changes.

chronos diff
# 2: required arguments are missing.

chronos diff --before ./missing --after ./staged
# 1: the comparison could not inspect its input.
```

## JSON schemas

Schemas use JSON Schema Draft 2020-12 and are versioned independently:

| Document | Schema | Producer |
|---|---|---|
| Transaction metadata v1 | [transaction-v1.schema.json](../schemas/transaction-v1.schema.json) | `transaction.json` in each workspace |
| Filesystem diff v1 | [diff-v1.schema.json](../schemas/diff-v1.schema.json) | `chronos diff --json`, `chronos tx-diff --json` |
| Conflict preview v1 | [conflict-preview-v1.schema.json](../schemas/conflict-preview-v1.schema.json) | `transaction.PreviewConflicts()` JSON representation |

The diff command emits a JSON array, including an empty array when there are
no changes. Each change contains `path` and `status`, with `before` and/or
`after` entries according to the change kind. Entry mode is the numeric
permission-bit value. Zero-valued optional fields tagged with Go's
`omitempty` may be absent (for example, a zero-byte file's `size`).

Transaction metadata v1 requires the version, stable ID, source, state, and
creation/update timestamps. A committed transaction also requires
`committed_at`; an active transaction must omit it. Legacy unversioned
metadata is migrated when opened and is not a v1 document until migration.

Conflict preview results are currently exposed by the Go transaction API,
not by a CLI command. The schema describes the API result's JSON shape; it
does not imply a CLI preview command exists.

## Compatibility policy

- A schema file named `*-vN.schema.json` is immutable once published.
- An incompatible output change requires a new schema version and an
  explicitly documented producer transition.
- Additive fields are not assumed safe: current schemas reject unknown
  properties so consumers can detect unreviewed format changes.
- Error-message text, progress messages, and warnings are not stable
  machine-readable interfaces.
