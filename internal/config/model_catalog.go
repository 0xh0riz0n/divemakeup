package config

import "strings"

// CapabilityState explicitly distinguishes verified support, verified lack of support,
// and unverified/unknown status (never guessing unsupported features as supported).
type CapabilityState string

const (
	CapSupported   CapabilityState = "supported"
	CapUnsupported CapabilityState = "unsupported"
	CapUnknown     CapabilityState = "unknown"
)

// ModelCapabilityEntry records verified modality and tool-calling capabilities for a known model ID.
type ModelCapabilityEntry struct {
	ModelID         string          `json:"model_id"`
	Provider        ProviderID      `json:"provider"`
	AudioInOut      CapabilityState `json:"audio_in_out"`
	ScreenVision    CapabilityState `json:"screen_vision"`
	FunctionCalling CapabilityState `json:"function_calling"`
	TypedTextInput  CapabilityState `json:"typed_text_input"`
	RecommendedTier string          `json:"recommended_tier"`
	HarnessGuidance string          `json:"harness_guidance"`
	VideoFCWarning  string          `json:"video_fc_warning,omitempty"`
}

var knownModelCatalog = []ModelCapabilityEntry{
	{
		ModelID:         DefaultQwenModel,
		Provider:        ProviderQwen,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "primary_realtime",
		HarnessGuidance: "Recommended primary realtime executor for explicit short steps; keep clarification, multi-step decomposition, and post-verification in the harness.",
	},
	{
		ModelID:         DefaultGeminiModel,
		Provider:        ProviderGemini,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "primary_realtime",
		HarnessGuidance: "Recommended primary realtime executor with strong spoken barge-in recovery; pair with harness clarification & L3 planner for ambiguous or long-horizon tasks.",
	},
	{
		ModelID:         DefaultOpenAIModel,
		Provider:        ProviderOpenAI,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "candidate_realtime",
		HarnessGuidance: "Native WebSocket realtime adapter verified against wire contract tests; pair with harness clarification & post-verification.",
	},
	{
		ModelID:         "glm-realtime-flash",
		Provider:        ProviderCustom,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapUnsupported,
		TypedTextInput:  CapUnknown,
		RecommendedTier: "unsupported_video_fc",
		HarnessGuidance: "Do not use for tool-calling screen automation.",
		VideoFCWarning:  "GLM-Realtime Flash lacks Function Calling in video mode; use Qwen3.8-Omni, Gemini 4 Live, or OpenAI Realtime instead.",
	},
	{
		ModelID:         "doubao-seed-realtime-1.0",
		Provider:        ProviderCustom,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapUnsupported,
		RecommendedTier: "limited_realtime",
		HarnessGuidance: "Typed text input unsupported and multi-step tool arguments may corrupt; prefer Qwen3.8-Omni or Gemini 4 Live.",
	},
}

// LookupModelCapability returns known capability metadata for modelID (case-insensitive).
// Unknown models return an entry populated with CapUnknown (never falsely claiming support).
func LookupModelCapability(modelID string) (ModelCapabilityEntry, bool) {
	norm := strings.ToLower(strings.TrimSpace(modelID))
	for _, entry := range knownModelCatalog {
		if strings.ToLower(entry.ModelID) == norm {
			return entry, true
		}
	}
	if strings.Contains(norm, "glm-realtime") {
		for _, entry := range knownModelCatalog {
			if entry.ModelID == "glm-realtime-flash" {
				cp := entry
				cp.ModelID = strings.TrimSpace(modelID)
				return cp, true
			}
		}
	}
	return ModelCapabilityEntry{
		ModelID:         strings.TrimSpace(modelID),
		AudioInOut:      CapUnknown,
		ScreenVision:    CapUnknown,
		FunctionCalling: CapUnknown,
		TypedTextInput:  CapUnknown,
		RecommendedTier: "custom_unverified",
		HarnessGuidance: "Custom model capabilities are unverified; run connectivity probe and keep M1 Read-Only or Standard approval tier.",
	}, false
}

// KnownRealtimeCatalog returns a copy of all documented realtime model entries.
func KnownRealtimeCatalog() []ModelCapabilityEntry {
	out := make([]ModelCapabilityEntry, len(knownModelCatalog))
	copy(out, knownModelCatalog)
	return out
}
