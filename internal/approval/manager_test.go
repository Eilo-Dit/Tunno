package approval

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EiloPike/Tunno/internal/model"
)

func TestResolvePolicy(t *testing.T) {
	cases := []struct {
		conn model.Connection
		def  string
		want model.ApprovalPolicy
	}{
		{model.Connection{ID: "c1"}, "auto", model.ApprovalAuto},
		{model.Connection{ID: "c1"}, "read-only", model.ApprovalReadOnly},
		{model.Connection{ID: "c1"}, "always", model.ApprovalAlways},
		{model.Connection{ID: "c1"}, "unknown-value", model.ApprovalReadOnly},
		{model.Connection{ID: "c2", Options: map[string]any{"approval_policy": "auto"}}, "always", model.ApprovalAuto},
		{model.Connection{ID: "c3", Options: map[string]any{"approval_policy": "always"}}, "auto", model.ApprovalAlways},
		{model.Connection{ID: "c4", Options: map[string]any{"approval_policy": "read-only"}}, "auto", model.ApprovalReadOnly},
	}
	for _, tc := range cases {
		if got := ResolvePolicy(tc.conn, tc.def); got != tc.want {
			t.Fatalf("ResolvePolicy(%s, %q) = %q, want %q", tc.conn.ID, tc.def, got, tc.want)
		}
	}
}

func waitEvent(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE event")
		return Event{}
	}
}

func TestApproveOnceAndSSE(t *testing.T) {
	var onReqCalled atomic.Int32
	mgr := NewManager(func(model.PendingApproval) { onReqCalled.Add(1) })
	ch, unsub := mgr.Subscribe()
	defer unsub()

	type res struct {
		status string
		err    error
	}
	done := make(chan res, 1)
	go func() {
		st, err := mgr.Request(context.Background(), model.PendingApproval{
			ConnectionID: "conn-1", ConnectionAlias: "prod-1", CallerApp: "Cursor",
			Action: "exec", Command: "systemctl restart nginx", IsWrite: true,
		}, 5*time.Second)
		done <- res{st, err}
	}()

	ev := waitEvent(t, ch)
	if ev.Type != "approval_requested" || ev.Approval == nil {
		t.Fatalf("unexpected SSE event: %+v", ev)
	}
	reqID := ev.Approval.ID
	if pending := mgr.ListPending(); len(pending) != 1 || pending[0].ID != reqID {
		t.Fatalf("unexpected ListPending: %+v", pending)
	}
	if err := mgr.Resolve(reqID, model.DecisionApproveOnce); err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if ev2 := waitEvent(t, ch); ev2.Type != "approval_resolved" || ev2.ID != reqID || ev2.Status != "approved" {
		t.Fatalf("unexpected resolved SSE event: %+v", ev2)
	}
	if r := <-done; r.err != nil || r.status != "approved" {
		t.Fatalf("Request = (%q, %v), want (approved, nil)", r.status, r.err)
	}
	if mgr.HasSessionGrant("Cursor", "conn-1") {
		t.Fatal("ApproveOnce should not create a session grant")
	}
	for deadline := time.Now().Add(time.Second); onReqCalled.Load() == 0 && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
	}
	if onReqCalled.Load() != 1 {
		t.Fatalf("expected onRequest called once, got %d", onReqCalled.Load())
	}
}

func TestApproveSessionGrant(t *testing.T) {
	mgr := NewManager(nil)
	ch, unsub := mgr.Subscribe()
	defer unsub()

	done := make(chan error, 1)
	go func() {
		st, err := mgr.Request(context.Background(), model.PendingApproval{
			ConnectionID: "conn-sess", CallerApp: "Claude Code", Command: "rm /tmp/foo", IsWrite: true,
		}, 5*time.Second)
		if err == nil && st != "approved_session" {
			err = errors.New("unexpected status: " + st)
		}
		done <- err
	}()

	reqID := waitEvent(t, ch).Approval.ID
	if err := mgr.Resolve(reqID, model.DecisionApproveSession); err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("first Request failed: %v", err)
	}
	if !mgr.HasSessionGrant("Claude Code", "conn-sess") || !mgr.HasSessionGrant("claude code", "conn-sess") || mgr.HasSessionGrant("Claude Code", "conn-other") {
		t.Fatal("unexpected session grant state")
	}
	if st, err := mgr.Request(context.Background(), model.PendingApproval{
		ConnectionID: "conn-sess", CallerApp: "Claude Code", Command: "rm /tmp/bar", IsWrite: true,
	}, 100*time.Millisecond); err != nil || st != "approved_session" {
		t.Fatalf("cached Request = (%q, %v)", st, err)
	}
}

func TestDenyAndTimeoutAndUnsubscribe(t *testing.T) {
	mgr := NewManager(nil)
	ch, unsub := mgr.Subscribe()
	defer unsub()

	// Deny
	done := make(chan error, 1)
	go func() {
		_, err := mgr.Request(context.Background(), model.PendingApproval{
			ConnectionID: "conn-deny", CallerApp: "Codex", Command: "drop table users", IsWrite: true,
		}, 5*time.Second)
		done <- err
	}()
	if err := mgr.Resolve(waitEvent(t, ch).Approval.ID, model.DecisionDeny); err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	_ = waitEvent(t, ch) // approval_resolved
	if err := <-done; !errors.Is(err, ErrDenied) {
		t.Fatalf("expected ErrDenied, got %v", err)
	}

	// Timeout
	if st, err := mgr.Request(context.Background(), model.PendingApproval{
		ConnectionID: "conn-to", CallerApp: "CLI", Command: "reboot", IsWrite: true,
	}, 50*time.Millisecond); !errors.Is(err, ErrTimeout) || st != "timeout" || len(mgr.ListPending()) != 0 {
		t.Fatalf("timeout Request = (%q, %v), pending=%d", st, err, len(mgr.ListPending()))
	}
	if ev1, ev2 := waitEvent(t, ch), waitEvent(t, ch); ev1.Type != "approval_requested" || ev2.Type != "approval_resolved" || ev2.Status != "timeout" {
		t.Fatalf("unexpected events: %+v, %+v", ev1, ev2)
	}

	// Resolve not found & idempotent unsubscribe
	if err := mgr.Resolve("nonexistent", model.DecisionApproveOnce); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	ch2, unsub2 := mgr.Subscribe()
	unsub2()
	unsub2()
	if _, ok := <-ch2; ok {
		t.Fatal("expected channel closed after unsubscribe")
	}
}
