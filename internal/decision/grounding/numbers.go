package grounding

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// NumberedNavDefaultTTL keeps local numbered navigation labels fresh for 20 seconds.
	NumberedNavDefaultTTL = 20 * time.Second
	// NumberedNavMaxControls bounds numbered labels to 48 visible interactive controls.
	NumberedNavMaxControls = 48
)

var (
	// ErrNumberNavInactive indicates no numbered navigation session is currently active.
	ErrNumberNavInactive = errors.New("grounding: numbered navigation session is not active")
	// ErrNumberNavExpired indicates the 20s TTL expired and controls must be re-numbered.
	ErrNumberNavExpired = errors.New("grounding: numbered navigation session expired")
	// ErrNumberNavOutOfRange indicates the requested badge number does not exist in the active map.
	ErrNumberNavOutOfRange = errors.New("grounding: numbered badge not found")
)

// NumberedNavSession maintains a $0-cost local numbered control table (<=48 controls, 20s TTL)
// so spoken/typed commands like "click 2" or "点3" resolve locally without calling a cloud LLM.
type NumberedNavSession struct {
	mu        sync.RWMutex
	ttl       time.Duration
	maxItems  int
	activated time.Time
	items     map[int]Element
}

// NewNumberedNavSession creates a new bounded local numbered navigation session.
func NewNumberedNavSession(ttl time.Duration, maxItems int) *NumberedNavSession {
	if ttl <= 0 {
		ttl = NumberedNavDefaultTTL
	}
	if maxItems <= 0 || maxItems > NumberedNavMaxControls {
		maxItems = NumberedNavMaxControls
	}
	return &NumberedNavSession{
		ttl:      ttl,
		maxItems: maxItems,
	}
}

// Activate indexes up to maxItems non-sensitive enabled elements starting at badge 1.
func (s *NumberedNavSession) Activate(elements []Element, now time.Time) []SoMBadge {
	if now.IsZero() {
		now = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	s.items = make(map[int]Element)
	s.activated = now
	var out []SoMBadge
	num := 0
	for _, el := range elements {
		if num >= s.maxItems {
			break
		}
		if el.Sensitive || !el.Enabled || !el.Bounds.Valid() {
			continue
		}
		num++
		s.items[num] = el
		out = append(out, SoMBadge{Number: num, Element: el})
	}
	return out
}

// Clear deactivates the active numbered session immediately.
func (s *NumberedNavSession) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = nil
	s.activated = time.Time{}
}

// Active reports whether an unexpired numbered navigation map is active at now.
func (s *NumberedNavSession) Active(now time.Time) bool {
	if now.IsZero() {
		now = time.Now()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.items) > 0 && now.Sub(s.activated) <= s.ttl
}

// ResolveCommand parses a bilingual numbered utterance ("click 2", "点编号三", "#14") and returns
// the matching local Element at $0 cloud cost. Returns (Element{}, false, nil) if utterance is not a number command.
func (s *NumberedNavSession) ResolveCommand(utterance string, now time.Time) (Element, bool, error) {
	num, ok := ParseNumberCommand(utterance)
	if !ok {
		return Element{}, false, nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.items) == 0 {
		return Element{}, true, ErrNumberNavInactive
	}
	if now.Sub(s.activated) > s.ttl {
		return Element{}, true, ErrNumberNavExpired
	}
	el, exists := s.items[num]
	if !exists {
		return Element{}, true, ErrNumberNavOutOfRange
	}
	return el, true, nil
}

// ParseNumberCommand recognizes concise English & Chinese numbered selection commands.
func ParseNumberCommand(utterance string) (int, bool) {
	s := strings.TrimSpace(strings.ToLower(utterance))
	if s == "" {
		return 0, false
	}
	// Strip trailing polite punctuation.
	s = strings.TrimRight(s, ".!?,。！？、")

	// Direct bare number or #N.
	if n, ok := parseSingleBadgeNum(strings.TrimPrefix(s, "#")); ok {
		return n, true
	}

	prefixes := []string{
		"click number ", "click #", "click ",
		"press number ", "press #", "press ",
		"select number ", "select #", "select ",
		"tap #", "tap ", "open #", "open ",
		"choose #", "choose ", "number ", "no.",
		"点击编号", "点编号", "点击第", "点第", "点击", "点",
		"选择编号", "选择第", "选择", "选第", "选", "按编号", "按第", "按", "打开第", "打开", "编号", "第",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			rest := strings.TrimSpace(strings.TrimPrefix(s, p))
			rest = strings.TrimPrefix(rest, "#")
			rest = strings.TrimSuffix(rest, "号")
			rest = strings.TrimSuffix(rest, "个")
			rest = strings.TrimSpace(rest)
			if n, ok := parseSingleBadgeNum(rest); ok {
				return n, true
			}
		}
	}
	return 0, false
}

func parseSingleBadgeNum(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		if n >= 1 && n <= NumberedNavMaxControls {
			return n, true
		}
		return 0, false
	}
	if n, ok := parseChineseNumeral(s); ok && n >= 1 && n <= NumberedNavMaxControls {
		return n, true
	}
	return 0, false
}

var zhDigits = map[rune]int{
	'零': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4,
	'五': 5, '六': 6, '七': 7, '八': 8, '九': 9,
}

func parseChineseNumeral(s string) (int, bool) {
	rs := []rune(s)
	if len(rs) == 0 || len(rs) > 3 {
		return 0, false
	}
	if len(rs) == 1 {
		if rs[0] == '十' {
			return 10, true
		}
		v, ok := zhDigits[rs[0]]
		return v, ok && v > 0
	}
	if len(rs) == 2 {
		if rs[0] == '十' {
			u, ok := zhDigits[rs[1]]
			if !ok {
				return 0, false
			}
			return 10 + u, true
		}
		if rs[1] == '十' {
			t, ok := zhDigits[rs[0]]
			if !ok || t == 0 {
				return 0, false
			}
			return t * 10, true
		}
		return 0, false
	}
	if rs[1] == '十' {
		t, ok1 := zhDigits[rs[0]]
		u, ok2 := zhDigits[rs[2]]
		if !ok1 || !ok2 || t == 0 {
			return 0, false
		}
		return t*10 + u, true
	}
	return 0, false
}
