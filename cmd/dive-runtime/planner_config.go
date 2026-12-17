package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/decision"
)

type classicPlannerResolveOpts struct {
	ConfigPath   string
	FlagProvider string
	FlagEndpoint string
	FlagModel    string
	FlagKeyEnv   string
	Secrets      config.SecretReader
}

type resolvedClassicPlanner struct {
	Protocol config.CustomProtocol
	Endpoint string
	Model    string
	APIKey   []byte // Caller MUST call config.ZeroBytes(APIKey) once consumed.
	Source   string
}

// normalizeClassicEndpoint maps a base URL (e.g. https://api.deepseek.com/v1) to its exact
// chat-completions or Anthropic messages endpoint while preserving full explicit URLs.
func normalizeClassicEndpoint(rawURL string, protocol config.CustomProtocol) string {
	trimmed := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if protocol == config.CustomProtocolAnthropic {
		if strings.HasSuffix(lower, "/messages") {
			return trimmed
		}
		return trimmed + "/messages"
	}
	if strings.HasSuffix(lower, "/chat/completions") {
		return trimmed
	}
	return trimmed + "/chat/completions"
}

// resolveClassicPlannerSettings wires persisted config.json (L3 Planner or Custom primary fallback)
// and OS Keychain credentials into cmd/dive-runtime while preserving explicit CLI overrides (Astra R05).
func resolveClassicPlannerSettings(opts classicPlannerResolveOpts) (resolvedClassicPlanner, config.Config, error) {
	cfg := config.DefaultConfig()
	explicitCfgPath := strings.TrimSpace(opts.ConfigPath) != ""
	store, sErr := config.NewStore(opts.ConfigPath)
	if sErr != nil {
		if explicitCfgPath {
			return resolvedClassicPlanner{}, cfg, fmt.Errorf("classic planner: open explicit config %q: %w", opts.ConfigPath, sErr)
		}
		return resolvedClassicPlanner{}, cfg, fmt.Errorf("classic planner: resolve default config store: %w", sErr)
	}
	loaded, lErr := store.Load()
	if lErr != nil {
		return resolvedClassicPlanner{}, cfg, fmt.Errorf("classic planner: load config %q: %w", store.Path(), lErr)
	}
	if explicitCfgPath && loaded.CreatedDefault {
		return resolvedClassicPlanner{}, cfg, fmt.Errorf("classic planner: explicit config file %q does not exist", store.Path())
	}
	if loaded.RecoveredFromCorrupt {
		return resolvedClassicPlanner{}, cfg, fmt.Errorf("classic planner: config file %q is corrupt or invalid (refusing silent fallback)", store.Path())
	}
	cfg = loaded.Config

	envKey := func() []byte {
		if name := strings.TrimSpace(opts.FlagKeyEnv); name != "" {
			return bytes.TrimSpace([]byte(os.Getenv(name)))
		}
		return nil
	}

	readKeyWithFallback := func(slot config.SecretKey, endpoint string) ([]byte, error) {
		if k := envKey(); len(k) > 0 {
			return k, nil
		}
		if opts.Secrets != nil && slot != "" {
			k, err := opts.Secrets.Get(slot)
			if err == nil {
				trimmed := bytes.TrimSpace(k)
				out := bytes.Clone(trimmed)
				config.ZeroBytes(k)
				if len(out) > 0 {
					return out, nil
				}
			} else if !config.IsSecretMissing(err) && !errors.Is(err, config.ErrSecretStoreUnsupported) {
				return nil, err
			}
		}
		if config.IsLoopbackEndpoint(endpoint) {
			return nil, nil
		}
		return nil, fmt.Errorf("classic planner: API key missing for remote endpoint (set %s in Keychain or pass -classic-api-key-env)", slot)
	}

	// 1. Explicit CLI endpoint/model override (for scripting, CI, and headless automation).
	if strings.TrimSpace(opts.FlagEndpoint) != "" || strings.TrimSpace(opts.FlagModel) != "" {
		proto := config.CustomProtocolOpenAI
		if strings.EqualFold(strings.TrimSpace(opts.FlagProvider), string(config.CustomProtocolAnthropic)) {
			proto = config.CustomProtocolAnthropic
		}
		ep := normalizeClassicEndpoint(opts.FlagEndpoint, proto)
		model := strings.TrimSpace(opts.FlagModel)
		if ep == "" || model == "" {
			return resolvedClassicPlanner{}, cfg, errors.New("classic planner: both -classic-endpoint and -classic-model are required when overriding via CLI")
		}
		key, err := readKeyWithFallback(config.SecretKeyPlannerAPIKey, ep)
		if err != nil {
			return resolvedClassicPlanner{}, cfg, err
		}
		return resolvedClassicPlanner{
			Protocol: proto,
			Endpoint: ep,
			Model:    model,
			APIKey:   key,
			Source:   "cli",
		}, cfg, nil
	}

	// 2. Persisted independent L3 General Planner (Control Center -> Models & Keys -> General LLM).
	if cfg.Planner.Enabled {
		proto := cfg.Planner.EffectiveProtocol()
		ep := normalizeClassicEndpoint(cfg.Planner.BaseURL, proto)
		model := strings.TrimSpace(cfg.Planner.Model)
		if ep == "" || model == "" {
			return resolvedClassicPlanner{}, cfg, errors.New("classic planner: persisted Planner config is incomplete (BaseURL and Model required)")
		}
		key, err := readKeyWithFallback(config.SecretKeyPlannerAPIKey, ep)
		if err != nil {
			return resolvedClassicPlanner{}, cfg, err
		}
		return resolvedClassicPlanner{
			Protocol: proto,
			Endpoint: ep,
			Model:    model,
			APIKey:   key,
			Source:   "config.planner",
		}, cfg, nil
	}

	// 3. Planner disabled -> honor UI contract ("reuse primary model when disabled") for Custom HTTP primary.
	if cfg.Provider.Active == config.ProviderCustom {
		proto := cfg.Provider.EffectiveCustomProtocol()
		ep := normalizeClassicEndpoint(cfg.Provider.CustomBaseURL, proto)
		model := strings.TrimSpace(cfg.Provider.CustomModel)
		if ep == "" || model == "" {
			return resolvedClassicPlanner{}, cfg, errors.New("classic planner: primary Custom model configuration is incomplete")
		}
		key, err := readKeyWithFallback(config.SecretKeyCustomAPIKey, ep)
		if err != nil {
			return resolvedClassicPlanner{}, cfg, err
		}
		return resolvedClassicPlanner{
			Protocol: proto,
			Endpoint: ep,
			Model:    model,
			APIKey:   key,
			Source:   "config.provider.custom",
		}, cfg, nil
	}

	return resolvedClassicPlanner{}, cfg, fmt.Errorf(
		"classic planner: independent L3 Planner is disabled and primary provider %q is a Realtime WebSocket tutor; enable L3 General LLM in Settings -> Models & Keys or pass -classic-endpoint/-classic-model",
		cfg.Provider.Active,
	)
}

// buildRuntimeDecisionRouter builds a live L0/L1 decision.Router from persisted config.Decision and secrets
// for cmd/dive-runtime (Astra R04 & R05). Falls back cleanly to L0 local heuristics if credentials are absent.
func buildRuntimeDecisionRouter(cfg config.DecisionConfig, secrets config.SecretReader) decision.Engine {
	localFallback := decision.NewRouter(decision.RouterOptions{
		Strategy: decision.StrategyLocalFirst,
		Cache:    decision.NewCache(256, 5*time.Second, nil),
	})
	if cfg.EffectiveStrategy() == config.DecisionStrategyLocalOnly || cfg.EffectiveBackend() == config.DecisionBackendLocal {
		return localFallback
	}
	strat := decision.StrategyLocalFirst
	if cfg.EffectiveStrategy() == config.DecisionStrategyHybrid {
		strat = decision.StrategyHybrid
	}
	opts := decision.RouterOptions{
		Strategy: strat,
		Cache:    decision.NewCache(256, 5*time.Second, nil),
	}
	switch cfg.EffectiveBackend() {
	case config.DecisionBackendGemini:
		if secrets == nil {
			return localFallback
		}
		eng, err := decision.NewGeminiDecisionEngine(decision.GeminiDecisionOptions{
			Model: cfg.ActiveModel(),
			Secret: func() ([]byte, error) {
				if k, err := secrets.Get(config.SecretKeyDecisionGeminiAPIKey); err == nil && len(k) > 0 {
					return k, nil
				}
				return secrets.Get(config.SecretKeyGeminiAPIKey)
			},
		})
		if err != nil {
			return localFallback
		}
		opts.L1Dedicated = eng
		return decision.NewRouter(opts)
	case config.DecisionBackendClef:
		if secrets == nil {
			return localFallback
		}
		eng, err := decision.NewClefDecisionEngine(decision.ClefDecisionOptions{
			AccountID: strings.TrimSpace(cfg.ClefAccountID),
			Model:     cfg.ActiveModel(),
			Secret: func() ([]byte, error) {
				return secrets.Get(config.SecretKeyDecisionClefAPIKey)
			},
		})
		if err != nil {
			return localFallback
		}
		opts.L1Dedicated = eng
		return decision.NewRouter(opts)
	case config.DecisionBackendStructured:
		ep := normalizeClassicEndpoint(cfg.StructuredURL, config.CustomProtocolOpenAI)
		eng, err := decision.NewStructuredDecisionEngine(decision.StructuredDecisionOptions{
			Endpoint: ep,
			Model:    cfg.ActiveModel(),
			Secret: func() ([]byte, error) {
				if secrets == nil {
					if config.IsLoopbackEndpoint(ep) {
						return nil, nil
					}
					return nil, config.ErrSecretStoreUnsupported
				}
				k, err := secrets.Get(config.SecretKeyDecisionCustomAPIKey)
				if err != nil && config.IsSecretMissing(err) && config.IsLoopbackEndpoint(ep) {
					return nil, nil
				}
				return k, err
			},
		})
		if err != nil {
			return localFallback
		}
		opts.L2Structured = eng
		return decision.NewRouter(opts)
	default:
		return localFallback
	}
}
