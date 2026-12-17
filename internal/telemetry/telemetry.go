package telemetry

import (
	"maps"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	maxTraceIDBytes    = 128
	maxStageBytes      = 64
	maxEventBytes      = 512
	maxFieldValueBytes = 256
	maxFieldsPerRecord = 16
)

// TraceContext binds every pipeline stage and log entry to an auditable causal chain.
type TraceContext struct {
	TraceID        string
	SessionID      string
	Epoch          uint64
	TurnID         string
	ObservationID  string
	ActionID       string
	PolicyRevision uint64
	Outcome        domain.Outcome
}

// StageMetric records a single millisecond latency measurement (e.g., capture_to_ready_ms,
// submit_to_first_action_ms, t0_to_t1_ms, t0_to_t2_ms).
type StageMetric struct {
	Trace      TraceContext
	Stage      string
	DurationMs float64
	Timestamp  time.Time
}

// RedactedRecord represents a sanitized structured audit event safe for diagnostic logs.
// Raw screenshots, audio buffers, API keys, session secrets, approval nonces, and passwords
// are never stored.
type RedactedRecord struct {
	Trace     TraceContext
	Event     string
	Fields    map[string]string
	Timestamp time.Time
}

var (
	// Strictly allowlisted structured audit field keys. Arbitrary raw payloads, errors,
	// headers, prompts, screenshots, and audio buffers are dropped by default.
	allowedAuditFields = map[string]struct{}{
		"control":     {},
		"outcome":     {},
		"reason_code": {},
		"provider":    {},
		"mode":        {},
		"stage":       {},
		"status":      {},
		"display_id":  {},
		"count":       {},
		"safe":        {},
		"note":        {},
	}

	secretPatterns = []*regexp.Regexp{
		// JSON key-value credentials including quoted values with spaces.
		regexp.MustCompile(`(?i)"(api[_-]?key|apikey|password|passwd|secret|access[_-]?token|refresh[_-]?token|id[_-]?token|token|authorization|cookie|set-cookie|private[_-]?key|challenge[_-]?nonce)"\s*:\s*("([^"\\]|\\.)*"|[^,\}\]\s]+)`),
		// HTTP Authorization schemes (Bearer of any length, Basic base64 credentials).
		regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9\._~+/=\-]+`),
		// Cookie headers / key-value cookie lists.
		regexp.MustCompile(`(?i)\b(set-cookie|cookie)\s*[:=]\s*("[^"]*"|'[^']*'|[^\r\n]+)`),
		// Generic key=value or key: value secrets including single/double quoted values with spaces.
		regexp.MustCompile(`(?i)\b(api[_-]?key|apikey|password|passwd|secret|access[_-]?token|refresh[_-]?token|id[_-]?token|token|authorization|private[_-]?key|challenge[_-]?nonce)\s*[:=]\s*("([^"\\]|\\.)*"|'([^'\\]|\\.)*'|\S+)`),
		// Well-known provider token prefixes.
		regexp.MustCompile(`(?i)\b(sk-[a-z0-9_\-]{8,}|AIza[0-9A-Za-z_\-]{16,}|gh[pousr]_[0-9A-Za-z]{16,}|xox[baprs]-[0-9A-Za-z\-]{12,}|AKIA[0-9A-Z]{16})\b`),
	}
)

// RedactString strips credential patterns, JSON secret fields, Authorization/Cookie headers,
// and control characters from diagnostic text, and caps its length.
func RedactString(s string) string {
	out := s
	for _, pat := range secretPatterns {
		out = pat.ReplaceAllString(out, "[REDACTED]")
	}
	return truncateClean(out, maxEventBytes)
}

func sanitizeTrace(tc TraceContext) TraceContext {
	tc.TraceID = truncateClean(RedactString(tc.TraceID), maxTraceIDBytes)
	tc.SessionID = truncateClean(RedactString(tc.SessionID), maxTraceIDBytes)
	tc.TurnID = truncateClean(RedactString(tc.TurnID), maxTraceIDBytes)
	tc.ObservationID = truncateClean(RedactString(tc.ObservationID), maxTraceIDBytes)
	tc.ActionID = truncateClean(RedactString(tc.ActionID), maxTraceIDBytes)
	return tc
}

func truncateClean(s string, maxBytes int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	if len(s) <= maxBytes {
		return s
	}
	// Truncate cleanly without splitting UTF-8 runes.
	b := []byte(s[:maxBytes])
	for len(b) > 0 && (b[len(b)-1]&0xC0) == 0x80 {
		b = b[:len(b)-1]
	}
	if len(b) > 0 && (b[len(b)-1]&0x80) != 0 {
		b = b[:len(b)-1]
	}
	return string(b) + "..."
}

// Recorder collects redacted structured logs and staged latency measurements in memory.
type Recorder struct {
	mu      sync.RWMutex
	maxSize int
	metrics []StageMetric
	records []RedactedRecord
}

// NewRecorder creates a bounded in-memory telemetry recorder.
func NewRecorder(maxSize int) *Recorder {
	if maxSize <= 0 {
		maxSize = 1024
	}
	return &Recorder{maxSize: maxSize}
}

// RecordStage logs a sanitized staged timing sample.
func (r *Recorder) RecordStage(tc TraceContext, stage string, d time.Duration) {
	cleanTC := sanitizeTrace(tc)
	cleanStage := truncateClean(RedactString(stage), maxStageBytes)

	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.metrics) >= r.maxSize {
		r.metrics = r.metrics[1:]
	}
	r.metrics = append(r.metrics, StageMetric{
		Trace:      cleanTC,
		Stage:      cleanStage,
		DurationMs: float64(d.Microseconds()) / 1000.0,
		Timestamp:  time.Now().UTC(),
	})
}

// Log records a sanitized diagnostic event using a strict structured field allowlist.
// Non-allowlisted fields are dropped rather than persisted; allowed fields are redacted and length-capped.
func (r *Recorder) Log(tc TraceContext, event string, fields map[string]string) {
	clean := make(map[string]string)
	for k, v := range fields {
		if len(clean) >= maxFieldsPerRecord {
			break
		}
		normKey := strings.ToLower(strings.TrimSpace(k))
		if _, ok := allowedAuditFields[normKey]; !ok {
			continue
		}
		clean[normKey] = truncateClean(RedactString(v), maxFieldValueBytes)
	}

	cleanTC := sanitizeTrace(tc)
	cleanEvent := truncateClean(RedactString(event), maxEventBytes)

	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.records) >= r.maxSize {
		r.records = r.records[1:]
	}
	r.records = append(r.records, RedactedRecord{
		Trace:     cleanTC,
		Event:     cleanEvent,
		Fields:    clean,
		Timestamp: time.Now().UTC(),
	})
}

// Metrics returns a copy of recorded stage latency samples.
func (r *Recorder) Metrics() []StageMetric {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]StageMetric, len(r.metrics))
	copy(out, r.metrics)
	return out
}

// Records returns a deep copy of recorded redacted audit entries so caller mutations
// can never tamper with internal records or race with concurrent logging.
func (r *Recorder) Records() []RedactedRecord {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]RedactedRecord, len(r.records))
	for i, rec := range r.records {
		out[i] = rec
		out[i].Fields = maps.Clone(rec.Fields)
	}
	return out
}
