package control

import (
	"slices"
	"strings"
	"time"
)

const (
	// OnboardingSchemaVersion is the persisted schema version for onboarding.json.
	OnboardingSchemaVersion = 1

	// MaxAutoTCCRestarts caps automatic macOS Screen Recording relaunches to 1 so an ungranted
	// or denied TCC state can NEVER enter an infinite relaunch loop (Pi P1-4).
	MaxAutoTCCRestarts = 1

	// DefaultTCCRestartExpiry bounds how long a pending TCC restart marker remains valid.
	DefaultTCCRestartExpiry = 15 * time.Minute
)

// OnboardingStep represents the 5-step M1 read-only onboarding wizard flow.
type OnboardingStep string

const (
	OnboardingStepWelcome       OnboardingStep = "welcome"
	OnboardingStepPermissions   OnboardingStep = "permissions"
	OnboardingStepProviderSetup OnboardingStep = "provider_setup"
	OnboardingStepPractice      OnboardingStep = "practice"
	OnboardingStepComplete      OnboardingStep = "complete"
)

// PermissionSnapshot carries normalized M1-only permission statuses (Screen Recording + optional Mic).
// Accessibility, Input Monitoring, and Apple Events are intentionally unrepresentable in M1 (ADR-0002).
type PermissionSnapshot struct {
	ScreenRecording string `json:"screen_recording"`
	Microphone      string `json:"microphone"`
}

// ScreenGranted reports whether Screen Recording is explicitly authorized or ungated on this OS.
func (p PermissionSnapshot) ScreenGranted() bool {
	s := strings.ToLower(strings.TrimSpace(p.ScreenRecording))
	return s == "granted" || s == "not_required"
}

// MicGranted reports whether Microphone is explicitly authorized or ungated on this OS.
func (p PermissionSnapshot) MicGranted() bool {
	s := strings.ToLower(strings.TrimSpace(p.Microphone))
	return s == "granted" || s == "not_required"
}

// OnboardingFunnel tracks purely local, zero-PII activation counters.
type OnboardingFunnel struct {
	ShownCount           uint64 `json:"shown_count"`
	StepTransitions      uint64 `json:"step_transitions"`
	ScreenPromptClicks   uint64 `json:"screen_prompt_clicks"`
	MicPromptClicks      uint64 `json:"mic_prompt_clicks"`
	TCCRestartsInitiated uint64 `json:"tcc_restarts_initiated"`
	ProviderSkippedCount uint64 `json:"provider_skipped_count"`
	SandboxAttempts      uint64 `json:"sandbox_attempts"`
	SandboxPasses        uint64 `json:"sandbox_passes"`
	CompletedCount       uint64 `json:"completed_count"`
}

// OnboardingState is the pure-Go, zero-PII, JSON-serializable state of the M1 onboarding wizard.
// Disk I/O lives exclusively in internal/config/onboarding_store.go.
type OnboardingState struct {
	SchemaVersion             int              `json:"schema_version"`
	Step                      OnboardingStep   `json:"step"`
	Completed                 bool             `json:"completed"`
	ProviderSkipped           bool             `json:"provider_skipped"`
	PendingTCCRestart         bool             `json:"pending_tcc_restart"`
	TCCRestartCount           int              `json:"tcc_restart_count"`
	TCCRestartRequestedAtUnix int64            `json:"tcc_restart_requested_at_unix,omitempty"`
	CompletedSandboxes        []string         `json:"completed_sandboxes"`
	Funnel                    OnboardingFunnel `json:"funnel"`
}

// DefaultOnboardingState returns a fresh initial M1 onboarding state starting at Welcome.
func DefaultOnboardingState() OnboardingState {
	return OnboardingState{
		SchemaVersion:      OnboardingSchemaVersion,
		Step:               OnboardingStepWelcome,
		CompletedSandboxes: []string{},
	}
}

// Clone returns a deep copy of OnboardingState.
func (s OnboardingState) Clone() OnboardingState {
	out := s
	if s.CompletedSandboxes == nil {
		out.CompletedSandboxes = []string{}
	} else {
		out.CompletedSandboxes = slices.Clone(s.CompletedSandboxes)
	}
	return out
}

// ValidStep reports whether step is one of the 5 known M1 onboarding steps.
func ValidOnboardingStep(step OnboardingStep) bool {
	switch step {
	case OnboardingStepWelcome, OnboardingStepPermissions, OnboardingStepProviderSetup, OnboardingStepPractice, OnboardingStepComplete:
		return true
	default:
		return false
	}
}

// OnboardingMachine is a pure-Go state machine governing M1 onboarding steps, bounded macOS TCC
// restart recovery, and offline sandbox completion tracking.
type OnboardingMachine struct {
	state  OnboardingState
	expiry time.Duration
	nowFn  func() time.Time
}

// NewOnboardingMachine creates a pure-Go OnboardingMachine from initial state (normalized safely).
func NewOnboardingMachine(initial OnboardingState, nowFn func() time.Time) *OnboardingMachine {
	if nowFn == nil {
		nowFn = time.Now
	}
	st := initial.Clone()
	if st.SchemaVersion != OnboardingSchemaVersion || !ValidOnboardingStep(st.Step) {
		st = DefaultOnboardingState()
	}
	if st.TCCRestartCount < 0 {
		st.TCCRestartCount = 0
	}
	return &OnboardingMachine{
		state:  st,
		expiry: DefaultTCCRestartExpiry,
		nowFn:  nowFn,
	}
}

// State returns a deep copy of the current onboarding state.
func (m *OnboardingMachine) State() OnboardingState {
	return m.state.Clone()
}

// MarkShown records that the onboarding surface was presented to the user.
func (m *OnboardingMachine) MarkShown() {
	m.state.Funnel.ShownCount++
}

// AdvanceFromWelcome moves from Welcome to Permissions.
func (m *OnboardingMachine) AdvanceFromWelcome() OnboardingStep {
	if m.state.Step == OnboardingStepWelcome {
		m.state.Step = OnboardingStepPermissions
		m.state.Funnel.StepTransitions++
	}
	return m.state.Step
}

// RecordScreenPermissionPrompt records a user-initiated click to request/open Screen Recording settings.
func (m *OnboardingMachine) RecordScreenPermissionPrompt() {
	m.state.Funnel.ScreenPromptClicks++
}

// RecordMicPermissionPrompt records a user-initiated click to request/open Microphone settings.
func (m *OnboardingMachine) RecordMicPermissionPrompt() {
	m.state.Funnel.MicPromptClicks++
}

// BeginTCCRestart prepares persisted state BEFORE invoking mygo.App.Relaunch("--after-tcc-restart").
// Hard invariants:
//   - Only permitted on darwin; returns allowed=false on non-darwin.
//   - Hard-capped at MaxAutoTCCRestarts (1) to prevent infinite restart loops when permission remains denied.
//   - Caller MUST atomically persist m.State() to onboarding.json BEFORE calling App.Relaunch,
//     and invoke RollbackState(prevState) if persistence fails so the retry quota is not lost (Pi P2-6).
func (m *OnboardingMachine) BeginTCCRestart(goos string) (allowed bool, issue *Issue) {
	if strings.ToLower(strings.TrimSpace(goos)) != "darwin" {
		return false, nil
	}
	if m.state.TCCRestartCount >= MaxAutoTCCRestarts {
		iss := NewIssue(IssueScreenPermissionRequired)
		return false, &iss
	}
	m.state.Step = OnboardingStepPermissions
	m.state.PendingTCCRestart = true
	m.state.TCCRestartCount++
	m.state.TCCRestartRequestedAtUnix = m.nowFn().UTC().Unix()
	m.state.Funnel.TCCRestartsInitiated++
	return true, nil
}

// BeginManualTCCRestart prepares persisted state for an explicit user-clicked "Restart to Apply"
// action on macOS. Unlike BeginTCCRestart (which caps automated relaunch prompts at MaxAutoTCCRestarts),
// an explicit user button click is never permanently locked out if the user restarted before toggling
// the System Settings switch and now wants to apply the granted permission (Audit P0-1, P1-2).
func (m *OnboardingMachine) BeginManualTCCRestart(goos string) bool {
	if strings.ToLower(strings.TrimSpace(goos)) != "darwin" {
		return false
	}
	m.state.Step = OnboardingStepPermissions
	m.state.PendingTCCRestart = true
	m.state.TCCRestartCount++
	m.state.TCCRestartRequestedAtUnix = m.nowFn().UTC().Unix()
	m.state.Funnel.TCCRestartsInitiated++
	return true
}

// GoBack transitions cleanly to the previous onboarding step when possible (Audit P1-6).
func (m *OnboardingMachine) GoBack() OnboardingStep {
	switch m.state.Step {
	case OnboardingStepPermissions:
		m.state.Step = OnboardingStepWelcome
		m.state.Funnel.StepTransitions++
	case OnboardingStepProviderSetup:
		m.state.Step = OnboardingStepPermissions
		m.state.Funnel.StepTransitions++
	case OnboardingStepPractice:
		m.state.Step = OnboardingStepProviderSetup
		m.state.Funnel.StepTransitions++
	case OnboardingStepComplete:
		m.state.Step = OnboardingStepPractice
		m.state.Funnel.StepTransitions++
	}
	return m.state.Step
}

// RollbackState restores a previously captured state snapshot (e.g. when atomic persistence fails).
func (m *OnboardingMachine) RollbackState(prev OnboardingState) {
	m.state = prev.Clone()
}

// ApplyStartupResume reconciles persisted TCC restart state with the CLI --after-tcc-restart flag
// and an authoritative CheckM1Permission snapshot.
// Hard security invariants (Pi P1-4):
//   - Non-darwin platforms strictly ignore afterTCCFlag and clear any stale PendingTCCRestart.
//   - afterTCCFlag ONLY selects UI resume positioning; it NEVER grants or infers Screen Recording access.
//   - PendingTCCRestart is consumed (cleared) immediately on startup so stale flags cannot replay.
//   - Expired markers (> DefaultTCCRestartExpiry) are cleared cleanly without granting anything.
func (m *OnboardingMachine) ApplyStartupResume(goos string, afterTCCFlag bool, perms PermissionSnapshot) (resumed bool, issue *Issue) {
	isDarwin := strings.ToLower(strings.TrimSpace(goos)) == "darwin"
	wasPending := m.state.PendingTCCRestart
	reqUnix := m.state.TCCRestartRequestedAtUnix

	// Always consume pending restart marker on startup (idempotent consumption).
	m.state.PendingTCCRestart = false
	m.state.TCCRestartRequestedAtUnix = 0

	if !isDarwin {
		return false, nil
	}

	if !afterTCCFlag && !wasPending {
		return false, nil
	}

	// Reject expired pending restart markers cleanly.
	if wasPending && reqUnix > 0 {
		age := m.nowFn().UTC().Sub(time.Unix(reqUnix, 0).UTC())
		if age < 0 || age > m.expiry {
			if !afterTCCFlag {
				return false, nil
			}
		}
	}

	// Sole authority for permission status is perms (from CheckM1Permission), NEVER afterTCCFlag!
	if perms.ScreenGranted() {
		if m.state.Step == OnboardingStepWelcome || m.state.Step == OnboardingStepPermissions {
			m.state.Step = OnboardingStepProviderSetup
			m.state.Funnel.StepTransitions++
		}
		return true, nil
	}

	// Still not granted after restart: stay on Permissions and surface actionable recheck issue
	// (no automatic relaunch loop).
	m.state.Step = OnboardingStepPermissions
	iss := NewIssue(IssueScreenPermissionRequired)
	return true, &iss
}

// AdvanceFromPermissions checks authoritative M1 permissions (Screen Recording + optional Mic).
//   - If allowOfflineSkip is true, allows advancing straight to Practice without Screen Recording.
//   - If Screen Recording is denied/not_determined, stays on Permissions and returns IssueScreenPermissionRequired
//     (or IssueScreenPermissionRestartNeeded on darwin when userGuidedToSettings && TCCRestartCount < MaxAutoTCCRestarts).
//   - Microphone denial NEVER blocks onboarding; it returns ok=true with an advisory IssueMicPermissionDenied.
func (m *OnboardingMachine) AdvanceFromPermissions(
	goos string,
	perms PermissionSnapshot,
	userGuidedToSettings bool,
	allowOfflineSkip bool,
) (ok bool, advisory *Issue) {
	if allowOfflineSkip {
		m.state.Step = OnboardingStepProviderSetup
		m.state.Funnel.StepTransitions++
		return true, nil
	}
	if !perms.ScreenGranted() {
		if strings.ToLower(strings.TrimSpace(goos)) == "darwin" && userGuidedToSettings && m.state.TCCRestartCount < MaxAutoTCCRestarts {
			iss := NewIssue(IssueScreenPermissionRestartNeeded)
			return false, &iss
		}
		iss := NewIssue(IssueScreenPermissionRequired)
		return false, &iss
	}

	m.state.Step = OnboardingStepProviderSetup
	m.state.Funnel.StepTransitions++
	if !perms.MicGranted() {
		iss := NewIssue(IssueMicPermissionDenied)
		return true, &iss
	}
	return true, nil
}

// AdvanceFromProviderSetup progresses to Practice, recording whether the user skipped cloud BYOK setup.
func (m *OnboardingMachine) AdvanceFromProviderSetup(skipped bool) OnboardingStep {
	m.state.ProviderSkipped = skipped
	if skipped {
		m.state.Funnel.ProviderSkippedCount++
	}
	m.state.Step = OnboardingStepPractice
	m.state.Funnel.StepTransitions++
	return m.state.Step
}

// RecordSandboxResult tracks deterministic completion of an offline sandbox exercise.
func (m *OnboardingMachine) RecordSandboxResult(sandboxID string, passed bool) {
	id := strings.TrimSpace(sandboxID)
	if id == "" {
		return
	}
	m.state.Funnel.SandboxAttempts++
	if passed {
		m.state.Funnel.SandboxPasses++
		if !slices.Contains(m.state.CompletedSandboxes, id) {
			m.state.CompletedSandboxes = append(m.state.CompletedSandboxes, id)
			slices.Sort(m.state.CompletedSandboxes)
		}
	}
}

// Finish marks onboarding completed and advances to OnboardingStepComplete.
func (m *OnboardingMachine) Finish() OnboardingState {
	m.state.Step = OnboardingStepComplete
	m.state.Completed = true
	m.state.PendingTCCRestart = false
	m.state.TCCRestartRequestedAtUnix = 0
	m.state.Funnel.CompletedCount++
	m.state.Funnel.StepTransitions++
	return m.state.Clone()
}

// Reset restores onboarding back to Welcome while preserving zero-PII cumulative funnel stats.
func (m *OnboardingMachine) Reset() OnboardingState {
	funnel := m.state.Funnel
	m.state = DefaultOnboardingState()
	m.state.Funnel = funnel
	return m.state.Clone()
}
