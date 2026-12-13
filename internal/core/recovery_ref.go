package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrInvalidRecoveryRef = errors.New("invalid recovery reference format")
)

// ParseRecoveryRef normalizes various handle formats:
// - tsr_<sha256[:16]> (byte payload)
// - tsr://<id> (typed object or byte payload)
// - <<tsr:...>> (embedded)
// - tsr:... (legacy)
func ParseRecoveryRef(ref string) (RecoveryRef, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return RecoveryRef{}, ErrInvalidRecoveryRef
	}

	// Handle <<tsr:...>> format
	if strings.HasPrefix(ref, "<<tsr:") && strings.HasSuffix(ref, ">>") {
		inner := ref[6 : len(ref)-2] // Remove "<<tsr:" and ">>"
		return RecoveryRef{
			Raw:   ref,
			ID:    inner,
			IsObj: false,
		}, nil
	}

	// Handle tsr:// format
	if strings.HasPrefix(ref, "tsr://") {
		id := ref[6:]
		return RecoveryRef{
			Raw:   ref,
			ID:    id,
			IsObj: true,
		}, nil
	}

	// Handle tsr: format (legacy)
	if strings.HasPrefix(ref, "tsr:") {
		id := ref[4:]
		return RecoveryRef{
			Raw:   ref,
			ID:    id,
			IsObj: strings.Contains(id, "/"), // heuristic: typed objects have / in id
		}, nil
	}

	// Handle tsr_<hash> format (byte payload)
	if strings.HasPrefix(ref, "tsr_") {
		hashPart := ref[4:]
		// Validate it's hex
		if _, err := hex.DecodeString(hashPart); err != nil {
			return RecoveryRef{}, fmt.Errorf("%w: invalid hex in tsr_ handle", ErrInvalidRecoveryRef)
		}
		return RecoveryRef{
			Raw:   ref,
			ID:    hashPart,
			IsObj: false,
		}, nil
	}

	return RecoveryRef{}, ErrInvalidRecoveryRef
}

// MakeByteHandle creates a tsr_ handle from raw data
func MakeByteHandle(data []byte) string {
	sum := sha256.Sum256(data)
	return "tsr_" + hex.EncodeToString(sum[:16]) // 16 bytes = 32 hex chars
}

// ValidateHandle checks if a handle is well-formed
func ValidateHandle(handle string) error {
	_, err := ParseRecoveryRef(handle)
	return err
}