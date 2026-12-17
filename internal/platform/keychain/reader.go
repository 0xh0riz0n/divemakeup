// Package keychain provides a Zero-MyGo, strictly read-only OS credential reader for
// background sibling binaries (such as cmd/dive-runtime) so they can consume allowlisted
// API keys written to macOS Keychain or Windows Credential Manager by cmd/dive without
// importing github.com/egoist/mygo (ADR-0004, Astra R05).
package keychain

import (
	"errors"
	"strings"

	"github.com/web-casa/divemakeup/internal/config"
)

// Reader reads allowlisted secrets from the operating system credential store.
type Reader struct {
	serviceID string
}

var _ config.SecretReader = (*Reader)(nil)

// NewReader returns a read-only OS credential reader scoped to serviceID (defaulting to config.DefaultServiceID).
func NewReader(serviceID string) *Reader {
	id := strings.TrimSpace(serviceID)
	if id == "" {
		id = config.DefaultServiceID
	}
	return &Reader{serviceID: id}
}

// Get retrieves the secret bytes for an allowlisted SecretKey.
// Callers MUST zero the returned slice via config.ZeroBytes once no longer needed.
func (r *Reader) Get(key config.SecretKey) ([]byte, error) {
	if err := config.ValidateSecretKey(key); err != nil {
		return nil, err
	}
	return readPlatformSecret(r.serviceID, string(key))
}

// Has reports whether an allowlisted key exists without exposing its value.
func (r *Reader) Has(key config.SecretKey) (bool, error) {
	if err := config.ValidateSecretKey(key); err != nil {
		return false, err
	}
	raw, err := readPlatformSecret(r.serviceID, string(key))
	if err != nil {
		if errors.Is(err, config.ErrSecretNotFound) {
			return false, nil
		}
		return false, err
	}
	config.ZeroBytes(raw)
	return true, nil
}
