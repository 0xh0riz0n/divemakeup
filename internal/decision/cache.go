package decision

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

type cacheEntry struct {
	key       string
	answers   map[string]Answer
	expiresAt time.Time
}

// Cache is a bounded LRU + monotonic-TTL decision cache keyed strictly by
// (session_id, epoch, backend, observation_id, window_instance, target_region_digest, canonical_questions).
// It NEVER caches errors, refusals, or incomplete results (ADR-0003 / ZCode #5).
type Cache struct {
	mu      sync.Mutex
	maxSize int
	ttl     time.Duration
	nowFn   func() time.Time
	ll      *list.List
	items   map[string]*list.Element
}

// NewCache creates a bounded monotonic-TTL decision cache.
func NewCache(maxSize int, ttl time.Duration, nowFn func() time.Time) *Cache {
	if maxSize <= 0 {
		maxSize = 256
	}
	if ttl <= 0 {
		ttl = 5 * time.Second
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Cache{
		maxSize: maxSize,
		ttl:     ttl,
		nowFn:   nowFn,
		ll:      list.New(),
		items:   make(map[string]*list.Element, maxSize),
	}
}

// CacheKey computes the deterministic collision-resistant key binding session, epoch, backend,
// observation identity, active window instance, target region digest, and sorted canonical questions.
func CacheKey(backend string, obs *domain.ObservationSnapshot, qs []Question) (string, bool) {
	if obs == nil || obs.ObservationID == "" || obs.SessionID == "" || obs.Epoch == 0 || len(qs) == 0 {
		return "", false
	}
	sorted := make([]Question, len(qs))
	copy(sorted, qs)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	payload := struct {
		Backend   string     `json:"b"`
		SessionID string     `json:"s"`
		Epoch     uint64     `json:"e"`
		ObsID     string     `json:"o"`
		DispRev   uint64     `json:"dr"`
		TargRev   uint64     `json:"tr"`
		WinID     string     `json:"wid"`
		WinPID    int        `json:"wpid"`
		WinStart  int64      `json:"wst"`
		WinSens   bool       `json:"ws"`
		WinSec    bool       `json:"wsec"`
		WinInt    uint8      `json:"wi"`
		HasModal  bool       `json:"hm"`
		SelfPoll  bool       `json:"sp"`
		Digest    string     `json:"dg"`
		Questions []Question `json:"q"`
	}{
		Backend:   backend,
		SessionID: obs.SessionID,
		Epoch:     obs.Epoch,
		ObsID:     obs.ObservationID,
		DispRev:   obs.DisplayRevision,
		TargRev:   obs.TargetRevision,
		WinID:     obs.ActiveWindow.WindowID,
		WinPID:    obs.ActiveWindow.PID,
		WinStart:  obs.ActiveWindow.ProcessStartUnixNano,
		WinSens:   obs.ActiveWindow.SensitiveApp,
		WinSec:    obs.ActiveWindow.IsSecureInput,
		WinInt:    uint8(obs.ActiveWindow.Integrity),
		HasModal:  obs.TopModalWindow != nil && obs.TopModalWindow.IsModal,
		SelfPoll:  obs.SelfPolluted,
		Digest:    obs.TargetRegionDigest,
		Questions: sorted,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), true
}

func (c *Cache) Get(key string) (map[string]Answer, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	ent := el.Value.(*cacheEntry)
	if !c.nowFn().Before(ent.expiresAt) {
		c.ll.Remove(el)
		delete(c.items, key)
		return nil, false
	}
	c.ll.MoveToFront(el)
	return cloneAnswers(ent.answers), true
}

func (c *Cache) Put(key string, answers map[string]Answer) {
	if c == nil || key == "" || len(answers) == 0 {
		return
	}
	// NEVER cache refusals, per-question errors, or missing confidences.
	for _, ans := range answers {
		if ans.Refusal != "" || ans.Err != nil || ans.Confidence == nil || !unitInterval(*ans.Confidence) {
			return
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.nowFn()
	if el, ok := c.items[key]; ok {
		ent := el.Value.(*cacheEntry)
		ent.answers = cloneAnswers(answers)
		ent.expiresAt = now.Add(c.ttl)
		c.ll.MoveToFront(el)
		return
	}
	ent := &cacheEntry{
		key:       key,
		answers:   cloneAnswers(answers),
		expiresAt: now.Add(c.ttl),
	}
	el := c.ll.PushFront(ent)
	c.items[key] = el
	for c.ll.Len() > c.maxSize {
		tail := c.ll.Back()
		if tail == nil {
			break
		}
		c.ll.Remove(tail)
		delete(c.items, tail.Value.(*cacheEntry).key)
	}
}

func cloneAnswers(in map[string]Answer) map[string]Answer {
	out := make(map[string]Answer, len(in))
	for k, v := range in {
		cp := v
		if v.Probability != nil {
			p := *v.Probability
			cp.Probability = &p
		}
		if v.Choice != nil {
			s := *v.Choice
			cp.Choice = &s
		}
		if v.Score != nil {
			sc := *v.Score
			cp.Score = &sc
		}
		if v.Confidence != nil {
			cf := *v.Confidence
			cp.Confidence = &cf
		}
		if v.Probabilities != nil {
			pm := make(map[string]float64, len(v.Probabilities))
			for pk, pv := range v.Probabilities {
				pm[pk] = pv
			}
			cp.Probabilities = pm
		}
		out[k] = cp
	}
	return out
}
