package mygoadapter

import (
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo"

	"github.com/web-casa/divemakeup/internal/config"
)

// SecretStore adapts MyGo's OS-backed credential store (macOS Keychain, Windows Credential
// Manager, Linux Secret Service) behind config.SecretStore using an explicit, stable service ID
// so credentials never drift between dev builds and packaged releases.
type SecretStore struct {
	serviceID string
	store     mygo.SecretsModule
}

var _ config.SecretStore = (*SecretStore)(nil)

type readOnlySecretView struct {
	s *SecretStore
}

func (r readOnlySecretView) Get(key config.SecretKey) ([]byte, error) { return r.s.Get(key) }
func (r readOnlySecretView) Has(key config.SecretKey) (bool, error)   { return r.s.Has(key) }

// ReadOnly returns a narrowed config.SecretReader view that exposes ONLY Get/Has (never
// Set/Delete) for injection into runtime, Tutor engine, and cloud provider adapters.
func (s *SecretStore) ReadOnly() config.SecretReader {
	return readOnlySecretView{s: s}
}

// NewSecretStore creates an OS-backed SecretStore pinned to serviceID (defaults to config.DefaultServiceID).
func NewSecretStore(serviceID string) *SecretStore {
	id := strings.TrimSpace(serviceID)
	if id == "" {
		id = config.DefaultServiceID
	}
	return &SecretStore{
		serviceID: id,
		store:     mygo.Secrets.Service(id),
	}
}

// ServiceID returns the stable OS credential store service name.
func (s *SecretStore) ServiceID() string { return s.serviceID }

// Get retrieves the secret bytes stored under an allowlisted key.
// Callers should zero the returned slice with config.ZeroBytes once no longer needed.
func (s *SecretStore) Get(key config.SecretKey) ([]byte, error) {
	if err := config.ValidateSecretKey(key); err != nil {
		return nil, err
	}
	val, err := s.store.Get(string(key))
	if err != nil {
		return nil, mapSecretErr("get", key, err)
	}
	return val, nil
}

// Set stores value under an allowlisted key in the OS credential store.
// Empty values delete the slot cleanly; values exceeding config.MaxSecretSize fail closed.
func (s *SecretStore) Set(key config.SecretKey, value []byte) error {
	if err := config.ValidateSecretKey(key); err != nil {
		return err
	}
	if len(value) == 0 {
		return s.Delete(key)
	}
	if len(value) > config.MaxSecretSize || len(value) > mygo.MaxSecretSize {
		return config.ErrSecretTooLarge
	}
	if err := s.store.Set(string(key), value); err != nil {
		return mapSecretErr("set", key, err)
	}
	return nil
}

// Delete removes the secret stored under an allowlisted key.
func (s *SecretStore) Delete(key config.SecretKey) error {
	if err := config.ValidateSecretKey(key); err != nil {
		return err
	}
	if err := s.store.Delete(string(key)); err != nil {
		return mapSecretErr("delete", key, err)
	}
	return nil
}

// Has checks whether a secret exists under key and immediately zeroes any fetched bytes in memory.
func (s *SecretStore) Has(key config.SecretKey) (bool, error) {
	val, err := s.Get(key)
	if err != nil {
		if errors.Is(err, config.ErrSecretNotFound) {
			return false, nil
		}
		return false, err
	}
	config.ZeroBytes(val)
	return true, nil
}

// mapSecretErr translates MyGo errors to Dive Makeup config sentinel errors without ever echoing secret bytes.
func mapSecretErr(op string, key config.SecretKey, err error) error {
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return config.ErrSecretNotFound
	}
	if errors.Is(err, errors.ErrUnsupported) {
		return fmt.Errorf("%w: %s %s", config.ErrSecretStoreUnsupported, op, key)
	}
	return fmt.Errorf("mygoadapter: secret store %s %s failed: %w", op, key, err)
}
