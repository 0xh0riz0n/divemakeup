// Package config implements Dive Makeup's pure-Go, zero-MyGo configuration schema,
// atomic persistence with corruption recovery, secret-reference hygiene, and immutable
// SessionPolicy snapshots that freeze security-sensitive session parameters.
package config

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	// CurrentSchemaVersion is the active persisted config.json schema version.
	CurrentSchemaVersion = 1

	// DefaultServiceID is the stable OS credential store service name shared across
	// development and packaged builds (never relies on variable App.Name / dev suffixes).
	DefaultServiceID = "com.webcasa.divemakeup"

	// DefaultMaxJPEGBytes caps outbound JPEG payloads to stay comfortably within Qwen3.8
	// image.append Base64 limits (256 KiB Base64 ~= 192 KiB raw JPEG).
	DefaultMaxJPEGBytes = 192 * 1024
	MinJPEGBytes        = 24 * 1024
	MaxJPEGBytesCeiling = 2 * 1024 * 1024

	maxExtraKeywords     = 64
	maxExtraKeywordLen   = 64
	maxAuthorizedDispIDs = 32
	maxDisplayIDLen      = 128
	maxWorkspaceIDLen    = 128
	maxModelNameLen      = 128
	defaultTogglePTTSecs = 45
)

var (
	// ErrInvalidConfig reports a configuration validation failure.
	ErrInvalidConfig = errors.New("config: invalid configuration")

	// ErrUnsupportedSchemaVersion reports a config file written by a newer/unknown schema version.
	ErrUnsupportedSchemaVersion = errors.New("config: unsupported schema version")

	// ErrDisallowedEndpoint reports an unverified or non-wss provider endpoint.
	ErrDisallowedEndpoint = errors.New("config: only official verified wss:// endpoints are allowed in M1")

	// ErrInlineSecretForbidden reports an attempt to persist raw secrets inside config.json.
	ErrInlineSecretForbidden = errors.New("config: inline secrets are forbidden in config.json; use OS secret store")

	// ErrInvalidSecretKey reports an unallowlisted or malformed secret store key.
	ErrInvalidSecretKey = errors.New("config: secret key is not in allowlist")

	// ErrSecretNotFound reports that no secret is stored under the requested key.
	ErrSecretNotFound = errors.New("config: secret not found")

	// ErrSecretTooLarge reports a secret exceeding the cross-platform 2560-byte OS limit.
	ErrSecretTooLarge = errors.New("config: secret exceeds cross-platform byte limit")

	// ErrSecretStoreUnsupported reports that no OS credential store is available on this host.
	ErrSecretStoreUnsupported = errors.New("config: OS credential store unsupported on this host")
)

// ProviderID identifies an approved M1 real-time Tutor backend.
type ProviderID string

const (
	ProviderMock   ProviderID = "mock"
	ProviderQwen   ProviderID = "qwen"
	ProviderGemini ProviderID = "gemini"
)

// QwenRegion selects an official verified Alibaba Cloud DashScope realtime endpoint.
type QwenRegion string

const (
	QwenRegionCN   QwenRegion = "cn"
	QwenRegionIntl QwenRegion = "intl"
	QwenRegionUS   QwenRegion = "us"
)

// Official verified M1 endpoints (ADR-0002 & Decision 6: custom endpoints are deferred post-M1).
const (
	EndpointMockLocal = "mock://local"

	// Shared DashScope endpoints apply ONLY to legacy non-3.8 Qwen realtime models.
	EndpointQwenCN   = "wss://dashscope.aliyuncs.com/api-ws/v1/realtime"
	EndpointQwenIntl = "wss://dashscope-intl.aliyuncs.com/api-ws/v1/realtime"
	EndpointQwenUS   = "wss://dashscope-us.aliyuncs.com/api-ws/v1/realtime"

	// Verified workspace-bound MaaS host suffixes required for qwen3.8-omni-flash-realtime (Codex P0-01).
	Qwen38HostSuffixCN   = ".cn-beijing.maas.aliyuncs.com"
	Qwen38HostSuffixIntl = ".ap-southeast-1.maas.aliyuncs.com"
	QwenRealtimePath     = "/api-ws/v1/realtime"

	GeminiLivePath     = "/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent"
	EndpointGeminiLive = "wss://generativelanguage.googleapis.com" + GeminiLivePath

	DefaultQwenModel   = "qwen3.8-omni-flash-realtime"
	DefaultGeminiModel = "gemini-4-live"
)

// ShareConfig controls display sharing defaults. Zero-value ShareMode fails closed.
// AuthorizedDisplayIDs deliberately omits `omitempty` so nil (unrestricted ShareFollowActive)
// and []string{} (explicitly revoked -> fail closed) remain distinct across JSON persistence.
type ShareConfig struct {
	DefaultShareMode     domain.ShareMode `json:"default_share_mode"`
	AuthorizedDisplayIDs []string         `json:"authorized_display_ids"`
	IncludeSecondaryTile bool             `json:"include_secondary_tile"`
}

// AudioOutputRoute identifies the user-selected speaker/headphone output path for optional
// hands-free EchoGate suppression ("" / "unknown" and "speaker" both enforce conservative gating).
type AudioOutputRoute string

const (
	AudioRouteUnknown    AudioOutputRoute = "unknown"
	AudioRouteSpeaker    AudioOutputRoute = "speaker"
	AudioRouteHeadphones AudioOutputRoute = "headphones"
)

// AudioConfig controls optional microphone capture and voice interaction ergonomics.
type AudioConfig struct {
	MicEnabled              bool             `json:"mic_enabled"`
	HandsFreeEnabled        bool             `json:"hands_free_enabled"`
	OutputRoute             AudioOutputRoute `json:"output_route,omitempty"`
	MaxTogglePTTDurationSec int              `json:"max_toggle_ptt_duration_sec"`
	ChimeEnabled            bool             `json:"chime_enabled"`
}

// PrivacyConfig controls user-adjustable privacy preferences while enforcing non-disableable
// hard floors for password managers and OS auth/lock/SecureInput screens.
// Intentionally exposes ZERO self-pollution or masking bypass switches.
type PrivacyConfig struct {
	ProtectTerminals     bool     `json:"protect_terminals"`
	ExtraBlockedKeywords []string `json:"extra_blocked_keywords,omitempty"`
	MaxJPEGBytes         int      `json:"max_jpeg_bytes"`
}

// BudgetConfig controls user-visible BYOK spending guardrails (separate from provider context limits).
type BudgetConfig struct {
	MaxSessionMinutes  int     `json:"max_session_minutes"`
	SoftCostWarningUSD float64 `json:"soft_cost_warning_usd"`
	HardCostLimitUSD   float64 `json:"hard_cost_limit_usd"`
}

// UIConfig holds non-sensitive interface preferences and TCC restart resume flags.
type UIConfig struct {
	Language            string `json:"language"`
	Theme               string `json:"theme,omitempty"` // "light" (default), "dark", or "system"
	ReduceMotion        bool   `json:"reduce_motion"`
	OnboardingCompleted bool   `json:"onboarding_completed"`
	PendingTCCRestart   bool   `json:"pending_tcc_restart"`
}

// ProviderConfig selects the cloud or offline mock provider without ever storing raw API keys.
type ProviderConfig struct {
	Active      ProviderID `json:"active"`
	QwenRegion  QwenRegion `json:"qwen_region"`
	QwenModel   string     `json:"qwen_model"`
	WorkspaceID string     `json:"workspace_id,omitempty"`
	GeminiModel string     `json:"gemini_model"`
}

// Config is the persisted, secret-free Dive Makeup application configuration (Schema v1).
type Config struct {
	SchemaVersion int            `json:"schema_version"`
	Provider      ProviderConfig `json:"provider"`
	Share         ShareConfig    `json:"share"`
	Audio         AudioConfig    `json:"audio"`
	Privacy       PrivacyConfig  `json:"privacy"`
	Budget        BudgetConfig   `json:"budget"`
	UI            UIConfig       `json:"ui"`
}

// DefaultConfig returns a conservative, safe-by-default M1 configuration:
// offline Mock provider until BYOK is configured, SharePinnedDisplay, PTT (hands-free off),
// terminal protection enabled, and bounded JPEG/cost defaults.
func DefaultConfig() Config {
	return Config{
		SchemaVersion: CurrentSchemaVersion,
		Provider: ProviderConfig{
			Active:      ProviderMock,
			QwenRegion:  QwenRegionCN,
			QwenModel:   DefaultQwenModel,
			GeminiModel: DefaultGeminiModel,
		},
		Share: ShareConfig{
			DefaultShareMode:     domain.SharePinnedDisplay,
			IncludeSecondaryTile: false,
		},
		Audio: AudioConfig{
			MicEnabled:              true,
			HandsFreeEnabled:        false,
			OutputRoute:             AudioRouteUnknown,
			MaxTogglePTTDurationSec: defaultTogglePTTSecs,
			ChimeEnabled:            true,
		},
		Privacy: PrivacyConfig{
			ProtectTerminals: true,
			MaxJPEGBytes:     DefaultMaxJPEGBytes,
		},
		Budget: BudgetConfig{
			MaxSessionMinutes:  60,
			SoftCostWarningUSD: 1.00,
			HardCostLimitUSD:   5.00,
		},
		UI: UIConfig{
			Language:            "zh",
			Theme:               "light",
			ReduceMotion:        false,
			OnboardingCompleted: false,
			PendingTCCRestart:   false,
		},
	}
}

// Clone returns a deep copy of Config so callers cannot mutate shared slices.
func (c Config) Clone() Config {
	out := c
	out.Share.AuthorizedDisplayIDs = slices.Clone(c.Share.AuthorizedDisplayIDs)
	out.Privacy.ExtraBlockedKeywords = slices.Clone(c.Privacy.ExtraBlockedKeywords)
	return out
}

// Validate checks every schema, allowlist, finiteness, and safety bound in Config.
func (c Config) Validate() error {
	if c.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("%w: got %d want %d", ErrUnsupportedSchemaVersion, c.SchemaVersion, CurrentSchemaVersion)
	}
	switch c.Provider.Active {
	case ProviderMock, ProviderQwen, ProviderGemini:
	default:
		return fmt.Errorf("%w: unsupported provider %q", ErrInvalidConfig, c.Provider.Active)
	}
	switch c.Provider.QwenRegion {
	case QwenRegionCN, QwenRegionIntl, QwenRegionUS:
	default:
		return fmt.Errorf("%w: unsupported qwen region %q", ErrInvalidConfig, c.Provider.QwenRegion)
	}
	if err := validateShortIdentifier("qwen_model", c.Provider.QwenModel, maxModelNameLen, true); err != nil {
		return err
	}
	if err := validateShortIdentifier("gemini_model", c.Provider.GeminiModel, maxModelNameLen, true); err != nil {
		return err
	}
	if err := validateShortIdentifier("workspace_id", c.Provider.WorkspaceID, maxWorkspaceIDLen, false); err != nil {
		return err
	}
	if c.Provider.Active == ProviderQwen && RequiresWorkspaceEndpoint(c.Provider.ActiveModel()) {
		if strings.TrimSpace(c.Provider.WorkspaceID) != "" {
			if err := ValidateWorkspaceDNSLabel(c.Provider.WorkspaceID); err != nil {
				return fmt.Errorf("%w: qwen3.8-omni-flash-realtime workspace_id must be a valid DNS label: %v", ErrInvalidConfig, err)
			}
		}
		if c.Provider.QwenRegion != QwenRegionCN && c.Provider.QwenRegion != QwenRegionIntl {
			return fmt.Errorf("%w: qwen3.8-omni-flash-realtime is verified only for cn and intl regions", ErrInvalidConfig)
		}
	}

	switch c.Share.DefaultShareMode {
	case domain.ShareDisabled, domain.SharePinnedDisplay, domain.ShareFollowActive, domain.ShareExplicitDisplays:
	case domain.ShareSingleWindow:
		return fmt.Errorf("%w: ShareSingleWindow is not supported in M1", ErrInvalidConfig)
	default:
		return fmt.Errorf("%w: unknown share mode %d", ErrInvalidConfig, c.Share.DefaultShareMode)
	}
	if len(c.Share.AuthorizedDisplayIDs) > maxAuthorizedDispIDs {
		return fmt.Errorf("%w: too many authorized_display_ids (max %d)", ErrInvalidConfig, maxAuthorizedDispIDs)
	}
	for _, id := range c.Share.AuthorizedDisplayIDs {
		if err := validateShortIdentifier("authorized_display_id", id, maxDisplayIDLen, true); err != nil {
			return err
		}
	}

	if c.Audio.MaxTogglePTTDurationSec < 5 || c.Audio.MaxTogglePTTDurationSec > 120 {
		return fmt.Errorf("%w: max_toggle_ptt_duration_sec must be in [5, 120]", ErrInvalidConfig)
	}
	switch c.Audio.OutputRoute {
	case "", AudioRouteUnknown, AudioRouteSpeaker, AudioRouteHeadphones:
	default:
		return fmt.Errorf("%w: unsupported audio output_route %q", ErrInvalidConfig, c.Audio.OutputRoute)
	}

	if c.Privacy.MaxJPEGBytes < MinJPEGBytes || c.Privacy.MaxJPEGBytes > MaxJPEGBytesCeiling {
		return fmt.Errorf("%w: max_jpeg_bytes must be in [%d, %d]", ErrInvalidConfig, MinJPEGBytes, MaxJPEGBytesCeiling)
	}
	if len(c.Privacy.ExtraBlockedKeywords) > maxExtraKeywords {
		return fmt.Errorf("%w: too many extra_blocked_keywords (max %d)", ErrInvalidConfig, maxExtraKeywords)
	}
	for _, kw := range c.Privacy.ExtraBlockedKeywords {
		t := strings.TrimSpace(kw)
		if t == "" || len(t) > maxExtraKeywordLen {
			return fmt.Errorf("%w: invalid extra_blocked_keyword length", ErrInvalidConfig)
		}
	}

	if c.Budget.MaxSessionMinutes < 1 || c.Budget.MaxSessionMinutes > 480 {
		return fmt.Errorf("%w: max_session_minutes must be in [1, 480]", ErrInvalidConfig)
	}
	if math.IsNaN(c.Budget.SoftCostWarningUSD) || math.IsInf(c.Budget.SoftCostWarningUSD, 0) || c.Budget.SoftCostWarningUSD < 0 {
		return fmt.Errorf("%w: invalid soft_cost_warning_usd", ErrInvalidConfig)
	}
	if math.IsNaN(c.Budget.HardCostLimitUSD) || math.IsInf(c.Budget.HardCostLimitUSD, 0) || c.Budget.HardCostLimitUSD < 0 {
		return fmt.Errorf("%w: invalid hard_cost_limit_usd", ErrInvalidConfig)
	}
	if c.Budget.HardCostLimitUSD > 0 && c.Budget.SoftCostWarningUSD > c.Budget.HardCostLimitUSD {
		return fmt.Errorf("%w: soft_cost_warning_usd cannot exceed hard_cost_limit_usd", ErrInvalidConfig)
	}

	switch c.UI.Language {
	case "zh", "en":
	default:
		return fmt.Errorf("%w: unsupported language %q", ErrInvalidConfig, c.UI.Language)
	}
	switch strings.ToLower(strings.TrimSpace(c.UI.Theme)) {
	case "", "light", "dark", "system":
	default:
		return fmt.Errorf("%w: unsupported theme %q", ErrInvalidConfig, c.UI.Theme)
	}

	if _, err := ResolveVerifiedEndpoint(c.Provider); err != nil {
		return err
	}
	return nil
}

// ActiveModel returns the model identifier for the active provider.
func (p ProviderConfig) ActiveModel() string {
	switch p.Active {
	case ProviderQwen:
		return strings.TrimSpace(p.QwenModel)
	case ProviderGemini:
		return strings.TrimSpace(p.GeminiModel)
	case ProviderMock:
		return "mock-tutor-v1"
	default:
		return ""
	}
}

// ActiveSecretKey returns the allowlisted OS secret store key required by the active provider,
// or empty string for offline ProviderMock.
func (p ProviderConfig) ActiveSecretKey() SecretKey {
	switch p.Active {
	case ProviderQwen:
		return SecretKeyQwenAPIKey
	case ProviderGemini:
		return SecretKeyGeminiAPIKey
	default:
		return ""
	}
}

// RequiresWorkspaceEndpoint reports whether model requires a workspace-bound MaaS hostname
// ({WorkspaceId}.{region}.maas.aliyuncs.com) rather than legacy shared DashScope hosts.
func RequiresWorkspaceEndpoint(model string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "qwen3.8-")
}

// ValidateWorkspaceDNSLabel validates that id is a strict single ASCII DNS label (RFC 1123,
// 1..63 chars, [a-zA-Z0-9-], no leading/trailing hyphen, no dots or whitespace).
func ValidateWorkspaceDNSLabel(id string) error {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || trimmed != id {
		return errors.New("workspace_id must be a non-empty single DNS label without surrounding whitespace")
	}
	if len(id) > 63 {
		return errors.New("workspace_id exceeds 63-byte DNS label limit")
	}
	if id[0] == '-' || id[len(id)-1] == '-' {
		return errors.New("workspace_id must not start or end with '-'")
	}
	for i := 0; i < len(id); i++ {
		ch := id[i]
		ok := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-'
		if !ok {
			return errors.New("workspace_id contains disallowed DNS label characters")
		}
	}
	return nil
}

// ResolveVerifiedEndpoint returns the exact official verified WebSocket endpoint for p,
// enforcing workspace-bound MaaS hostnames for qwen3.8-omni-flash-realtime and rejecting
// unverified model-region combinations, invalid DNS labels, non-wss schemes, or credentials.
func ResolveVerifiedEndpoint(p ProviderConfig) (string, error) {
	switch p.Active {
	case ProviderMock:
		return EndpointMockLocal, nil
	case ProviderQwen:
		var raw string
		if RequiresWorkspaceEndpoint(p.ActiveModel()) {
			if strings.TrimSpace(p.WorkspaceID) != "" {
				if err := ValidateWorkspaceDNSLabel(p.WorkspaceID); err != nil {
					return "", fmt.Errorf("%w: %v", ErrDisallowedEndpoint, err)
				}
				ws := strings.ToLower(p.WorkspaceID)
				switch p.QwenRegion {
				case QwenRegionCN:
					raw = "wss://" + ws + Qwen38HostSuffixCN + QwenRealtimePath
				case QwenRegionIntl:
					raw = "wss://" + ws + Qwen38HostSuffixIntl + QwenRealtimePath
				default:
					return "", fmt.Errorf("%w: qwen3.8-omni-flash-realtime unsupported in region %q", ErrDisallowedEndpoint, p.QwenRegion)
				}
			} else {
				// Official shared DashScope endpoint verified live for standard platform.qianwenai.com keys.
				switch p.QwenRegion {
				case QwenRegionCN:
					raw = EndpointQwenCN
				case QwenRegionIntl:
					raw = EndpointQwenIntl
				default:
					return "", fmt.Errorf("%w: qwen3.8-omni-flash-realtime unsupported in region %q", ErrDisallowedEndpoint, p.QwenRegion)
				}
			}
		} else {
			switch p.QwenRegion {
			case QwenRegionCN:
				raw = EndpointQwenCN
			case QwenRegionIntl:
				raw = EndpointQwenIntl
			case QwenRegionUS:
				raw = EndpointQwenUS
			default:
				return "", fmt.Errorf("%w: unknown qwen region %q", ErrDisallowedEndpoint, p.QwenRegion)
			}
		}
		if err := VerifyOfficialWSSEndpoint(raw); err != nil {
			return "", err
		}
		return raw, nil
	case ProviderGemini:
		if err := VerifyOfficialWSSEndpoint(EndpointGeminiLive); err != nil {
			return "", err
		}
		return EndpointGeminiLive, nil
	default:
		return "", fmt.Errorf("%w: unknown provider %q", ErrDisallowedEndpoint, p.Active)
	}
}

var officialVerifiedHostPaths = map[string]string{
	"dashscope.aliyuncs.com":            QwenRealtimePath,
	"dashscope-intl.aliyuncs.com":       QwenRealtimePath,
	"dashscope-us.aliyuncs.com":         QwenRealtimePath,
	"generativelanguage.googleapis.com": GeminiLivePath,
}

// VerifyOfficialWSSEndpoint strictly enforces wss://, default TLS port (no explicit custom port),
// no userinfo credentials, no query/fragment/ForceQuery delimiters, and canonical escaped paths
// matching either an exact verified shared host+path or a strict single-DNS-label workspace MaaS host+path.
func VerifyOfficialWSSEndpoint(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: malformed url", ErrDisallowedEndpoint)
	}
	if u.Scheme != "wss" {
		return fmt.Errorf("%w: scheme is not wss", ErrDisallowedEndpoint)
	}
	if u.User != nil {
		return fmt.Errorf("%w: url userinfo credentials forbidden", ErrDisallowedEndpoint)
	}
	if u.Port() != "" {
		return fmt.Errorf("%w: custom ports forbidden on official endpoints", ErrDisallowedEndpoint)
	}
	if u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%w: base endpoint must not contain query or fragment", ErrDisallowedEndpoint)
	}
	host := strings.ToLower(u.Hostname())
	// Compare canonical EscapedPath() so percent-encoded separators (e.g. %2F, %2e) can never bypass path checks (Codex P2-05).
	escapedPath := u.EscapedPath()
	if wantPath, ok := officialVerifiedHostPaths[host]; ok {
		if escapedPath == wantPath && u.Path == wantPath {
			return nil
		}
		return fmt.Errorf("%w: endpoint path is not in M1 official allowlist", ErrDisallowedEndpoint)
	}
	for _, suffix := range []string{Qwen38HostSuffixCN, Qwen38HostSuffixIntl} {
		if strings.HasSuffix(host, suffix) && escapedPath == QwenRealtimePath && u.Path == QwenRealtimePath {
			label := strings.TrimSuffix(host, suffix)
			if ValidateWorkspaceDNSLabel(label) == nil {
				return nil
			}
		}
	}
	return fmt.Errorf("%w: endpoint host is not in M1 official allowlist", ErrDisallowedEndpoint)
}

func validateShortIdentifier(field, val string, maxLen int, required bool) error {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		if required {
			return fmt.Errorf("%w: %s is required", ErrInvalidConfig, field)
		}
		return nil
	}
	if len(trimmed) > maxLen {
		return fmt.Errorf("%w: %s exceeds %d bytes", ErrInvalidConfig, field, maxLen)
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f || r == '\n' || r == '\r' || r == '\t' {
			return fmt.Errorf("%w: %s contains control characters", ErrInvalidConfig, field)
		}
	}
	return nil
}

// NormalizeShareSelection maps an explicit UI display selection into a strictly honest ShareConfig
// whose AuthorizedDisplayIDs is ALWAYS non-nil ([]string{} when empty, NEVER JSON null):
//   - 0 displays -> ShareDisabled + []string{} (fail-closed, stops sharing immediately)
//   - 1 display  -> SharePinnedDisplay + []string{id} (IncludeSecondaryTile=false)
//   - >=2 displays -> ShareExplicitDisplays + sorted unique []string{...} (IncludeSecondaryTile=true)
func NormalizeShareSelection(selectedIDs []string) ShareConfig {
	ids := normalizeUniqueIDs(selectedIDs)
	if ids == nil {
		ids = []string{}
	}
	switch len(ids) {
	case 0:
		return ShareConfig{
			DefaultShareMode:     domain.ShareDisabled,
			AuthorizedDisplayIDs: []string{},
			IncludeSecondaryTile: false,
		}
	case 1:
		return ShareConfig{
			DefaultShareMode:     domain.SharePinnedDisplay,
			AuthorizedDisplayIDs: ids,
			IncludeSecondaryTile: false,
		}
	default:
		return ShareConfig{
			DefaultShareMode:     domain.ShareExplicitDisplays,
			AuthorizedDisplayIDs: ids,
			IncludeSecondaryTile: true,
		}
	}
}

// ApplyDisplaySelection handles toggling one display checkbox in Settings while eliminating
// ShareFollowActive(nil) privilege escalation and SharePinnedDisplay silent-ignore bugs (Pi P0-2, ZCode P1-1):
//   - If cur is ShareFollowActive with nil AuthorizedDisplayIDs, toggling any display FIRST materializes
//     the currently visible displays into an explicit non-nil slice so unchecking a display NEVER keeps nil.
//   - Checking a 2nd+ display automatically migrates SharePinnedDisplay -> ShareExplicitDisplays.
//   - Unchecking the last remaining display returns ShareDisabled + []string{} and hasAuthorized=false.
func ApplyDisplaySelection(cur ShareConfig, visibleDisplayIDs []string, toggledID string, selected bool) (ShareConfig, bool) {
	target := strings.TrimSpace(toggledID)
	visible := normalizeUniqueIDs(visibleDisplayIDs)

	var current []string
	if cur.DefaultShareMode == domain.ShareFollowActive && cur.AuthorizedDisplayIDs == nil {
		current = slices.Clone(visible)
	} else {
		current = normalizeUniqueIDs(cur.AuthorizedDisplayIDs)
	}

	set := make(map[string]struct{}, len(current)+1)
	for _, id := range current {
		set[id] = struct{}{}
	}
	if target != "" {
		if selected {
			set[target] = struct{}{}
		} else {
			delete(set, target)
		}
	}

	nextIDs := make([]string, 0, len(set))
	for id := range set {
		nextIDs = append(nextIDs, id)
	}
	next := NormalizeShareSelection(nextIDs)
	return next, next.DefaultShareMode != domain.ShareDisabled && len(next.AuthorizedDisplayIDs) > 0
}

// ValidateAuthorizedDisplaysAgainstTopology intersects configured displays against the live OS topology
// so stale numeric display IDs are NEVER blindly inherited across restarts or hot-unplugs (Pi P1-7).
func ValidateAuthorizedDisplaysAgainstTopology(cfg ShareConfig, visibleDisplayIDs []string) (validIDs []string, missingIDs []string, hasAuthorized bool) {
	visible := make(map[string]struct{}, len(visibleDisplayIDs))
	for _, id := range normalizeUniqueIDs(visibleDisplayIDs) {
		visible[id] = struct{}{}
	}
	if cfg.DefaultShareMode == domain.ShareDisabled || len(visible) == 0 {
		return []string{}, normalizeUniqueIDs(cfg.AuthorizedDisplayIDs), false
	}
	if cfg.DefaultShareMode == domain.ShareFollowActive && cfg.AuthorizedDisplayIDs == nil {
		all := normalizeUniqueIDs(visibleDisplayIDs)
		return all, []string{}, len(all) > 0
	}
	validIDs = []string{}
	missingIDs = []string{}
	for _, id := range normalizeUniqueIDs(cfg.AuthorizedDisplayIDs) {
		if _, ok := visible[id]; ok {
			validIDs = append(validIDs, id)
		} else {
			missingIDs = append(missingIDs, id)
		}
	}
	if cfg.DefaultShareMode == domain.SharePinnedDisplay {
		return validIDs, missingIDs, len(validIDs) == 1 && len(missingIDs) == 0
	}
	if cfg.DefaultShareMode == domain.ShareExplicitDisplays {
		// Fail closed if ANY explicitly authorized display vanished so silent subset drift cannot occur (Pi P2-7).
		return validIDs, missingIDs, len(validIDs) > 0 && len(missingIDs) == 0
	}
	return validIDs, missingIDs, len(validIDs) > 0
}
