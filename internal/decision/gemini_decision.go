package decision

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	// DefaultGeminiDecisionEndpoint is Google AI Studio's verified Decisions API endpoint.
	DefaultGeminiDecisionEndpoint = "https://generativelanguage.googleapis.com/v1beta/decisions"
	// DefaultGeminiDecisionModel is Google's dedicated zero-output-token decision model.
	DefaultGeminiDecisionModel = "gemini-decision-2"
)

// GeminiDecisionOptions configures the L1 Google Gemini Decision 2 adapter.
type GeminiDecisionOptions struct {
	Secret       SecretFunc
	Model        string
	Endpoint     string // Optional override strictly for local httptest servers.
	Timeout      time.Duration
	HTTPClient   *http.Client
	IncludeImage bool
}

// GeminiDecisionEngine implements L1 fast bounded decisions via Google's /v1beta/decisions API.
type GeminiDecisionEngine struct {
	secret       SecretFunc
	model        string
	endpoint     string
	client       *http.Client
	includeImage bool
}

// NewGeminiDecisionEngine constructs a hardened Google gemini-decision-2 L1 decider.
func NewGeminiDecisionEngine(opts GeminiDecisionOptions) (*GeminiDecisionEngine, error) {
	if opts.Secret == nil {
		return nil, errors.New("decision: gemini-decision-2 requires Secret provider")
	}
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = DefaultGeminiDecisionModel
	}
	ep := strings.TrimSpace(opts.Endpoint)
	if ep == "" {
		ep = DefaultGeminiDecisionEndpoint
	}
	if err := ValidateDecisionEndpoint(ep); err != nil {
		return nil, err
	}
	return &GeminiDecisionEngine{
		secret:       opts.Secret,
		model:        model,
		endpoint:     ep,
		client:       newHardenedHTTPClient(opts.Timeout, opts.HTTPClient),
		includeImage: opts.IncludeImage,
	}, nil
}

func (g *GeminiDecisionEngine) Name() string {
	return "l1_gemini_decision_2"
}

func (g *GeminiDecisionEngine) Capabilities() DecisionCaps {
	return DecisionCaps{
		MaxQuestions:         64,
		MaxInputItems:        16,
		SupportsImage:        g.includeImage,
		SupportsJSON:         true,
		SupportsFiles:        false,
		SupportsAudio:        false,
		RequiresInstructions: true,
		IsLocal:              false,
	}
}

type geminiDecisionReq struct {
	Model     string                            `json:"model"`
	Input     string                            `json:"input"`
	Questions map[string]geminiDecisionQuestion `json:"questions"`
}

type geminiDecisionQuestion struct {
	Type         string `json:"type"`
	Instructions string `json:"instructions"`
	Criteria     any    `json:"criteria,omitempty"`
}

type geminiDecisionResp struct {
	Answers map[string]geminiDecisionAnswer `json:"answers"`
	Error   *struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type geminiDecisionAnswer struct {
	Type          string             `json:"type"`
	Noul          *float64           `json:"noul,omitempty"`
	Choice        *string            `json:"choice,omitempty"`
	Score         *float64           `json:"score,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Confidence    *float64           `json:"confidence,omitempty"`
	Refusal       string             `json:"refusal,omitempty"`
}

// Decide evaluates qs in a single non-autoregressive forward pass against gemini-decision-2.
func (g *GeminiDecisionEngine) Decide(ctx context.Context, obs *domain.ObservationSnapshot, qs []Question) (map[string]Answer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	caps := g.Capabilities()
	if len(qs) == 0 || len(qs) > caps.MaxQuestions {
		return nil, fmt.Errorf("decision: batch size %d out of range 1..%d", len(qs), caps.MaxQuestions)
	}

	qMap := make(map[string]geminiDecisionQuestion, len(qs))
	qByName := make(map[string]Question, len(qs))
	for _, q := range qs {
		if err := q.Validate(); err != nil {
			return nil, err
		}
		if _, dup := qByName[q.Name]; dup {
			return nil, fmt.Errorf("decision: duplicate question %q", q.Name)
		}
		qByName[q.Name] = q
		switch q.Kind {
		case KindPredicate:
			qMap[q.Name] = geminiDecisionQuestion{
				Type:         "noul",
				Instructions: q.Instructions,
			}
		case KindChoice:
			criteria := make(map[string]string, len(q.Choices))
			for _, c := range q.Choices {
				desc := strings.TrimSpace(c.Description)
				if desc == "" {
					desc = c.Value
				}
				criteria[c.Value] = desc
			}
			qMap[q.Name] = geminiDecisionQuestion{
				Type:         "choice",
				Instructions: q.Instructions,
				Criteria:     criteria,
			}
		case KindScore:
			qMap[q.Name] = geminiDecisionQuestion{
				Type:         "score",
				Instructions: q.Instructions,
				Criteria:     defaultScoreRubric(q.Levels),
			}
		default:
			return nil, fmt.Errorf("decision: unsupported kind %q", q.Kind)
		}
	}

	reqBody, err := json.Marshal(geminiDecisionReq{
		Model:     g.model,
		Input:     SummarizeObservation(obs),
		Questions: qMap,
	})
	if err != nil {
		return nil, err
	}

	keyBytes, err := g.secret()
	if err != nil {
		return nil, fmt.Errorf("decision: load gemini key: %w", err)
	}
	trimmed := bytes.TrimSpace(keyBytes)
	if len(trimmed) == 0 {
		zeroBytes(keyBytes)
		return nil, errors.New("decision: empty gemini API key")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint, bytes.NewReader(reqBody))
	if err != nil {
		zeroBytes(keyBytes)
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", string(trimmed))
	zeroBytes(keyBytes)

	start := time.Now()
	resp, err := g.client.Do(req)
	latencyMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		return nil, fmt.Errorf("decision: gemini request failed (status=network)")
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := readBoundedBody(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &MalformedDecisionError{
			Backend: g.Name(),
			Reason:  fmt.Sprintf("HTTP %d", resp.StatusCode),
		}
	}

	var parsed geminiDecisionResp
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, &MalformedDecisionError{Backend: g.Name(), Reason: "invalid JSON response"}
	}
	if parsed.Error != nil {
		return nil, &MalformedDecisionError{Backend: g.Name(), Reason: "upstream error response"}
	}

	out := make(map[string]Answer, len(qs))
	for _, q := range qs {
		rawAns, ok := parsed.Answers[q.Name]
		if !ok {
			return nil, &MalformedDecisionError{Backend: g.Name(), Reason: fmt.Sprintf("missing answer %q", q.Name)}
		}
		ans, err := convertSystemOneAnswer(g.Name(), q, rawAns.Noul, rawAns.Choice, rawAns.Score, rawAns.Probabilities, rawAns.Confidence, rawAns.Refusal, latencyMS)
		if err != nil {
			return nil, err
		}
		out[q.Name] = ans
	}
	return out, nil
}

func convertSystemOneAnswer(
	backend string,
	q Question,
	noul *float64,
	choice *string,
	score *float64,
	probs map[string]float64,
	conf *float64,
	refusal string,
	latencyMS float64,
) (Answer, error) {
	ans := Answer{
		Name:          q.Name,
		Kind:          q.Kind,
		Probabilities: probs,
		Backend:       backend,
		LatencyMs:     latencyMS,
	}
	if strings.TrimSpace(refusal) != "" {
		ans.Refusal = strings.TrimSpace(refusal)
		return ans, nil
	}

	switch q.Kind {
	case KindPredicate:
		if noul == nil || !unitInterval(*noul) {
			return Answer{}, &MalformedDecisionError{Backend: backend, Reason: fmt.Sprintf("invalid noul probability for %q", q.Name)}
		}
		p := *noul
		c := p
		if 1.0-p > c {
			c = 1.0 - p
		}
		if conf != nil {
			if !unitInterval(*conf) {
				return Answer{}, &MalformedDecisionError{Backend: backend, Reason: fmt.Sprintf("invalid confidence for %q", q.Name)}
			}
			c = *conf
		}
		ans.Probability = &p
		ans.Confidence = &c
		return ans, nil

	case KindChoice:
		if choice == nil || !q.hasChoice(*choice) {
			return Answer{}, &MalformedDecisionError{Backend: backend, Reason: fmt.Sprintf("invalid or undeclared choice for %q", q.Name)}
		}
		ch := *choice
		var c float64
		if conf != nil {
			if !unitInterval(*conf) {
				return Answer{}, &MalformedDecisionError{Backend: backend, Reason: fmt.Sprintf("invalid confidence for %q", q.Name)}
			}
			c = *conf
		} else if p, ok := probs[ch]; ok && unitInterval(p) {
			c = p
		} else {
			return Answer{}, &MalformedDecisionError{Backend: backend, Reason: fmt.Sprintf("missing confidence for choice %q", q.Name)}
		}
		ans.Choice = &ch
		ans.Confidence = &c
		return ans, nil

	case KindScore:
		if score == nil || !unitInterval(*score/float64(q.Levels-1)) {
			return Answer{}, &MalformedDecisionError{Backend: backend, Reason: fmt.Sprintf("out-of-range score for %q", q.Name)}
		}
		sc := *score
		if conf == nil || !unitInterval(*conf) {
			return Answer{}, &MalformedDecisionError{Backend: backend, Reason: fmt.Sprintf("missing/invalid confidence for score %q", q.Name)}
		}
		c := *conf
		ans.Score = &sc
		ans.Confidence = &c
		return ans, nil

	default:
		return Answer{}, &MalformedDecisionError{Backend: backend, Reason: "unsupported kind"}
	}
}
