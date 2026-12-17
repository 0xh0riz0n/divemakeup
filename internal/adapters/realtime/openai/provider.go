// Package openai implements Dive Makeup's pure-Go, zero-MyGo real-time multimodal Tutor adapter
// for the official OpenAI Realtime WebSocket API (wss://api.openai.com/v1/realtime).
// It is strictly read-only: only the visual overlay annotate_screen tool is ever exposed.
package openai

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
)

const (
	AnnotateScreenToolName = "annotate_screen"
	DefaultVoice           = "alloy"
	InputSampleRateHz      = 24000
	OutputSampleRateHz     = 24000
	MaxImageBase64Bytes    = 512 * 1024
	DefaultReadLimitBytes  = int64(4 * 1024 * 1024)
	defaultDialTimeout     = 15 * time.Second
	defaultHandshakeTime   = 10 * time.Second
	defaultWriteTimeout    = 10 * time.Second
	maxAudioChunkBytes     = 9600 // 200ms @ 24kHz mono PCM16LE
	eventChannelSize       = 128
)

const defaultTutorInstructions = `You are Dive Makeup, a read-only real-time visual desktop tutor.
You see privacy-filtered screenshots and hear or read the user's question, and may ONLY guide with clear speech/text and visual screen overlays via the annotate_screen tool.
Never claim to click, type, or execute system actions.
When highlighting locations on screen, call annotate_screen using the exact observation_id provided in the user turn context and coordinates in frame_px or tile_norm_1000.
Keep explanations concise, calm, and direct.`

var (
	ErrProviderClosed      = errors.New("openai: provider is closed")
	ErrNotConnected        = errors.New("openai: provider is not connected")
	ErrAlreadyUsed         = errors.New("openai: provider is single-use; create a fresh instance to reconnect")
	ErrInvalidPolicy       = errors.New("openai: invalid or non-openai session policy")
	ErrDisallowedEndpoint  = errors.New("openai: endpoint is not an official verified OpenAI wss:// URL")
	ErrRedirectDisallowed  = errors.New("openai: HTTP redirects are forbidden on official WebSocket endpoints")
	ErrMissingSecretReader = errors.New("openai: SecretReader is required")
	ErrEpochRevoked        = errors.New("openai: turn epoch already revoked")
)

var _ realtime.Provider = (*Provider)(nil)

// Options configures a single-use OpenAI Realtime WebSocket Tutor provider.
type Options struct {
	Secrets          config.SecretReader
	Budget           *control.SessionBudget
	Voice            string
	Instructions     string
	ReadLimitBytes   int64
	DialTimeout      time.Duration
	HandshakeTimeout time.Duration
	WriteTimeout     time.Duration
	// testDialURL is strictly for in-package httptest unit tests (never exported).
	testDialURL string
}

// Provider implements realtime.Provider over OpenAI's Realtime WebSocket API.
type Provider struct {
	opts     Options
	budget   *control.SessionBudget
	events   chan realtime.Event
	eventsMu sync.Mutex
	closedEv bool

	mu           sync.Mutex
	used         bool
	closed       bool
	connected    bool
	policy       config.SessionPolicy
	conn         *websocket.Conn
	connCancel   context.CancelFunc
	writeMu      sync.Mutex
	eventSeq     atomic.Uint64
	activeEpoch  uint64
	revokedEpoch uint64
	activeTurnID string
	activeObsID  string
	activeDispRv uint64
	activeTgtRv  uint64
	activeTileID string
	wg           sync.WaitGroup
}

// NewProvider creates a single-use OpenAI Realtime WebSocket provider.
func NewProvider(opts Options) (*Provider, error) {
	if opts.Secrets == nil {
		return nil, ErrMissingSecretReader
	}
	if opts.ReadLimitBytes <= 0 {
		opts.ReadLimitBytes = DefaultReadLimitBytes
	}
	if opts.DialTimeout <= 0 {
		opts.DialTimeout = defaultDialTimeout
	}
	if opts.HandshakeTimeout <= 0 {
		opts.HandshakeTimeout = defaultHandshakeTime
	}
	if opts.WriteTimeout <= 0 {
		opts.WriteTimeout = defaultWriteTimeout
	}
	return &Provider{
		opts:   opts,
		budget: opts.Budget,
		events: make(chan realtime.Event, eventChannelSize),
	}, nil
}

func (p *Provider) SetBudget(b *control.SessionBudget) {
	p.mu.Lock()
	p.budget = b
	p.mu.Unlock()
}

func (p *Provider) Name() string { return "openai" }

func (p *Provider) Capabilities() realtime.ProviderCapabilities {
	return realtime.ProviderCapabilities{
		SupportsOnDemandTurnImage:     true,
		SupportsContinuousVideo:       false,
		SupportsAudioOutput:           true,
		SupportsStructuredAnnotations: true,
		SupportsSessionResumption:     false,
		SupportsResponseCancel:        true,
		SupportsAudioTruncate:         false,
		SupportsTextTurn:              true,
		MaxImageBase64Bytes:           MaxImageBase64Bytes,
		TargetMicSampleRate:           InputSampleRateHz,
		OutputSampleRate:              OutputSampleRateHz,
	}
}

func (p *Provider) Events() <-chan realtime.Event { return p.events }

func buildOfficialDialURL(policy config.SessionPolicy) (string, error) {
	if policy.Provider() != config.ProviderOpenAI {
		return "", fmt.Errorf("%w: provider mismatch", ErrInvalidPolicy)
	}
	model := strings.TrimSpace(policy.Model())
	if model == "" {
		return "", fmt.Errorf("%w: model is required", ErrInvalidPolicy)
	}
	ep := strings.TrimSpace(policy.Endpoint())
	if ep != config.EndpointOpenAIRealtime {
		return "", ErrDisallowedEndpoint
	}
	if err := config.VerifyOfficialWSSEndpoint(ep); err != nil {
		return "", fmt.Errorf("%w: %v", ErrDisallowedEndpoint, err)
	}
	u, err := url.Parse(ep)
	if err != nil {
		return "", ErrDisallowedEndpoint
	}
	q := u.Query()
	q.Set("model", model)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func buildAuthHeaders(apiKey []byte) (http.Header, error) {
	trimmed := bytes.TrimSpace(apiKey)
	if len(trimmed) == 0 {
		return nil, errors.New("openai: empty API key")
	}
	if bytes.ContainsAny(trimmed, "\r\n") {
		return nil, errors.New("openai: API key contains invalid header characters")
	}
	h := make(http.Header, 2)
	h.Set("Authorization", "Bearer "+string(trimmed))
	h.Set("OpenAI-Beta", "realtime=v1")
	return h, nil
}

// Connect dials OpenAI Realtime, authenticates using SecretKeyOpenAIAPIKey (zeroed immediately),
// and completes the session.created -> session.update handshake.
func (p *Provider) Connect(ctx context.Context, policy config.SessionPolicy) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrProviderClosed
	}
	if p.used {
		p.mu.Unlock()
		return ErrAlreadyUsed
	}
	p.used = true
	p.policy = policy
	p.activeEpoch = policy.Epoch()
	p.mu.Unlock()

	dialURL := p.opts.testDialURL
	if dialURL == "" {
		var err error
		dialURL, err = buildOfficialDialURL(policy)
		if err != nil {
			p.closeEvents()
			return err
		}
	}

	rawKey, err := p.opts.Secrets.Get(config.SecretKeyOpenAIAPIKey)
	if err != nil {
		p.closeEvents()
		return err
	}
	headers, hErr := buildAuthHeaders(rawKey)
	config.ZeroBytes(rawKey)
	if hErr != nil {
		p.closeEvents()
		return hErr
	}

	httpClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return ErrRedirectDisallowed
		},
	}

	dialCtx, dialCancel := context.WithTimeout(ctx, p.opts.DialTimeout)
	defer dialCancel()

	conn, resp, err := websocket.Dial(dialCtx, dialURL, &websocket.DialOptions{
		HTTPClient: httpClient,
		HTTPHeader: headers,
	})
	if err != nil {
		p.closeEvents()
		if resp != nil {
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				return fmt.Errorf("openai: provider unauthorized (%d)", resp.StatusCode)
			}
			return fmt.Errorf("openai: handshake rejected (%d)", resp.StatusCode)
		}
		return errors.New("openai: realtime websocket dial failed")
	}
	conn.SetReadLimit(p.opts.ReadLimitBytes)

	runCtx, runCancel := context.WithCancel(context.Background())
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		runCancel()
		_ = conn.CloseNow()
		p.closeEvents()
		return ErrProviderClosed
	}
	p.conn = conn
	p.connCancel = runCancel
	p.mu.Unlock()

	// Complete session.created -> session.update handshake before declaring connected.
	hsCtx, hsCancel := context.WithTimeout(ctx, p.opts.HandshakeTimeout)
	defer hsCancel()

	if err := p.waitForSessionCreated(hsCtx, conn); err != nil {
		runCancel()
		_ = conn.CloseNow()
		p.closeEvents()
		return err
	}
	if err := p.sendSessionUpdate(hsCtx); err != nil {
		runCancel()
		_ = conn.CloseNow()
		p.closeEvents()
		return err
	}

	p.mu.Lock()
	p.connected = true
	p.mu.Unlock()

	p.emit(realtime.Event{
		Kind:       realtime.EventSessionReady,
		SessionID:  policy.SessionID(),
		Epoch:      policy.Epoch(),
		ObservedAt: time.Now(),
	})

	p.wg.Add(1)
	go p.readLoop(runCtx, conn)
	return nil
}

func (p *Provider) waitForSessionCreated(ctx context.Context, conn *websocket.Conn) error {
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return errors.New("openai: closed before session.created")
		}
		var env struct {
			Type  string `json:"type"`
			Error *struct {
				Code string `json:"code"`
				Type string `json:"type"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		switch env.Type {
		case "session.created":
			return nil
		case "error":
			if env.Error != nil && (strings.Contains(strings.ToLower(env.Error.Code), "auth") || strings.Contains(strings.ToLower(env.Error.Type), "auth")) {
				return errors.New("openai: provider unauthorized")
			}
			return errors.New("openai: server rejected session setup")
		}
	}
}

func (p *Provider) nextEventID() string {
	return fmt.Sprintf("evt_%d", p.eventSeq.Add(1))
}

func (p *Provider) sendJSON(ctx context.Context, v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	p.mu.Lock()
	conn := p.conn
	closed := p.closed
	p.mu.Unlock()
	if closed || conn == nil {
		return ErrProviderClosed
	}
	wCtx, cancel := context.WithTimeout(ctx, p.opts.WriteTimeout)
	defer cancel()
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	return conn.Write(wCtx, websocket.MessageText, payload)
}

func (p *Provider) sendSessionUpdate(ctx context.Context) error {
	voice := strings.TrimSpace(p.opts.Voice)
	if voice == "" {
		voice = DefaultVoice
	}
	inst := strings.TrimSpace(p.opts.Instructions)
	if inst == "" {
		inst = defaultTutorInstructions
	}
	req := map[string]any{
		"event_id": p.nextEventID(),
		"type":     "session.update",
		"session": map[string]any{
			"modalities":          []string{"text", "audio"},
			"voice":               voice,
			"instructions":        inst,
			"input_audio_format":  "pcm16",
			"output_audio_format": "pcm16",
			"turn_detection":      nil,
			"tool_choice":         "auto",
			"tools": []map[string]any{
				{
					"type":        "function",
					"name":        AnnotateScreenToolName,
					"description": "Draw read-only visual highlights (circle, rect, line, polyline, arc, label, platter, clear) on the user's screen overlay.",
					"parameters": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"observation_id": map[string]any{"type": "string"},
							"space":          map[string]any{"type": "string", "enum": []string{string(dsl.SpaceFramePx), string(dsl.SpaceTileNorm)}},
							"tile_id":        map[string]any{"type": "string"},
							"annotations": map[string]any{
								"type": "array",
								"items": map[string]any{
									"type": "object",
									"properties": map[string]any{
										"op":          map[string]any{"type": "string", "enum": []string{"circle", "rect", "line", "polyline", "arc", "label", "platter", "clear"}},
										"id":          map[string]any{"type": "string"},
										"points":      map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "number"}, "y": map[string]any{"type": "number"}}, "required": []string{"x", "y"}}},
										"radius":      map[string]any{"type": "number"},
										"start_angle": map[string]any{"type": "number"},
										"end_angle":   map[string]any{"type": "number"},
										"color":       map[string]any{"type": "string"},
										"text":        map[string]any{"type": "string"},
									},
									"required": []string{"op"},
								},
							},
						},
						"required": []string{"observation_id", "space", "annotations"},
					},
				},
			},
		},
	}
	return p.sendJSON(ctx, req)
}

// SubmitTurn transmits optional screenshot + text and/or PCM16 audio and requests a model response.
func (p *Provider) SubmitTurn(ctx context.Context, in realtime.TurnInput) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrProviderClosed
	}
	if !p.connected {
		p.mu.Unlock()
		return ErrNotConnected
	}
	if in.Epoch <= p.revokedEpoch {
		p.mu.Unlock()
		return ErrEpochRevoked
	}
	p.activeEpoch = in.Epoch
	p.activeTurnID = in.TurnID
	p.activeObsID = ""
	p.activeDispRv = 0
	p.activeTgtRv = 0
	p.activeTileID = ""
	if in.Observation != nil {
		p.activeObsID = in.Observation.ObservationID
		p.activeDispRv = in.Observation.DisplayRevision
		p.activeTgtRv = in.Observation.TargetRevision
		if len(in.Observation.Layout.Tiles) > 0 {
			p.activeTileID = in.Observation.Layout.Tiles[0].DisplayID
		}
	}
	p.mu.Unlock()

	var contentParts []map[string]any
	promptText := strings.TrimSpace(in.Text)
	if in.Observation != nil {
		meta := fmt.Sprintf("[Screen observation_id=%s size=%.0fx%.0f", in.Observation.ObservationID, in.Observation.Layout.EncodedSize.Width, in.Observation.Layout.EncodedSize.Height)
		if len(in.Observation.Layout.Tiles) > 0 {
			meta += fmt.Sprintf(" tile_id=%s", in.Observation.Layout.Tiles[0].DisplayID)
		}
		meta += "]"
		if promptText != "" {
			promptText = meta + "\n" + promptText
		} else {
			promptText = meta
		}
	}
	if promptText != "" {
		contentParts = append(contentParts, map[string]any{
			"type": "input_text",
			"text": promptText,
		})
	}
	if in.Observation != nil && len(in.Observation.EncodedJPEG) > 0 {
		b64 := base64.StdEncoding.EncodeToString(in.Observation.EncodedJPEG)
		if len(b64) <= MaxImageBase64Bytes {
			contentParts = append(contentParts, map[string]any{
				"type":      "input_image",
				"image_url": "data:image/jpeg;base64," + b64,
			})
		}
	}
	if len(contentParts) > 0 {
		if err := p.sendJSON(ctx, map[string]any{
			"event_id": p.nextEventID(),
			"type":     "conversation.item.create",
			"item": map[string]any{
				"type":    "message",
				"role":    "user",
				"content": contentParts,
			},
		}); err != nil {
			return err
		}
	}

	hasAudio := false
	for _, chunk := range in.AudioPCM16 {
		if len(chunk) == 0 {
			continue
		}
		hasAudio = true
		for off := 0; off < len(chunk); off += maxAudioChunkBytes {
			end := off + maxAudioChunkBytes
			if end > len(chunk) {
				end = len(chunk)
			}
			if err := p.sendJSON(ctx, map[string]any{
				"event_id": p.nextEventID(),
				"type":     "input_audio_buffer.append",
				"audio":    base64.StdEncoding.EncodeToString(chunk[off:end]),
			}); err != nil {
				return err
			}
		}
	}
	if hasAudio {
		if err := p.sendJSON(ctx, map[string]any{
			"event_id": p.nextEventID(),
			"type":     "input_audio_buffer.commit",
		}); err != nil {
			return err
		}
	}

	return p.sendJSON(ctx, map[string]any{
		"event_id": p.nextEventID(),
		"type":     "response.create",
		"response": map[string]any{
			"modalities": []string{"text", "audio"},
		},
	})
}

// CancelTurn advances the revoked epoch fence and requests upstream response cancellation.
func (p *Provider) CancelTurn(ctx context.Context, prevEpoch, newEpoch uint64) error {
	p.mu.Lock()
	if prevEpoch > p.revokedEpoch {
		p.revokedEpoch = prevEpoch
	}
	if newEpoch > p.activeEpoch {
		p.activeEpoch = newEpoch
	}
	connected := p.connected && !p.closed
	p.mu.Unlock()
	if !connected {
		return nil
	}
	_ = p.sendJSON(ctx, map[string]any{
		"event_id": p.nextEventID(),
		"type":     "response.cancel",
	})
	_ = p.sendJSON(ctx, map[string]any{
		"event_id": p.nextEventID(),
		"type":     "input_audio_buffer.clear",
	})
	return nil
}

// Close shuts down the WebSocket connection cleanly and waits for the read goroutine to exit.
func (p *Provider) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.connected = false
	cancel := p.connCancel
	conn := p.conn
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if conn != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "bye")
	}
	p.wg.Wait()
	p.closeEvents()
	return nil
}

func (p *Provider) readLoop(ctx context.Context, conn *websocket.Conn) {
	defer p.wg.Done()
	defer p.closeEvents()

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			p.mu.Lock()
			closed := p.closed
			sid := p.policy.SessionID()
			ep := p.activeEpoch
			p.mu.Unlock()
			if !closed {
				p.emit(realtime.Event{
					Kind:       realtime.EventDisconnected,
					SessionID:  sid,
					Epoch:      ep,
					ObservedAt: time.Now(),
					Err:        errors.New("openai: realtime connection closed"),
				})
			}
			return
		}
		p.handleServerFrame(ctx, data)
	}
}

type serverMessage struct {
	Type       string `json:"type"`
	ResponseID string `json:"response_id"`
	Delta      string `json:"delta"`
	Text       string `json:"text"`
	Transcript string `json:"transcript"`
	Name       string `json:"name"`
	CallID     string `json:"call_id"`
	Arguments  string `json:"arguments"`
	Response   *struct {
		ID    string `json:"id"`
		Usage *struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	} `json:"response"`
	Error *struct {
		Code string `json:"code"`
		Type string `json:"type"`
	} `json:"error"`
}

func (p *Provider) handleServerFrame(ctx context.Context, data []byte) {
	var msg serverMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return
	}
	p.mu.Lock()
	sid := p.policy.SessionID()
	ep := p.activeEpoch
	revoked := p.revokedEpoch
	turnID := p.activeTurnID
	obsID := p.activeObsID
	dispRv := p.activeDispRv
	tgtRv := p.activeTgtRv
	tileID := p.activeTileID
	p.mu.Unlock()

	if ep <= revoked {
		return
	}

	switch msg.Type {
	case "response.audio.delta":
		if msg.Delta == "" {
			return
		}
		pcm, err := base64.StdEncoding.DecodeString(msg.Delta)
		if err != nil || len(pcm) == 0 {
			return
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventAudioDelta,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     turnID,
			ResponseID: msg.ResponseID,
			ObservedAt: time.Now(),
			AudioPCM16: pcm,
		})
	case "response.audio.done":
		p.emit(realtime.Event{
			Kind:       realtime.EventAudioDone,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     turnID,
			ResponseID: msg.ResponseID,
			ObservedAt: time.Now(),
		})
	case "response.audio_transcript.delta", "response.text.delta":
		if msg.Delta == "" {
			return
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventTranscriptDelta,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     turnID,
			ResponseID: msg.ResponseID,
			ObservedAt: time.Now(),
			Text:       msg.Delta,
		})
	case "response.audio_transcript.done", "response.text.done":
		txt := msg.Transcript
		if txt == "" {
			txt = msg.Text
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventTranscriptDone,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     turnID,
			ResponseID: msg.ResponseID,
			ObservedAt: time.Now(),
			Text:       txt,
		})
	case "response.function_call_arguments.done":
		if msg.Name != AnnotateScreenToolName {
			return
		}
		env, cmds, err := parseAnnotateToolArgs(msg.Arguments, sid, ep, turnID, obsID, dispRv, tgtRv, tileID)
		output := `{"ok":true}`
		if err != nil {
			output = `{"ok":false,"error":"invalid_annotations"}`
		} else if len(cmds) > 0 {
			p.emit(realtime.Event{
				Kind:          realtime.EventAnnotationBatch,
				SessionID:     sid,
				Epoch:         ep,
				TurnID:        turnID,
				ResponseID:    msg.ResponseID,
				ToolCallID:    msg.CallID,
				ObservedAt:    time.Now(),
				AnnotationEnv: env,
				Annotations:   cmds,
			})
		}
		if msg.CallID != "" {
			_ = p.sendJSON(ctx, map[string]any{
				"event_id": p.nextEventID(),
				"type":     "conversation.item.create",
				"item": map[string]any{
					"type":    "function_call_output",
					"call_id": msg.CallID,
					"output":  output,
				},
			})
		}
	case "response.done":
		respID := msg.ResponseID
		if msg.Response != nil {
			if msg.Response.ID != "" {
				respID = msg.Response.ID
			}
			if msg.Response.Usage != nil && (msg.Response.Usage.InputTokens > 0 || msg.Response.Usage.OutputTokens > 0) {
				inTok := msg.Response.Usage.InputTokens
				outTok := msg.Response.Usage.OutputTokens
				estUSD := float64(inTok)*0.000005 + float64(outTok)*0.000020
				p.emit(realtime.Event{
					Kind:       realtime.EventUsage,
					SessionID:  sid,
					Epoch:      ep,
					TurnID:     turnID,
					ResponseID: respID,
					ObservedAt: time.Now(),
					Usage: &realtime.UsageDelta{
						ResponseID:       respID,
						InputTokens:      inTok,
						OutputTokens:     outTok,
						ConfirmedCostUSD: estUSD,
						CostEstimated:    true,
					},
				})
			}
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventTurnComplete,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     turnID,
			ResponseID: respID,
			ObservedAt: time.Now(),
		})
	case "error":
		reason := "upstream_error"
		if msg.Error != nil && msg.Error.Code != "" {
			reason = msg.Error.Code
		}
		errMsg := errors.New("openai: realtime upstream error")
		if strings.Contains(strings.ToLower(reason), "auth") || strings.Contains(strings.ToLower(reason), "key") {
			errMsg = errors.New("openai: provider unauthorized")
		}
		p.emit(realtime.Event{
			Kind:       realtime.EventError,
			SessionID:  sid,
			Epoch:      ep,
			TurnID:     turnID,
			ObservedAt: time.Now(),
			ReasonCode: reason,
			Err:        errMsg,
		})
	}
}

type rawAnnotateArgs struct {
	ObservationID string `json:"observation_id"`
	Space         string `json:"space"`
	TileID        string `json:"tile_id"`
	Annotations   []struct {
		Op         string         `json:"op"`
		ID         string         `json:"id"`
		Points     []domain.Point `json:"points"`
		Radius     float64        `json:"radius"`
		StartAngle float64        `json:"start_angle"`
		EndAngle   float64        `json:"end_angle"`
		Color      string         `json:"color"`
		Text       string         `json:"text"`
	} `json:"annotations"`
}

func parseAnnotateToolArgs(rawJSON, sid string, ep uint64, turnID, fallbackObsID string, dispRv, tgtRv uint64, fallbackTileID string) (dsl.AnnotationEnvelope, []dsl.AnnotationCommand, error) {
	if len(rawJSON) > 64*1024 {
		return dsl.AnnotationEnvelope{}, nil, errors.New("openai: annotation arguments too large")
	}
	var parsed rawAnnotateArgs
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return dsl.AnnotationEnvelope{}, nil, err
	}
	obsID := strings.TrimSpace(parsed.ObservationID)
	if obsID == "" {
		obsID = fallbackObsID
	}
	space := dsl.CoordSpace(strings.TrimSpace(parsed.Space))
	if space == "" {
		space = dsl.SpaceFramePx
	}
	tileID := strings.TrimSpace(parsed.TileID)
	if tileID == "" {
		tileID = fallbackTileID
	}
	env := dsl.AnnotationEnvelope{
		SessionID:       sid,
		Epoch:           ep,
		TurnID:          turnID,
		ObservationID:   obsID,
		DisplayRevision: dispRv,
		TargetRevision:  tgtRv,
		TileID:          tileID,
		Space:           space,
	}
	if err := env.Validate(); err != nil {
		return dsl.AnnotationEnvelope{}, nil, err
	}
	cmds := make([]dsl.AnnotationCommand, 0, len(parsed.Annotations))
	for _, a := range parsed.Annotations {
		cmd := dsl.AnnotationCommand{
			Op:         dsl.AnnotationOp(strings.ToLower(strings.TrimSpace(a.Op))),
			ID:         a.ID,
			Points:     a.Points,
			Radius:     a.Radius,
			StartAngle: a.StartAngle,
			EndAngle:   a.EndAngle,
			Color:      a.Color,
			Text:       a.Text,
		}
		valid, err := dsl.ValidateAnnotation(cmd)
		if err != nil {
			continue
		}
		cmds = append(cmds, valid)
		if len(cmds) >= dsl.MaxBatchAnnotations {
			break
		}
	}
	return env, cmds, nil
}

func (p *Provider) emit(ev realtime.Event) {
	p.eventsMu.Lock()
	defer p.eventsMu.Unlock()
	if p.closedEv {
		return
	}
	select {
	case p.events <- ev:
	default:
	}
}

func (p *Provider) closeEvents() {
	p.eventsMu.Lock()
	defer p.eventsMu.Unlock()
	if !p.closedEv {
		p.closedEv = true
		close(p.events)
	}
}
