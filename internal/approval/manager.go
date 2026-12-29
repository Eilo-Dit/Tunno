package approval

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Eilo-Dit/Tunno/internal/model"
	"github.com/google/uuid"
)

var (
	ErrDenied   = errors.New("execution denied by user")
	ErrTimeout  = errors.New("execution approval timed out")
	ErrNotFound = errors.New("approval request not found")
)

const sessionGrantTTL = 15 * time.Minute

// Event is broadcast to connected UI clients over SSE (/api/events).
type Event struct {
	Type     string                 `json:"type"` // "approval_requested" | "approval_resolved"
	Approval *model.PendingApproval `json:"approval,omitempty"`
	ID       string                 `json:"id,omitempty"`
	Status   string                 `json:"status,omitempty"`
}

type waitSlot struct {
	req      model.PendingApproval
	resultCh chan string
}

// Manager coordinates real-time human-in-the-loop approvals, 15-minute session grants,
// and SSE event fan-out to connected Web UI clients.
type Manager struct {
	mu          sync.Mutex
	pending     map[string]*waitSlot
	grants      map[string]time.Time
	subscribers map[chan Event]struct{}
	onRequest   func(req model.PendingApproval)
}

func NewManager(onRequest func(req model.PendingApproval)) *Manager {
	return &Manager{
		pending: map[string]*waitSlot{}, grants: map[string]time.Time{},
		subscribers: map[chan Event]struct{}{}, onRequest: onRequest,
	}
}

func (m *Manager) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 32)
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

func (m *Manager) broadcast(ev Event) {
	m.mu.Lock()
	subs := make([]chan Event, 0, len(m.subscribers))
	for ch := range m.subscribers {
		subs = append(subs, ch)
	}
	m.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (m *Manager) ListPending() []model.PendingApproval {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]model.PendingApproval, 0, len(m.pending))
	for _, slot := range m.pending {
		out = append(out, slot.req)
	}
	return out
}

func grantKey(callerApp, connID string) string {
	app := strings.ToLower(strings.TrimSpace(callerApp))
	if app == "" {
		app = "unknown"
	}
	return app + "|" + connID
}

func (m *Manager) HasSessionGrant(callerApp, connID string) bool {
	key := grantKey(callerApp, connID)
	m.mu.Lock()
	defer m.mu.Unlock()
	exp, ok := m.grants[key]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(m.grants, key)
		return false
	}
	return true
}

func (m *Manager) Request(ctx context.Context, req model.PendingApproval, timeout time.Duration) (string, error) {
	if m.HasSessionGrant(req.CallerApp, req.ConnectionID) {
		return "approved_session", nil
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	now := time.Now()
	req.ID, req.CreatedAt, req.ExpiresAt = uuid.NewString(), now, now.Add(timeout)
	slot := &waitSlot{req: req, resultCh: make(chan string, 1)}

	m.mu.Lock()
	m.pending[req.ID] = slot
	onReq := m.onRequest
	m.mu.Unlock()

	reqCopy := req
	m.broadcast(Event{Type: "approval_requested", Approval: &reqCopy})
	if onReq != nil {
		go onReq(reqCopy)
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	cleanup := func(status string) {
		m.mu.Lock()
		delete(m.pending, req.ID)
		m.mu.Unlock()
		m.broadcast(Event{Type: "approval_resolved", ID: req.ID, Status: status})
	}

	select {
	case status := <-slot.resultCh:
		if status == "approved" || status == "approved_session" {
			return status, nil
		}
		return "denied", ErrDenied
	case <-timer.C:
		cleanup("timeout")
		return "timeout", fmt.Errorf("%w (%ds)", ErrTimeout, int(timeout.Seconds()))
	case <-ctx.Done():
		cleanup("cancelled")
		return "denied", ctx.Err()
	}
}

func (m *Manager) Resolve(id string, decision model.ApprovalDecision) error {
	m.mu.Lock()
	slot, ok := m.pending[id]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}
	delete(m.pending, id)
	status := "denied"
	switch decision {
	case model.DecisionApproveSession:
		status = "approved_session"
		m.grants[grantKey(slot.req.CallerApp, slot.req.ConnectionID)] = time.Now().Add(sessionGrantTTL)
	case model.DecisionApproveOnce:
		status = "approved"
	}
	m.mu.Unlock()

	select {
	case slot.resultCh <- status:
	default:
	}
	m.broadcast(Event{Type: "approval_resolved", ID: id, Status: status})
	return nil
}

// ResolvePolicy determines the effective approval policy for a connection.
func ResolvePolicy(conn model.Connection, defaultPolicy string) model.ApprovalPolicy {
	if raw, ok := conn.Options["approval_policy"].(string); ok {
		switch p := model.ApprovalPolicy(strings.ToLower(strings.TrimSpace(raw))); p {
		case model.ApprovalAuto, model.ApprovalReadOnly, model.ApprovalAlways:
			return p
		}
	}
	switch p := model.ApprovalPolicy(strings.ToLower(strings.TrimSpace(defaultPolicy))); p {
	case model.ApprovalAuto, model.ApprovalAlways:
		return p
	default:
		return model.ApprovalReadOnly
	}
}
