# Deterministic filesystem manifest format

**Status:** version 1 format and standalone Go generation, serialization, parsing,
and verification are implemented in `internal/manifest`. Transaction persistence
and crash-consistency integration are not implemented.

## Goals

A manifest is a portable index of one filesystem tree. It records enough
information to compare and verify the captured tree without embedding file
contents. Identical supported trees produce identical entry ordering and the
same root digest, regardless of directory enumeration order, host operating
system, or JSON whitespace.

The manifest is an integrity index, not a signature, authorization token,
proof of origin, or guarantee that a tree remained unchanged after scanning.

## Version 1 document

The UTF-8 JSON document has this logical shape:

```json
{
  "version": 1,
  "hash_algorithm": "sha256",
  "entries": [
    {
      "path": "README.md",
      "kind": "file",
      "mode": 420,
      "size": 1280,
      "mod_time_unix_nano": 1797033600000000000,
      "sha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
    },
    {
      "path": "docs",
      "kind": "directory",
      "mode": 493,
      "mod_time_unix_nano": 1797033600000000000
    },
    {
      "path": "current",
      "kind": "symlink",
      "mode": 511,
      "link_target": "docs/README.md"
    }
  ],
  "root_sha256": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
}
```

The values above are illustrative, not a captured ChronosBox tree.

### Top-level fields

- `version`: required integer; version 1 is defined here. Readers must reject
  unsupported versions.
- `hash_algorithm`: required literal `sha256` in version 1.
- `entries`: required array. An empty tree uses an empty array, not null.
- `root_sha256`: required lowercase hexadecimal SHA-256 digest of the
  canonical entry stream defined below.

### Entry fields

Every entry has a normalized relative `path`, a `kind`, and permission
`mode` (the numeric permission bits, 0 through 0777).

- A `file` has non-negative `size`, `mod_time_unix_nano`, and a lowercase
  64-character `sha256` of its bytes.
- A `directory` has `mod_time_unix_nano`; it has no size or content hash.
- A `symlink` has its literal `link_target`; its target is never followed.
  Symlink modification time is intentionally not part of version 1 because
  it is not consistently available through the current portable scanner.

Fields not defined for an entry kind must be absent. Unknown fields and
unknown kinds are rejected rather than silently discarded.

## Path and entry rules

1. Paths are UTF-8, relative, slash-separated, and do not begin or end with
   `/`. Empty paths, NUL, backslashes, absolute paths, empty components,
   `.`, and `..` components are invalid.
2. Paths are unique and sorted in ascending bytewise UTF-8 order. Sorting is
   case-sensitive and does not apply locale-specific collation or Unicode
   normalization.
3. Control paths containing a `.git` or `.chronosbox` component are excluded
   at any depth, matching the current snapshot scanner.
4. Entries excluded by the root `.chronosignore` rules are absent. The
   `.chronosignore` file itself is included when present, so changes to the
   rules are visible in the index.
5. Unsupported filesystem object types cause manifest creation to fail; they
   are never silently omitted.
6. The root directory itself is not an entry. Its mode and timestamp are
   outside version 1's tree digest.
7. File hashes cover exact file bytes. No text decoding, newline conversion,
   or content normalization is performed.

## Canonical root digest

The digest is independent of JSON formatting. It is computed as SHA-256 over
this binary stream:

1. The exact domain separator bytes
   `ChronosBox-Manifest-v1\0`.
2. For each entry in the required sorted order:
   - path byte length as an unsigned 32-bit big-endian integer, then path UTF-8
     bytes;
   - one kind byte: file = 1, directory = 2, symlink = 3;
   - permission mode as an unsigned 32-bit big-endian integer;
   - for a file: size as unsigned 64-bit big-endian, modification time as
     signed 64-bit two's-complement big-endian, then the 32 raw bytes decoded
     from its SHA-256 hex value;
   - for a directory: modification time as signed 64-bit two's-complement
     big-endian;
   - for a symlink: target byte length as unsigned 32-bit big-endian, then
     literal target UTF-8 bytes.

Lengths are byte lengths, not character counts. The kind-specific layouts make
records unambiguous without JSON delimiters. The final digest is lowercase
hexadecimal. The versioned domain separator prevents accidental reuse of the
same digest definition by a future incompatible format.

The digest includes paths, kinds, permission bits, regular-file sizes and
content hashes, regular-file and directory modification times, and symlink
targets. It does not include ownership, ACLs, extended attributes, hard-link
identity, sparse allocation, birth time, or symlink modification time.

## Serialization and validation

The canonical writer emits UTF-8 JSON without a BOM, with fields in the order
shown by the schema, two-space indentation, and exactly one trailing newline.
The reader validates the schema, entry-kind field combinations, path rules,
strict ordering, uniqueness, digest encodings, and recomputed root digest.
Trailing non-whitespace JSON values are invalid.

A reader must not treat a manifest as trusted input. Paths must be validated
again at every filesystem operation; a valid digest does not make a path safe
to use.

## Go API

The `internal/manifest` package exposes:

- `Create(root)` to scan a tree and construct a validated manifest.
- `Marshal(manifest)` to emit canonical JSON.
- `Parse(data)` to reject unknown fields, invalid schemas, unsafe paths, and
  mismatched root digests.
- `VerifyTree(root, manifest)` to rescan a tree and compare its root digest.

The scanner reuses ChronosBox snapshot rules: root `.chronosignore` filtering,
control-directory exclusion, no symlink following, and rejection of unsupported
filesystem object types. The manifest records regular-file sizes in addition to
content hashes.

## Transaction integration contract

The transaction layer should persist separate manifests for the immutable
baseline and mutable worktree. The manifest envelope is bound to the
transaction by the containing transaction metadata; the root digest itself
must not include the random transaction ID, so identical trees remain
content-identical across transactions.

Manifest generation must fail if scanning encounters an I/O error. A manifest
is a point-in-time observation, not a filesystem lock: until cooperative
locking is implemented, concurrent writers can race a scan. Consumers must
not infer atomic snapshot semantics from a successfully written manifest.

Version 1 does not change the existing `transaction.json` schema or recovery
journal. The manifest package is a standalone API; transaction persistence,
compatibility policy across future format versions, and durable-write guarantees
require separate implementation and validation. A successful scan is not a
filesystem lock and does not provide an atomic snapshot under concurrent writes.
