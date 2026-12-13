// Package manifest creates and verifies deterministic filesystem manifests.
package manifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/salmanchrayti/chronosbox/internal/snapshot"
)

const (
	Version       = 1
	HashAlgorithm = "sha256"
	domain        = "ChronosBox-Manifest-v1\x00"
	kindFile      = "file"
	kindDirectory = "directory"
	kindSymlink   = "symlink"
)

// Manifest is a versioned integrity index for one filesystem tree.
type Manifest struct {
	Version       int     `json:"version"`
	HashAlgorithm string  `json:"hash_algorithm"`
	Entries       []Entry `json:"entries"`
	RootSHA256    string  `json:"root_sha256"`
}

// Entry describes one filesystem object. Fields not applicable to Kind must
// remain empty or nil and are omitted from the serialized document.
type Entry struct {
	Path            string `json:"path"`
	Kind            string `json:"kind"`
	Mode            uint32 `json:"mode"`
	Size            *int64 `json:"size,omitempty"`
	ModTimeUnixNano *int64 `json:"mod_time_unix_nano,omitempty"`
	SHA256          string `json:"sha256,omitempty"`
	LinkTarget      string `json:"link_target,omitempty"`
}

// Create scans root and builds a validated version 1 manifest. The scan is a
// point-in-time observation and does not prevent concurrent filesystem writes.
func Create(root string) (*Manifest, error) {
	scanned, err := snapshot.Scan(root)
	if err != nil {
		return nil, err
	}
	m := &Manifest{
		Version:       Version,
		HashAlgorithm: HashAlgorithm,
		Entries:       make([]Entry, 0, len(scanned)),
	}
	for _, item := range scanned {
		entry := Entry{Path: item.Path, Mode: uint32(item.Mode.Perm())}
		switch item.Kind {
		case snapshot.RegularFile:
			size := item.Size
			modTime := item.ModTime
			entry.Kind = kindFile
			entry.Size = &size
			entry.ModTimeUnixNano = &modTime
			entry.SHA256 = item.SHA256
		case snapshot.Directory:
			modTime := item.ModTime
			entry.Kind = kindDirectory
			entry.ModTimeUnixNano = &modTime
		case snapshot.Symlink:
			entry.Kind = kindSymlink
			entry.LinkTarget = item.LinkTarget
		default:
			return nil, fmt.Errorf("unsupported snapshot entry kind %q at %q", item.Kind, item.Path)
		}
		m.Entries = append(m.Entries, entry)
	}
	if err := m.Seal(); err != nil {
		return nil, err
	}
	return m, nil
}

// Seal validates the entries and calculates their canonical root digest.
func (m *Manifest) Seal() error {
	if m == nil {
		return errors.New("manifest is nil")
	}
	if m.Version != Version || m.HashAlgorithm != HashAlgorithm {
		return errors.New("unsupported manifest version or hash algorithm")
	}
	if m.Entries == nil {
		return errors.New("manifest entries must be an array, not null")
	}
	if err := validateEntries(m.Entries); err != nil {
		return err
	}
	digest, err := digestEntries(m.Entries)
	if err != nil {
		return err
	}
	m.RootSHA256 = digest
	return nil
}

// Validate checks the schema, canonical ordering, and stored root digest.
func (m *Manifest) Validate() error {
	if m == nil {
		return errors.New("manifest is nil")
	}
	if m.Version != Version {
		return fmt.Errorf("unsupported manifest version %d", m.Version)
	}
	if m.HashAlgorithm != HashAlgorithm {
		return fmt.Errorf("unsupported hash algorithm %q", m.HashAlgorithm)
	}
	if m.Entries == nil {
		return errors.New("manifest entries must be an array, not null")
	}
	if err := validateEntries(m.Entries); err != nil {
		return err
	}
	if !validDigest(m.RootSHA256) {
		return errors.New("root_sha256 must be 64 lowercase hexadecimal characters")
	}
	actual, err := digestEntries(m.Entries)
	if err != nil {
		return err
	}
	if actual != m.RootSHA256 {
		return errors.New("manifest root digest does not match its entries")
	}
	return nil
}

// Marshal emits canonical, two-space-indented JSON with one trailing newline.
func Marshal(m *Manifest) ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, fmt.Errorf("encode manifest: %w", err)
	}
	return out.Bytes(), nil
}

type wireManifest struct {
	Version       *int         `json:"version"`
	HashAlgorithm *string      `json:"hash_algorithm"`
	Entries       *[]wireEntry `json:"entries"`
	RootSHA256    *string      `json:"root_sha256"`
}

type wireEntry struct {
	Path            *string `json:"path"`
	Kind            *string `json:"kind"`
	Mode            *uint32 `json:"mode"`
	Size            *int64  `json:"size"`
	ModTimeUnixNano *int64  `json:"mod_time_unix_nano"`
	SHA256          *string `json:"sha256"`
	LinkTarget      *string `json:"link_target"`
}

// Parse strictly decodes a manifest, rejects unknown fields and trailing JSON,
// and verifies the canonical root digest before returning it.
func Parse(data []byte) (*Manifest, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var wire wireManifest
	if err := dec.Decode(&wire); err != nil {
		return nil, fmt.Errorf("decode manifest: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("manifest contains trailing JSON data")
		}
		return nil, fmt.Errorf("decode trailing manifest data: %w", err)
	}
	if wire.Version == nil || wire.HashAlgorithm == nil || wire.Entries == nil || wire.RootSHA256 == nil {
		return nil, errors.New("manifest is missing a required top-level field")
	}
	m := &Manifest{
		Version:       *wire.Version,
		HashAlgorithm: *wire.HashAlgorithm,
		Entries:       make([]Entry, 0, len(*wire.Entries)),
		RootSHA256:    *wire.RootSHA256,
	}
	for i, item := range *wire.Entries {
		if item.Path == nil || item.Kind == nil || item.Mode == nil {
			return nil, fmt.Errorf("entry %d is missing path, kind, or mode", i)
		}
		m.Entries = append(m.Entries, Entry{
			Path:            *item.Path,
			Kind:            *item.Kind,
			Mode:            *item.Mode,
			Size:            item.Size,
			ModTimeUnixNano: item.ModTimeUnixNano,
			SHA256:          valueString(item.SHA256),
			LinkTarget:      valueString(item.LinkTarget),
		})
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return m, nil
}

// VerifyTree rescans root and compares its canonical digest with expected.
// It does not lock the tree; concurrent writers can race the scan.
func VerifyTree(root string, expected *Manifest) error {
	if err := expected.Validate(); err != nil {
		return fmt.Errorf("validate expected manifest: %w", err)
	}
	actual, err := Create(root)
	if err != nil {
		return fmt.Errorf("scan tree: %w", err)
	}
	if actual.RootSHA256 != expected.RootSHA256 {
		return errors.New("filesystem tree does not match manifest")
	}
	return nil
}

func valueString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func validateEntries(entries []Entry) error {
	previous := ""
	for i, entry := range entries {
		if !validPath(entry.Path) {
			return fmt.Errorf("entry %d has invalid path %q", i, entry.Path)
		}
		if i > 0 && entry.Path <= previous {
			return fmt.Errorf("entries are not strictly sorted at %q", entry.Path)
		}
		previous = entry.Path
		if entry.Mode > 0o777 {
			return fmt.Errorf("entry %q has invalid permission mode", entry.Path)
		}
		switch entry.Kind {
		case kindFile:
			if entry.Size == nil || *entry.Size < 0 || entry.ModTimeUnixNano == nil ||
				!validDigest(entry.SHA256) || entry.LinkTarget != "" {
				return fmt.Errorf("file entry %q has invalid or inapplicable fields", entry.Path)
			}
		case kindDirectory:
			if entry.Size != nil || entry.ModTimeUnixNano == nil ||
				entry.SHA256 != "" || entry.LinkTarget != "" {
				return fmt.Errorf("directory entry %q has invalid or inapplicable fields", entry.Path)
			}
		case kindSymlink:
			if entry.Size != nil || entry.ModTimeUnixNano != nil || entry.SHA256 != "" ||
				!utf8.ValidString(entry.LinkTarget) || entry.LinkTarget == "" {
				return fmt.Errorf("symlink entry %q has invalid or inapplicable fields", entry.Path)
			}
			if uint64(len([]byte(entry.LinkTarget))) > uint64(^uint32(0)) {
				return fmt.Errorf("symlink target at %q is too long", entry.Path)
			}
		default:
			return fmt.Errorf("entry %q has unknown kind %q", entry.Path, entry.Kind)
		}
	}
	return nil
}

func validPath(name string) bool {
	if name == "" || !utf8.ValidString(name) || strings.ContainsAny(name, "\x00\\") ||
		strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." || part == ".git" || part == ".chronosbox" {
			return false
		}
	}
	return uint64(len([]byte(name))) <= uint64(^uint32(0))
}

func validDigest(value string) bool {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func digestEntries(entries []Entry) (string, error) {
	ordered := append([]Entry(nil), entries...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Path < ordered[j].Path })
	h := sha256.New()
	_, _ = io.WriteString(h, domain)
	var number [8]byte
	writeU32 := func(value uint32) {
		binary.BigEndian.PutUint32(number[:4], value)
		_, _ = h.Write(number[:4])
	}
	writeU64 := func(value uint64) {
		binary.BigEndian.PutUint64(number[:], value)
		_, _ = h.Write(number[:])
	}
	writeI64 := func(value int64) { writeU64(uint64(value)) }

	for _, entry := range ordered {
		pathBytes := []byte(entry.Path)
		if uint64(len(pathBytes)) > uint64(^uint32(0)) {
			return "", fmt.Errorf("path %q is too long", entry.Path)
		}
		writeU32(uint32(len(pathBytes)))
		_, _ = h.Write(pathBytes)
		switch entry.Kind {
		case kindFile:
			_, _ = h.Write([]byte{1})
		case kindDirectory:
			_, _ = h.Write([]byte{2})
		case kindSymlink:
			_, _ = h.Write([]byte{3})
		default:
			return "", fmt.Errorf("unknown entry kind %q", entry.Kind)
		}
		writeU32(entry.Mode)
		switch entry.Kind {
		case kindFile:
			if entry.Size == nil || entry.ModTimeUnixNano == nil || !validDigest(entry.SHA256) {
				return "", fmt.Errorf("invalid file entry %q", entry.Path)
			}
			writeU64(uint64(*entry.Size))
			writeI64(*entry.ModTimeUnixNano)
			hashBytes, _ := hex.DecodeString(entry.SHA256)
			_, _ = h.Write(hashBytes)
		case kindDirectory:
			if entry.ModTimeUnixNano == nil {
				return "", fmt.Errorf("invalid directory entry %q", entry.Path)
			}
			writeI64(*entry.ModTimeUnixNano)
		case kindSymlink:
			target := []byte(entry.LinkTarget)
			if uint64(len(target)) > uint64(^uint32(0)) {
				return "", fmt.Errorf("symlink target at %q is too long", entry.Path)
			}
			writeU32(uint32(len(target)))
			_, _ = h.Write(target)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
