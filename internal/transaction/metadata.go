package transaction

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

const metadataVersion = 1

// newTransactionID returns a UUIDv4-shaped, 128-bit transaction identifier.
func newTransactionID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	return hex.EncodeToString(id[:]), nil
}

func validateMetadata(meta Metadata) error {
	if meta.Version != metadataVersion {
		return fmt.Errorf("unsupported transaction metadata version %d", meta.Version)
	}
	if len(meta.ID) != 32 {
		return fmt.Errorf("invalid transaction ID")
	}
	if _, err := hex.DecodeString(meta.ID); err != nil {
		return fmt.Errorf("invalid transaction ID: %w", err)
	}
	if meta.Source == "" || (meta.State != active && meta.State != committed) {
		return fmt.Errorf("invalid transaction metadata")
	}
	if meta.CreatedAt.IsZero() || meta.UpdatedAt.IsZero() || meta.UpdatedAt.Before(meta.CreatedAt) {
		return fmt.Errorf("invalid transaction metadata timestamps")
	}
	if meta.State == committed {
		if meta.CommittedAt == nil || meta.CommittedAt.IsZero() ||
			meta.CommittedAt.Before(meta.CreatedAt) || meta.CommittedAt.After(meta.UpdatedAt) {
			return fmt.Errorf("invalid committed transaction timestamp")
		}
	} else if meta.CommittedAt != nil {
		return fmt.Errorf("active transaction must not have a committed timestamp")
	}
	return nil
}
