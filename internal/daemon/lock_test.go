package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Eilo-Dit/Tunno/internal/connector"
	"github.com/Eilo-Dit/Tunno/internal/guard"
	"github.com/Eilo-Dit/Tunno/internal/vault"
)

func TestLockFileNonBlockAndRelease(t *testing.T) {
	path := DaemonLockPath(t.TempDir())
	f1, err := lockFile(path, true)
	if err != nil {
		t.Fatalf("first lockFile failed: %v", err)
	}
	if _, err := lockFile(path, true); !errors.Is(err, errLockBusy) {
		t.Fatalf("expected errLockBusy, got %v", err)
	}
	unlockFile(f1)

	f2, err := lockFile(path, true)
	if err != nil {
		t.Fatalf("lockFile after unlock failed: %v", err)
	}
	unlockFile(f2)
}

func TestDaemonSingleInstanceLock(t *testing.T) {
	dir := t.TempDir()
	store, err := vault.NewStore(dir, vault.WithMemoryKeyring())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer store.Close()

	ready := make(chan int, 1)
	srv1, err := NewServer(ServerConfig{
		Store: store, Guard: guard.NewChecker(), Connector: connector.NewManager(),
		DataDir: dir, Token: "tok-1", Port: 0,
		OnReady: func(port int, _ string) { ready <- port },
	})
	if err != nil {
		t.Fatalf("NewServer 1: %v", err)
	}

	ctx1, cancel1 := context.WithCancel(context.Background())
	errCh1 := make(chan error, 1)
	go func() { errCh1 <- srv1.ListenAndServe(ctx1) }()

	select {
	case <-ready:
	case err := <-errCh1:
		t.Fatalf("srv1 exited early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for srv1")
	}

	// Second daemon on the same DataDir must fail immediately with ErrDaemonAlreadyRunning.
	srv2, err := NewServer(ServerConfig{
		Store: store, Guard: guard.NewChecker(), Connector: connector.NewManager(),
		DataDir: dir, Token: "tok-2", Port: 0,
	})
	if err != nil {
		t.Fatalf("NewServer 2: %v", err)
	}
	if err := srv2.ListenAndServe(context.Background()); !errors.Is(err, ErrDaemonAlreadyRunning) {
		t.Fatalf("expected ErrDaemonAlreadyRunning, got %v", err)
	}

	cancel1()
	if err := <-errCh1; err != nil {
		t.Fatalf("srv1 shutdown err: %v", err)
	}

	// After srv1 exits, a new daemon on the same DataDir must acquire the lock cleanly.
	ready3 := make(chan int, 1)
	srv3, err := NewServer(ServerConfig{
		Store: store, Guard: guard.NewChecker(), Connector: connector.NewManager(),
		DataDir: dir, Token: "tok-3", Port: 0,
		OnReady: func(port int, _ string) { ready3 <- port },
	})
	if err != nil {
		t.Fatalf("NewServer 3: %v", err)
	}
	ctx3, cancel3 := context.WithCancel(context.Background())
	errCh3 := make(chan error, 1)
	go func() { errCh3 <- srv3.ListenAndServe(ctx3) }()
	select {
	case <-ready3:
	case err := <-errCh3:
		t.Fatalf("srv3 exited early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for srv3")
	}
	cancel3()
	if err := <-errCh3; err != nil {
		t.Fatalf("srv3 shutdown err: %v", err)
	}
}

func TestDaemonLogRotationAndTail(t *testing.T) {
	dir := t.TempDir()
	logPath := DaemonLogPath(dir)
	if err := os.WriteFile(logPath, make([]byte, maxDaemonLogBytes+16), 0o600); err != nil {
		t.Fatalf("seed big log: %v", err)
	}
	f, err := openDaemonLog(dir)
	if err != nil {
		t.Fatalf("openDaemonLog: %v", err)
	}
	_, _ = f.WriteString("line1\nline2\nline3\nfatal boom\n")
	_ = f.Close()

	if _, err := os.Stat(logPath + ".old"); err != nil {
		t.Fatalf("expected rotated daemon.log.old, got %v", err)
	}
	tail := tailDaemonLog(dir, 2)
	if tail != "line3\nfatal boom" {
		t.Fatalf("unexpected tail: %q", tail)
	}
}

func TestRecoverMiddlewareReturnsJSON500(t *testing.T) {
	h := RecoverMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom test")
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/boom", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("expected JSON body, got %q (%v)", rec.Body.String(), err)
	}
	if body["code"] != "INTERNAL_PANIC" || !strings.Contains(body["error"], "boom test") {
		t.Fatalf("unexpected error payload: %+v", body)
	}
}

func TestForceStopCleansStaleState(t *testing.T) {
	dir := t.TempDir()
	if err := WriteState(dir, State{PID: 9999999, Port: 19999, Token: "stale", StartedAt: time.Now()}); err != nil {
		t.Fatalf("WriteState: %v", err)
	}
	stopped, err := ForceStop(context.Background(), dir)
	if err != nil || !stopped {
		t.Fatalf("ForceStop stale state: stopped=%v err=%v", stopped, err)
	}
	if _, err := ReadState(dir); err == nil {
		t.Fatal("expected stale daemon.json to be removed")
	}
}
