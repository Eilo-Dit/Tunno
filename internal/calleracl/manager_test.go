package calleracl

import (
	"sync"
	"testing"
	"time"

	"github.com/Eilo-Dit/Tunno/internal/caller"
	"github.com/Eilo-Dit/Tunno/internal/model"
)

func TestManager_EvaluatePriorityAndPause(t *testing.T) {
	var persisted [][]model.CallerACLRule
	mgr := NewManager([]model.CallerACLRule{
		{CallerKey: "Cursor|*", ConnectionID: "*", Mode: model.CallerACLReadOnly, Persist: true},
	}, func(rules []model.CallerACLRule) { persisted = append(persisted, rules) })

	ci := caller.Info{App: "Cursor", Cwd: "/work/app", PID: 1234}

	if mode, paused := mgr.Evaluate(ci, "conn-1"); mode != model.CallerACLReadOnly || paused {
		t.Fatalf("expected (read-only, false), got (%q, %v)", mode, paused)
	}

	mgr.SetRule(model.CallerACLRule{CallerKey: "Cursor|*", ConnectionID: "conn-1", Mode: model.CallerACLDeny})
	if mode, _ := mgr.Evaluate(ci, "conn-1"); mode != model.CallerACLDeny {
		t.Fatalf("expected deny for (Cursor|*, conn-1), got %q", mode)
	}
	if mode, _ := mgr.Evaluate(ci, "conn-2"); mode != model.CallerACLReadOnly {
		t.Fatalf("expected read-only for conn-2, got %q", mode)
	}

	mgr.SetRule(model.CallerACLRule{CallerKey: "Cursor|/work/app", ConnectionID: "*", Mode: model.CallerACLReadWrite, Persist: true})
	if mode, _ := mgr.Evaluate(ci, "conn-1"); mode != model.CallerACLReadWrite {
		t.Fatalf("expected read-write for (Cursor|/work/app, *), got %q", mode)
	}

	mgr.SetRule(model.CallerACLRule{CallerKey: "Cursor|/work/app", ConnectionID: "conn-1", Mode: model.CallerACLDeny})
	if mode, _ := mgr.Evaluate(ci, "conn-1"); mode != model.CallerACLDeny {
		t.Fatalf("expected deny for exact/exact, got %q", mode)
	}

	mgr.SetRule(model.CallerACLRule{CallerKey: "Cursor|/work/app", ConnectionID: "conn-1", Mode: model.CallerACLInherit})
	if mode, _ := mgr.Evaluate(ci, "conn-1"); mode != model.CallerACLReadWrite {
		t.Fatalf("expected fallback to read-write after inherit removal, got %q", mode)
	}

	mgr.SetPaused("Cursor|*", true)
	if _, paused := mgr.Evaluate(ci, "conn-1"); !paused {
		t.Fatalf("expected paused=true when Cursor|* is paused")
	}
	mgr.SetPaused("Cursor|*", false)
	if _, paused := mgr.Evaluate(ci, "conn-1"); paused {
		t.Fatalf("expected paused=false after unpausing Cursor|*")
	}
	mgr.SetPaused("Cursor|/work/app", true)
	if _, paused := mgr.Evaluate(ci, "conn-1"); !paused {
		t.Fatalf("expected paused=true for exact key")
	}
	if _, paused := mgr.Evaluate(caller.Info{App: "Cursor", Cwd: "/work/other"}, "conn-1"); paused {
		t.Fatalf("expected paused=false for different cwd")
	}

	if len(persisted) == 0 || len(persisted[len(persisted)-1]) != 2 {
		t.Fatalf("expected 2 persisted rules, got %+v", persisted)
	}
	mgr.DeleteRule("Cursor|/work/app", "*")
	if len(persisted[len(persisted)-1]) != 1 {
		t.Fatalf("expected 1 persisted rule after delete, got %+v", persisted[len(persisted)-1])
	}
}

func TestManager_RecordActivitySortingAndSubscribe(t *testing.T) {
	mgr := NewManager(nil, nil)
	ch, unsub := mgr.Subscribe()
	defer unsub()

	mgr.RecordActivity(caller.Info{App: "Cursor", Cwd: "/a", PID: 10}, "cli", "prod-db", "SELECT 1")
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatalf("expected subscriber notification on RecordActivity")
	}

	time.Sleep(2 * time.Millisecond)
	mgr.RecordActivity(caller.Info{App: "Claude Code", Cwd: "/b", PID: 20}, "mcp", "dev-ssh", "ls")
	mgr.RecordActivity(caller.Info{App: "Claude Code", Cwd: "/b", PID: 20}, "mcp", "dev-ssh", "pwd")

	callers := mgr.ListCallers()
	if len(callers) != 2 || callers[0].App != "Claude Code" || callers[0].CallCount != 2 || callers[0].LastCommand != "pwd" || callers[1].App != "Cursor" || callers[1].CallCount != 1 {
		t.Fatalf("unexpected callers: %+v", callers)
	}
}

func TestManager_ConcurrentSafety(t *testing.T) {
	mgr := NewManager(nil, nil)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			ci := caller.Info{App: "Cursor", Cwd: "/repo", PID: id}
			for j := 0; j < 25; j++ {
				mgr.RecordActivity(ci, "cli", "alias", "cmd")
				_, _ = mgr.Evaluate(ci, "conn-1")
				mgr.SetRule(model.CallerACLRule{CallerKey: "Cursor|/repo", ConnectionID: "conn-1", Mode: model.CallerACLReadOnly})
				mgr.SetPaused("Cursor|/repo", j%2 == 0)
				_ = mgr.ListCallers()
				_ = mgr.ListRules()
			}
		}(i)
	}
	wg.Wait()
}
