package config

import (
	"bytes"
	"errors"
	"slices"
	"sync"
)

// MaxSecretSize matches MyGo / Windows Credential Manager cross-platform secret size ceiling.
const MaxSecretSize = 2560

// SecretKey restricts OS credential store reads/writes to explicitly allowlisted logical slots.
type SecretKey string

const (
	SecretKeyQwenAPIKey           SecretKey = "provider.qwen.api_key"
	SecretKeyGeminiAPIKey         SecretKey = "provider.gemini.api_key"
	SecretKeyOpenAIAPIKey         SecretKey = "provider.openai.api_key"
	SecretKeyCustomAPIKey         SecretKey = "provider.custom.api_key"
	SecretKeyDecisionGeminiAPIKey SecretKey = "decision.gemini.api_key"
	SecretKeyDecisionClefAPIKey   SecretKey = "decision.clef.api_key"
	SecretKeyDecisionCustomAPIKey SecretKey = "decision.custom.api_key"
	SecretKeyDecisionOpenAIAPIKey SecretKey = "decision.openai.api_key"
	SecretKeyDecisionJevAPIKey    SecretKey = "decision.jev.api_key"
	SecretKeyGroundingAPIKey      SecretKey = "grounding.api_key"
	SecretKeySTTAPIKey            SecretKey = "speech.stt.api_key"
	SecretKeyTTSAPIKey            SecretKey = "speech.tts.api_key"
	SecretKeyPlannerAPIKey        SecretKey = "planner.api_key"
	SecretKeyGeminiResumeHandle   SecretKey = "session.gemini.resume_handle"
)

// Valid reports whether k belongs to the explicit secret-key allowlist.
func (k SecretKey) Valid() bool {
	switch k {
	case SecretKeyQwenAPIKey,
		SecretKeyGeminiAPIKey,
		SecretKeyOpenAIAPIKey,
		SecretKeyCustomAPIKey,
		SecretKeyDecisionGeminiAPIKey,
		SecretKeyDecisionClefAPIKey,
		SecretKeyDecisionCustomAPIKey,
		SecretKeyDecisionOpenAIAPIKey,
		SecretKeyDecisionJevAPIKey,
		SecretKeyGroundingAPIKey,
		SecretKeySTTAPIKey,
		SecretKeyTTSAPIKey,
		SecretKeyPlannerAPIKey,
		SecretKeyGeminiResumeHandle:
		return true
	default:
		return false
	}
}

// ValidateSecretKey rejects any unknown or empty secret key.
func ValidateSecretKey(k SecretKey) error {
	if !k.Valid() {
		return ErrInvalidSecretKey
	}
	return nil
}

// SecretReader provides read-only credential access for runtime, Tutor engine, and cloud
// provider adapters so runtime paths can never overwrite or delete user credentials.
type SecretReader interface {
	Get(key SecretKey) ([]byte, error)
	Has(key SecretKey) (bool, error)
}

// SecretStore extends SecretReader with Set/Delete strictly for explicit user Settings
// and Onboarding credential provisioning while keeping internal/config 100% Zero-MyGo.
// Implementations MUST NEVER include raw secret bytes in returned error messages.
type SecretStore interface {
	SecretReader
	Set(key SecretKey, value []byte) error
	Delete(key SecretKey) error
}

// ZeroBytes overwrites a mutable byte slice in place to reduce secret lifetime in memory.
func ZeroBytes(b []byte) {
	clear(b)
}

// MemorySecretStore is an in-memory lock-protected SecretStore for deterministic tests
// and ephemeral headless/offline runs where no OS keyring is present.
type MemorySecretStore struct {
	mu      sync.RWMutex
	secrets map[SecretKey][]byte
}

// NewMemorySecretStore creates an empty in-memory SecretStore.
func NewMemorySecretStore() *MemorySecretStore {
	return &MemorySecretStore{
		secrets: make(map[SecretKey][]byte),
	}
}

func (m *MemorySecretStore) Get(key SecretKey) ([]byte, error) {
	if err := ValidateSecretKey(key); err != nil {
		return nil, err
	}
	m.mu.RLock()
	v, ok := m.secrets[key]
	if !ok {
		m.mu.RUnlock()
		return nil, ErrSecretNotFound
	}
	// Clone strictly INSIDE RLock so concurrent Set/Delete calling ZeroBytes(prev) cannot race.
	cp := bytes.Clone(v)
	m.mu.RUnlock()
	return cp, nil
}

func (m *MemorySecretStore) Set(key SecretKey, value []byte) error {
	if err := ValidateSecretKey(key); err != nil {
		return err
	}
	if len(value) == 0 {
		return m.Delete(key)
	}
	if len(value) > MaxSecretSize {
		return ErrSecretTooLarge
	}
	cp := slices.Clone(value)
	m.mu.Lock()
	if prev, ok := m.secrets[key]; ok {
		ZeroBytes(prev)
	}
	m.secrets[key] = cp
	m.mu.Unlock()
	return nil
}

func (m *MemorySecretStore) Delete(key SecretKey) error {
	if err := ValidateSecretKey(key); err != nil {
		return err
	}
	m.mu.Lock()
	if prev, ok := m.secrets[key]; ok {
		ZeroBytes(prev)
		delete(m.secrets, key)
	}
	m.mu.Unlock()
	return nil
}

func (m *MemorySecretStore) Has(key SecretKey) (bool, error) {
	if err := ValidateSecretKey(key); err != nil {
		return false, err
	}
	m.mu.RLock()
	_, ok := m.secrets[key]
	m.mu.RUnlock()
	return ok, nil
}

// IsSecretMissing reports whether err represents a missing credential rather than an OS failure.
func IsSecretMissing(err error) bool {
	return errors.Is(err, ErrSecretNotFound)
}
