package broker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	ledgerSnapshotVersion  = 1
	maxLedgerSnapshotBytes = 64 * 1024
	maxLedgerEntries       = 64
	maxInputTokenLen       = 64
)

var (
	ErrInvalidInputToken   = errors.New("ledger: invalid key or mouse button token")
	ErrLedgerCapacity      = errors.New("ledger: owned input capacity exceeded")
	ErrInvalidSnapshot     = errors.New("ledger: invalid persisted snapshot")
	ErrStaleHoldGeneration = errors.New("ledger: hold generation mismatch")
)

// InputState distinguishes unconfirmed press intents from verified app-owned holds
// and inputs with uncertain OS state.
type InputState uint8

const (
	InputPending InputState = iota + 1
	InputOwned
	InputReleasePending
	InputUnknown
)

func (s InputState) String() string {
	switch s {
	case InputPending:
		return "pending"
	case InputOwned:
		return "owned"
	case InputReleasePending:
		return "release_pending"
	case InputUnknown:
		return "unknown"
	default:
		return "invalid"
	}
}

func (s InputState) needsRelease() bool {
	// Include InputPending so a crash between Begin*Hold persistence and Confirm*Hold still
	// directs dive-supervisor to release the potentially-pressed key/button (Pi P1-3).
	return s == InputPending || s == InputOwned || s == InputReleasePending || s == InputUnknown
}

// InputEntry describes a single tracked key or button hold along with its ownership generation.
type InputEntry struct {
	Name       string     `json:"name"`
	State      InputState `json:"state"`
	Generation uint64     `json:"generation"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// LedgerSnapshot is the minimal, read-only crash-recovery state exposed to dive-supervisor
// so ONLY app-owned held keys/buttons are released if dive-broker crashes unexpectedly.
type LedgerSnapshot struct {
	Version       int          `json:"version"`
	SessionID     string       `json:"session_id"`
	Epoch         uint64       `json:"epoch"`
	UpdatedAt     time.Time    `json:"updated_at"`
	OwnedKeys     []string     `json:"owned_keys"`
	OwnedButtons  []string     `json:"owned_buttons"`
	KeyEntries    []InputEntry `json:"key_entries,omitempty"`
	ButtonEntries []InputEntry `json:"button_entries,omitempty"`
}

// InputLedger tracks strictly the keys and mouse buttons pressed and currently held
// by this application. It NEVER touches keys physically held by the human user.
type InputLedger struct {
	mu           sync.Mutex
	sessionID    string
	epoch        uint64
	nextGen      uint64
	ownedKeys    map[string]InputEntry
	ownedButtons map[string]InputEntry
	prevKeys     map[string]InputEntry // Preserves prior owned entry across re-hold rollback (ZCode #11)
	prevButtons  map[string]InputEntry
	snapshotPath string
}

// NewInputLedger creates an ownership ledger, optionally persisting atomic 0600 snapshots
// to snapshotPath for dive-supervisor recovery.
func NewInputLedger(sessionID string, initialEpoch uint64, snapshotPath string) *InputLedger {
	return &InputLedger{
		sessionID:    sessionID,
		epoch:        initialEpoch,
		ownedKeys:    make(map[string]InputEntry),
		ownedButtons: make(map[string]InputEntry),
		prevKeys:     make(map[string]InputEntry),
		prevButtons:  make(map[string]InputEntry),
		snapshotPath: snapshotPath,
	}
}

// BeginKeyHold records a pending intent to hold key and persists atomically BEFORE OS submission.
// If persistence fails, the in-memory entry is rolled back so the caller fails closed.
func (l *InputLedger) BeginKeyHold(epoch uint64, key string) (uint64, error) {
	if !ValidKeyToken(key) {
		return 0, fmt.Errorf("%w: %q", ErrInvalidInputToken, key)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.ownedKeys[key]; !exists && len(l.ownedKeys) >= maxLedgerEntries {
		return 0, ErrLedgerCapacity
	}
	prev, hadPrev := l.ownedKeys[key]
	prevEpoch := l.epoch
	l.nextGen++
	gen := l.nextGen
	l.epoch = epoch
	l.ownedKeys[key] = InputEntry{
		Name:       key,
		State:      InputPending,
		Generation: gen,
		UpdatedAt:  time.Now().UTC(),
	}
	if err := l.persistLocked(); err != nil {
		if hadPrev {
			l.ownedKeys[key] = prev
		} else {
			delete(l.ownedKeys, key)
		}
		l.epoch = prevEpoch
		return 0, err
	}
	if hadPrev && prev.State != InputPending {
		l.prevKeys[key] = prev
	} else {
		delete(l.prevKeys, key)
	}
	return gen, nil
}

// ConfirmKeyHold transitions a pending key hold to verified InputOwned after OS submission succeeds.
func (l *InputLedger) ConfirmKeyHold(epoch uint64, key string, gen uint64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur, ok := l.ownedKeys[key]
	if !ok || cur.Generation != gen {
		return ErrStaleHoldGeneration
	}
	cur.State = InputOwned
	cur.UpdatedAt = time.Now().UTC()
	l.epoch = epoch
	l.ownedKeys[key] = cur
	delete(l.prevKeys, key)
	return l.persistLocked()
}

// MarkKeyUnknown transitions a pending key hold to InputUnknown when the OS outcome is indeterminate,
// ensuring supervisor/takeover cleanup will still attempt to release it.
func (l *InputLedger) MarkKeyUnknown(epoch uint64, key string, gen uint64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur, ok := l.ownedKeys[key]
	if !ok || cur.Generation != gen {
		return ErrStaleHoldGeneration
	}
	cur.State = InputUnknown
	cur.UpdatedAt = time.Now().UTC()
	l.epoch = epoch
	l.ownedKeys[key] = cur
	delete(l.prevKeys, key)
	return l.persistLocked()
}

// CancelPendingKey removes a pending key hold when OS submission did NOT happen or failed cleanly,
// restoring any previously owned hold rather than silently losing ownership tracking (ZCode #11).
func (l *InputLedger) CancelPendingKey(epoch uint64, key string, gen uint64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur, ok := l.ownedKeys[key]
	if !ok || cur.Generation != gen || cur.State != InputPending {
		return nil
	}
	if prev, hadPrev := l.prevKeys[key]; hadPrev {
		l.ownedKeys[key] = prev
		delete(l.prevKeys, key)
	} else {
		delete(l.ownedKeys, key)
	}
	l.epoch = epoch
	return l.persistLocked()
}

// BeginButtonHold records a pending intent to hold a mouse button and persists atomically.
func (l *InputLedger) BeginButtonHold(epoch uint64, button string) (uint64, error) {
	if !ValidMouseButton(button) {
		return 0, fmt.Errorf("%w: %q", ErrInvalidInputToken, button)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.ownedButtons[button]; !exists && len(l.ownedButtons) >= maxLedgerEntries {
		return 0, ErrLedgerCapacity
	}
	prev, hadPrev := l.ownedButtons[button]
	prevEpoch := l.epoch
	l.nextGen++
	gen := l.nextGen
	l.epoch = epoch
	l.ownedButtons[button] = InputEntry{
		Name:       button,
		State:      InputPending,
		Generation: gen,
		UpdatedAt:  time.Now().UTC(),
	}
	if err := l.persistLocked(); err != nil {
		if hadPrev {
			l.ownedButtons[button] = prev
		} else {
			delete(l.ownedButtons, button)
		}
		l.epoch = prevEpoch
		return 0, err
	}
	if hadPrev && prev.State != InputPending {
		l.prevButtons[button] = prev
	} else {
		delete(l.prevButtons, button)
	}
	return gen, nil
}

// ConfirmButtonHold transitions a pending button hold to verified InputOwned.
func (l *InputLedger) ConfirmButtonHold(epoch uint64, button string, gen uint64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur, ok := l.ownedButtons[button]
	if !ok || cur.Generation != gen {
		return ErrStaleHoldGeneration
	}
	cur.State = InputOwned
	cur.UpdatedAt = time.Now().UTC()
	l.epoch = epoch
	l.ownedButtons[button] = cur
	delete(l.prevButtons, button)
	return l.persistLocked()
}

// MarkButtonUnknown marks an indeterminate button hold so recovery will still release it.
func (l *InputLedger) MarkButtonUnknown(epoch uint64, button string, gen uint64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur, ok := l.ownedButtons[button]
	if !ok || cur.Generation != gen {
		return ErrStaleHoldGeneration
	}
	cur.State = InputUnknown
	cur.UpdatedAt = time.Now().UTC()
	l.epoch = epoch
	l.ownedButtons[button] = cur
	delete(l.prevButtons, button)
	return l.persistLocked()
}

// CancelPendingButton removes a pending button hold when OS submission did NOT occur,
// restoring any prior owned entry if this was a re-hold (ZCode #11).
func (l *InputLedger) CancelPendingButton(epoch uint64, button string, gen uint64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cur, ok := l.ownedButtons[button]
	if !ok || cur.Generation != gen || cur.State != InputPending {
		return nil
	}
	if prev, hadPrev := l.prevButtons[button]; hadPrev {
		l.ownedButtons[button] = prev
		delete(l.prevButtons, button)
	} else {
		delete(l.ownedButtons, button)
	}
	l.epoch = epoch
	return l.persistLocked()
}

// MarkKeyDown records a confirmed app-owned key hold.
func (l *InputLedger) MarkKeyDown(epoch uint64, key string) error {
	gen, err := l.BeginKeyHold(epoch, key)
	if err != nil {
		return err
	}
	return l.ConfirmKeyHold(epoch, key, gen)
}

// MarkKeyUp records that this broker released key.
func (l *InputLedger) MarkKeyUp(epoch uint64, key string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.epoch = epoch
	delete(l.ownedKeys, key)
	return l.persistLocked()
}

// MarkButtonDown records a confirmed app-owned mouse button hold.
func (l *InputLedger) MarkButtonDown(epoch uint64, button string) error {
	gen, err := l.BeginButtonHold(epoch, button)
	if err != nil {
		return err
	}
	return l.ConfirmButtonHold(epoch, button, gen)
}

// MarkButtonUp records that this broker released a mouse button.
func (l *InputLedger) MarkButtonUp(epoch uint64, button string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.epoch = epoch
	delete(l.ownedButtons, button)
	return l.persistLocked()
}

// Snapshot returns a deterministic copy of currently owned keys and buttons.
func (l *InputLedger) Snapshot() LedgerSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.snapshotLocked()
}

// HasPendingOrOwned reports whether any keys or buttons still require release.
func (l *InputLedger) HasOwned() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.ownedKeys {
		if e.State.needsRelease() {
			return true
		}
	}
	for _, e := range l.ownedButtons {
		if e.State.needsRelease() {
			return true
		}
	}
	return false
}

// ReleaseOwned invokes releaseButton / releaseKey strictly for inputs owned or indeterminate
// by this app. Entries are ONLY deleted if a non-nil releaser succeeds AND the entry generation
// has not advanced. User-held keys are untouched.
func (l *InputLedger) ReleaseOwned(epoch uint64, releaseKey func(string) error, releaseButton func(string) error) error {
	type target struct {
		name string
		gen  uint64
	}

	l.mu.Lock()
	l.epoch = epoch
	var buttons []target
	for name, entry := range l.ownedButtons {
		if !entry.State.needsRelease() {
			continue
		}
		entry.State = InputReleasePending
		entry.UpdatedAt = time.Now().UTC()
		l.ownedButtons[name] = entry
		buttons = append(buttons, target{name: name, gen: entry.Generation})
	}
	var keys []target
	for name, entry := range l.ownedKeys {
		if !entry.State.needsRelease() {
			continue
		}
		entry.State = InputReleasePending
		entry.UpdatedAt = time.Now().UTC()
		l.ownedKeys[name] = entry
		keys = append(keys, target{name: name, gen: entry.Generation})
	}
	sort.Slice(buttons, func(i, j int) bool { return buttons[i].name < buttons[j].name })
	sort.Slice(keys, func(i, j int) bool { return keys[i].name < keys[j].name })
	l.mu.Unlock()

	var errs []error
	for _, bt := range buttons {
		if releaseButton == nil {
			errs = append(errs, fmt.Errorf("ledger: missing button releaser for %q", bt.name))
			continue
		}
		if err := releaseButton(bt.name); err != nil {
			errs = append(errs, fmt.Errorf("ledger: release button %q: %w", bt.name, err))
			continue
		}
		l.mu.Lock()
		if cur, ok := l.ownedButtons[bt.name]; ok && cur.Generation == bt.gen {
			delete(l.ownedButtons, bt.name)
		}
		l.mu.Unlock()
	}

	for _, kt := range keys {
		if releaseKey == nil {
			errs = append(errs, fmt.Errorf("ledger: missing key releaser for %q", kt.name))
			continue
		}
		if err := releaseKey(kt.name); err != nil {
			errs = append(errs, fmt.Errorf("ledger: release key %q: %w", kt.name, err))
			continue
		}
		l.mu.Lock()
		if cur, ok := l.ownedKeys[kt.name]; ok && cur.Generation == kt.gen {
			delete(l.ownedKeys, kt.name)
		}
		l.mu.Unlock()
	}

	l.mu.Lock()
	persistErr := l.persistLocked()
	l.mu.Unlock()

	if len(errs) == 0 {
		return persistErr
	}
	return errors.Join(errors.Join(errs...), persistErr)
}

// ReadSnapshot loads and strictly validates a persisted LedgerSnapshot for supervisor crash recovery.
func ReadSnapshot(path string) (LedgerSnapshot, error) {
	return ReadSnapshotForSession(path, "")
}

// ReadSnapshotForSession loads a snapshot and optionally requires SessionID to match expectedSessionID.
func ReadSnapshotForSession(path, expectedSessionID string) (LedgerSnapshot, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return LedgerSnapshot{}, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return LedgerSnapshot{}, fmt.Errorf("%w: refusing symlink snapshot", ErrInvalidSnapshot)
	}
	if fi.IsDir() {
		return LedgerSnapshot{}, fmt.Errorf("%w: snapshot path is directory", ErrInvalidSnapshot)
	}
	if fi.Size() > maxLedgerSnapshotBytes {
		return LedgerSnapshot{}, fmt.Errorf("%w: snapshot exceeds %d bytes", ErrInvalidSnapshot, maxLedgerSnapshotBytes)
	}

	f, err := os.Open(path)
	if err != nil {
		return LedgerSnapshot{}, err
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, maxLedgerSnapshotBytes+1))
	if err != nil {
		return LedgerSnapshot{}, err
	}
	if len(raw) > maxLedgerSnapshotBytes {
		return LedgerSnapshot{}, fmt.Errorf("%w: snapshot exceeds %d bytes", ErrInvalidSnapshot, maxLedgerSnapshotBytes)
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var snap LedgerSnapshot
	if err := dec.Decode(&snap); err != nil {
		return LedgerSnapshot{}, fmt.Errorf("%w: parse json: %v", ErrInvalidSnapshot, err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return LedgerSnapshot{}, fmt.Errorf("%w: trailing data in snapshot", ErrInvalidSnapshot)
	}

	if snap.Version != ledgerSnapshotVersion {
		return LedgerSnapshot{}, fmt.Errorf("%w: unsupported version %d", ErrInvalidSnapshot, snap.Version)
	}
	if expectedSessionID != "" && snap.SessionID != expectedSessionID {
		return LedgerSnapshot{}, fmt.Errorf("%w: session mismatch", ErrInvalidSnapshot)
	}
	if len(snap.OwnedKeys) > maxLedgerEntries || len(snap.OwnedButtons) > maxLedgerEntries {
		return LedgerSnapshot{}, fmt.Errorf("%w: too many entries", ErrInvalidSnapshot)
	}
	for _, k := range snap.OwnedKeys {
		if !ValidKeyToken(k) {
			return LedgerSnapshot{}, fmt.Errorf("%w: invalid key %q", ErrInvalidSnapshot, k)
		}
	}
	for _, b := range snap.OwnedButtons {
		if !ValidMouseButton(b) {
			return LedgerSnapshot{}, fmt.Errorf("%w: invalid button %q", ErrInvalidSnapshot, b)
		}
	}
	return snap, nil
}

// ValidKeyToken validates that key uses only safe ASCII key-identifier characters.
func ValidKeyToken(key string) bool {
	if key == "" || len(key) > maxInputTokenLen {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		ok := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

// ValidMouseButton validates allowed mouse button names.
func ValidMouseButton(btn string) bool {
	switch btn {
	case "left", "right", "middle", "button4", "button5":
		return true
	default:
		return false
	}
}

func (l *InputLedger) snapshotLocked() LedgerSnapshot {
	keys := make([]string, 0, len(l.ownedKeys))
	keyEntries := make([]InputEntry, 0, len(l.ownedKeys))
	for k, e := range l.ownedKeys {
		keyEntries = append(keyEntries, e)
		if e.State.needsRelease() {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	sort.Slice(keyEntries, func(i, j int) bool { return keyEntries[i].Name < keyEntries[j].Name })

	btns := make([]string, 0, len(l.ownedButtons))
	btnEntries := make([]InputEntry, 0, len(l.ownedButtons))
	for b, e := range l.ownedButtons {
		btnEntries = append(btnEntries, e)
		if e.State.needsRelease() {
			btns = append(btns, b)
		}
	}
	sort.Strings(btns)
	sort.Slice(btnEntries, func(i, j int) bool { return btnEntries[i].Name < btnEntries[j].Name })

	return LedgerSnapshot{
		Version:       ledgerSnapshotVersion,
		SessionID:     l.sessionID,
		Epoch:         l.epoch,
		UpdatedAt:     time.Now().UTC(),
		OwnedKeys:     keys,
		OwnedButtons:  btns,
		KeyEntries:    keyEntries,
		ButtonEntries: btnEntries,
	}
}

func (l *InputLedger) persistLocked() error {
	if l.snapshotPath == "" {
		return nil
	}
	data, err := json.Marshal(l.snapshotLocked())
	if err != nil {
		return err
	}
	dir := filepath.Dir(l.snapshotPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".ledger-*.tmp")
	if err != nil {
		return err
	}
	tmpName := f.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := replaceFileAtomic(tmpName, l.snapshotPath); err != nil {
		return err
	}
	cleanupTmp = false
	return nil
}
