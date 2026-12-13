# Transaction metadata format

ChronosBox stores the lifecycle metadata for each workspace in
`transaction.json`. The file is JSON and currently uses schema version 1.

## Version 1

Example (the ID and timestamps are illustrative):

```json
{
  "version": 1,
  "id": "7f5a2c1d9e4b4a2f8c6d0e1f3a5b7c9d",
  "source": "/absolute/path/to/source",
  "state": "active",
  "created_at": "2026-12-12T00:00:00Z",
  "updated_at": "2026-12-12T00:00:00Z"
}
```

A committed transaction also contains `committed_at`.

- `version` identifies the metadata schema. Readers reject versions newer
  than they understand rather than silently interpreting unknown fields.
- `id` is an opaque, randomly generated 128-bit identifier encoded as 32
  lowercase hexadecimal characters with UUIDv4 version and variant bits.
  It remains stable for the lifetime of the transaction.
- `source` is the absolute source-directory path.
- `state` is `active` or `committed`.
- `created_at` is the UTC time at which the transaction was created.
- `updated_at` is the UTC time of the most recent metadata save.
- `committed_at` is the UTC time at which the transaction was marked
  committed. It is absent while the transaction is active.

Timestamps are serialized using Go's RFC 3339-compatible `time.Time` JSON
representation. The ID is an identifier, not an authorization token or proof
that workspace contents are trustworthy.

## Legacy metadata

Metadata written before schema versioning has no `version`, `id`, or
lifecycle timestamps. Opening such a workspace migrates it to version 1:
ChronosBox generates an ID, uses the old metadata file's modification time as
the best available estimate for `created_at`, and records the migration time
as `updated_at`. For a legacy committed transaction, that migration time is
also used as the estimated `committed_at`; the original commit time cannot be
reconstructed.

Unknown future versions and invalid version 1 metadata are rejected. The
migration does not change the source tree, baseline, or worktree.
