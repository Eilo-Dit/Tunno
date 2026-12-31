package calleracl

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EiloPike/Tunno/internal/caller"
	"github.com/EiloPike/Tunno/internal/model"
)

type ruleMapKey struct{ callerKey, connID string }

// Manager tracks live CLI/MCP callers, enforces per-caller ACL rules & pause kill-switches,
// persists durable rules via callback, and fans out change notifications for SSE.
type Manager struct {
	mu          sync.RWMutex
	callers     map[string]*model.ActiveCaller
	rules       map[ruleMapKey]model.CallerACLRule
	paused      map[string]bool
	subscribers map[chan struct{}]struct{}
	onPersist   func([]model.CallerACLRule)
}

func NewManager(initialRules []model.CallerACLRule, onPersist func([]model.CallerACLRule)) *Manager {
	m := &Manager{
		callers: map[string]*model.ActiveCaller{}, rules: map[ruleMapKey]model.CallerACLRule{},
		paused: map[string]bool{}, subscribers: map[chan struct{}]struct{}{}, onPersist: onPersist,
	}
	for _, r := range initialRules {
		ck := strings.TrimSpace(r.CallerKey)
		if ck == "" || r.Mode == "" || r.Mode == model.CallerACLInherit {
			continue
		}
		cid := normalizeConnID(r.ConnectionID)
		r.CallerKey, r.ConnectionID = ck, cid
		m.rules[ruleMapKey{ck, cid}] = r
	}
	return m
}

func normalizeConnID(id string) string {
	if id = strings.TrimSpace(id); id == "" {
		return "*"
	}
	return id
}

func NormalizeInfo(info caller.Info, source string) caller.Info {
	info.App, info.Path, info.Cwd = strings.TrimSpace(info.App), strings.TrimSpace(info.Path), strings.TrimSpace(info.Cwd)
	if info.App == "" {
		switch strings.ToLower(strings.TrimSpace(source)) {
		case "mcp":
			info.App = "MCP Client"
		case "cli":
			info.App = "CLI"
		default:
			info.App = "Unknown"
		}
	}
	return info
}

func CallerKey(app, cwd string) string {
	if app = strings.TrimSpace(app); app == "" {
		app = "Unknown"
	}
	return app + "|" + strings.TrimSpace(cwd)
}

func WildcardKey(app string) string {
	if app = strings.TrimSpace(app); app == "" {
		app = "Unknown"
	}
	return app + "|*"
}

func (m *Manager) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 16)
	m.mu.Lock()
	m.subscribers[ch] = struct{}{}
	m.mu.Unlock()
	return ch, func() {
		m.mu.Lock()
		if _, ok := m.subscribers[ch]; ok {
			delete(m.subscribers, ch)
			close(ch)
		}
		m.mu.Unlock()
	}
}

func (m *Manager) broadcast() {
	m.mu.RLock()
	subs := make([]chan struct{}, 0, len(m.subscribers))
	for ch := range m.subscribers {
		subs = append(subs, ch)
	}
	m.mu.RUnlock()
	for _, ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (m *Manager) RecordActivity(info caller.Info, source, alias, cmd string) {
	info = NormalizeInfo(info, source)
	key := CallerKey(info.App, info.Cwd)

	m.mu.Lock()
	c, ok := m.callers[key]
	if !ok {
		c = &model.ActiveCaller{Key: key, App: info.App, Cwd: info.Cwd}
		m.callers[key] = c
	}
	if info.Path != "" {
		c.Path = info.Path
	}
	if info.PID != 0 {
		c.PID = info.PID
	}
	if source != "" {
		c.Source = source
	}
	if cmd != "" {
		c.LastCommand = cmd
	}
	if alias != "" {
		c.LastAlias = alias
	}
	c.LastSeen = time.Now().UTC()
	c.CallCount++
	c.Paused = m.isPausedLocked(key, info.App)
	m.mu.Unlock()
	m.broadcast()
}

func (m *Manager) isPausedLocked(exactKey, app string) bool {
	return m.paused[exactKey] || m.paused[WildcardKey(app)]
}

func (m *Manager) ListCallers() []model.ActiveCaller {
	m.mu.RLock()
	out := make([]model.ActiveCaller, 0, len(m.callers))
	for _, c := range m.callers {
		cp := *c
		cp.Paused = m.isPausedLocked(cp.Key, cp.App)
		out = append(out, cp)
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastSeen.Equal(out[j].LastSeen) {
			return out[i].LastSeen.After(out[j].LastSeen)
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func (m *Manager) ListRules() []model.CallerACLRule {
	m.mu.RLock()
	out := make([]model.CallerACLRule, 0, len(m.rules))
	for _, r := range m.rules {
		out = append(out, r)
	}
	m.mu.RUnlock()
	sortRules(out)
	return out
}

func (m *Manager) persistedRulesLocked() []model.CallerACLRule {
	out := make([]model.CallerACLRule, 0)
	for _, r := range m.rules {
		if r.Persist {
			out = append(out, r)
		}
	}
	sortRules(out)
	return out
}

func sortRules(rules []model.CallerACLRule) {
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].CallerKey != rules[j].CallerKey {
			return rules[i].CallerKey < rules[j].CallerKey
		}
		return rules[i].ConnectionID < rules[j].ConnectionID
	})
}

func (m *Manager) persistAndBroadcast(persisted []model.CallerACLRule, onPersist func([]model.CallerACLRule)) {
	if onPersist != nil {
		onPersist(persisted)
	}
	m.broadcast()
}

func (m *Manager) SetRule(rule model.CallerACLRule) {
	ck := strings.TrimSpace(rule.CallerKey)
	if ck == "" {
		return
	}
	cid := normalizeConnID(rule.ConnectionID)
	rk := ruleMapKey{ck, cid}

	m.mu.Lock()
	if rule.Mode == "" || rule.Mode == model.CallerACLInherit {
		delete(m.rules, rk)
	} else {
		rule.CallerKey, rule.ConnectionID, rule.UpdatedAt = ck, cid, time.Now().UTC()
		m.rules[rk] = rule
	}
	persisted, onPersist := m.persistedRulesLocked(), m.onPersist
	m.mu.Unlock()
	m.persistAndBroadcast(persisted, onPersist)
}

func (m *Manager) DeleteRule(callerKey, connID string) {
	ck := strings.TrimSpace(callerKey)
	if ck == "" {
		return
	}
	m.mu.Lock()
	delete(m.rules, ruleMapKey{ck, normalizeConnID(connID)})
	persisted, onPersist := m.persistedRulesLocked(), m.onPersist
	m.mu.Unlock()
	m.persistAndBroadcast(persisted, onPersist)
}

func (m *Manager) SetPaused(callerKey string, paused bool) {
	ck := strings.TrimSpace(callerKey)
	if ck == "" {
		return
	}
	m.mu.Lock()
	if paused {
		m.paused[ck] = true
	} else {
		delete(m.paused, ck)
	}
	for _, c := range m.callers {
		c.Paused = m.isPausedLocked(c.Key, c.App)
	}
	m.mu.Unlock()
	m.broadcast()
}

// Evaluate resolves the effective CallerACLMode and pause state for (info, connID).
func (m *Manager) Evaluate(info caller.Info, connID string) (model.CallerACLMode, bool) {
	exactKey, wildKey := CallerKey(info.App, info.Cwd), WildcardKey(info.App)
	m.mu.RLock()
	defer m.mu.RUnlock()
	paused := m.isPausedLocked(exactKey, info.App)
	for _, k := range [4]ruleMapKey{{exactKey, connID}, {exactKey, "*"}, {wildKey, connID}, {wildKey, "*"}} {
		if r, ok := m.rules[k]; ok {
			return r.Mode, paused
		}
	}
	return model.CallerACLInherit, paused
}
