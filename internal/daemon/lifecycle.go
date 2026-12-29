package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// State is persisted to ~/.tunno/daemon.json with mode 0600.
type State struct {
	PID        int       `json:"pid"`
	Port       int       `json:"port"`
	SocketPath string    `json:"socket_path,omitempty"`
	Token      string    `json:"token"`
	StartedAt  time.Time `json:"started_at"`
}

// HealthResponse is returned by GET /health.
type HealthResponse struct {
	Status        string `json:"status"`
	PID           int    `json:"pid"`
	UptimeSec     int64  `json:"uptime_sec"`
	ActiveTunnels int    `json:"active_tunnels"`
	Port          int    `json:"port"`
}

// DefaultDataDir returns ~/.tunno (or TUNNO_DATA_DIR if set) and ensures it exists with 0700 permissions.
func DefaultDataDir() (string, error) {
	dir := os.Getenv("TUNNO_DATA_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		dir = filepath.Join(home, ".tunno")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create data dir %s: %w", dir, err)
	}
	_ = os.Chmod(dir, 0o700)
	return dir, nil
}

const maxDaemonLogBytes = 1 << 20 // 1 MiB

var (
	ErrDaemonAlreadyRunning = errors.New("tunno daemon is already running")
	errLockBusy             = errors.New("lock busy")
	localHTTPTransport      = &http.Transport{Proxy: nil}
)

func StateFilePath(dataDir string) string  { return filepath.Join(dataDir, "daemon.json") }
func DaemonLockPath(dataDir string) string { return filepath.Join(dataDir, "daemon.lock") }
func StartLockPath(dataDir string) string  { return filepath.Join(dataDir, "start.lock") }
func DaemonLogPath(dataDir string) string  { return filepath.Join(dataDir, "daemon.log") }

func openDaemonLog(dataDir string) (*os.File, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	logPath := DaemonLogPath(dataDir)
	if info, err := os.Stat(logPath); err == nil && info.Size() >= maxDaemonLogBytes {
		_ = os.Rename(logPath, logPath+".old")
	}
	return os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

func tailDaemonLog(dataDir string, maxLines int) string {
	f, err := os.Open(DaemonLogPath(dataDir))
	if err != nil {
		return ""
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > 4096 {
		_, _ = f.Seek(-4096, io.SeekEnd)
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if t := strings.TrimSpace(l); t != "" {
			out = append(out, t)
		}
	}
	if maxLines > 0 && len(out) > maxLines {
		out = out[len(out)-maxLines:]
	}
	return strings.Join(out, "\n")
}

// ForceStop gracefully stops the running daemon via HTTP, falling back to terminating its PID if unresponsive.
// Returns (wasRunning, error).
func ForceStop(ctx context.Context, dataDir string) (bool, error) {
	if dataDir == "" {
		var err error
		if dataDir, err = DefaultDataDir(); err != nil {
			return false, err
		}
	}
	st, readErr := ReadState(dataDir)
	lockHeld := false
	if dl, err := lockFile(DaemonLockPath(dataDir), true); err == nil {
		unlockFile(dl)
	} else if errors.Is(err, errLockBusy) {
		lockHeld = true
	}
	if readErr != nil && !lockHeld {
		return false, nil
	}
	if st != nil {
		stopCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_ = NewClient(fmt.Sprintf("http://127.0.0.1:%d", st.Port), st.Token, "cli").DaemonStop(stopCtx)
		cancel()
	}
	waitUnlocked := func(d time.Duration) bool {
		for deadline := time.Now().Add(d); time.Now().Before(deadline); time.Sleep(40 * time.Millisecond) {
			if dl, err := lockFile(DaemonLockPath(dataDir), true); err == nil {
				unlockFile(dl)
				return true
			}
		}
		return false
	}
	if !waitUnlocked(1 * time.Second) {
		if st != nil && st.PID > 0 {
			terminatePID(st.PID)
		}
		waitUnlocked(1 * time.Second)
	}
	_ = RemoveState(dataDir)
	return true, nil
}

// GenerateToken returns a cryptographically random 32-byte hex session token.
func GenerateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// WriteState atomically writes daemon.json with 0600 permissions.
func WriteState(dataDir string, st State) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	target := StateFilePath(dataDir)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, target)
}

func ReadState(dataDir string) (*State, error) {
	b, err := os.ReadFile(StateFilePath(dataDir))
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	if st.Port <= 0 || st.Token == "" {
		return nil, errors.New("invalid daemon state")
	}
	return &st, nil
}

func RemoveState(dataDir string) error {
	if err := os.Remove(StateFilePath(dataDir)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// ProbeHealth checks GET http://127.0.0.1:<port>/health.
func ProbeHealth(ctx context.Context, port int) (*HealthResponse, error) {
	if port <= 0 {
		return nil, errors.New("invalid port")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/health", port), nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 800 * time.Millisecond, Transport: localHTTPTransport}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("health check status %d", resp.StatusCode)
	}
	var hr HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&hr); err != nil {
		return nil, err
	}
	if hr.Status != "ok" {
		return nil, fmt.Errorf("unhealthy status: %q", hr.Status)
	}
	return &hr, nil
}

// EnsureRunning probes the existing daemon via daemon.json, or spawns a detached daemon and waits up to 3s.
// Concurrent callers serialize on start.lock so at most one daemon is spawned; if an old daemon holds
// daemon.lock but fails health checks (hung/unresponsive), it is terminated and replaced cleanly.
func EnsureRunning(ctx context.Context, dataDir string) (*State, error) {
	if dataDir == "" {
		var err error
		if dataDir, err = DefaultDataDir(); err != nil {
			return nil, err
		}
	}
	probe := func() *State {
		if st, err := ReadState(dataDir); err == nil {
			if _, err := ProbeHealth(ctx, st.Port); err == nil {
				return st
			}
		}
		return nil
	}
	if st := probe(); st != nil {
		return st, nil
	}

	startLock, err := lockFile(StartLockPath(dataDir), false)
	if err != nil {
		return nil, fmt.Errorf("acquire start lock: %w", err)
	}
	defer unlockFile(startLock)

	// Re-probe after acquiring start.lock in case a peer caller just started the daemon.
	if st := probe(); st != nil {
		return st, nil
	}

	// Check whether a hung daemon still holds daemon.lock.
	if dl, lerr := lockFile(DaemonLockPath(dataDir), true); lerr == nil {
		unlockFile(dl)
		_ = RemoveState(dataDir)
	} else if errors.Is(lerr, errLockBusy) {
		// Brief grace window in case it is still finishing startup.
		for deadline := time.Now().Add(500 * time.Millisecond); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if st := probe(); st != nil {
				return st, nil
			}
		}
		if st, rerr := ReadState(dataDir); rerr == nil && st.PID > 0 {
			terminatePID(st.PID)
		}
		_ = RemoveState(dataDir)
		for deadline := time.Now().Add(500 * time.Millisecond); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if dl2, err2 := lockFile(DaemonLockPath(dataDir), true); err2 == nil {
				unlockFile(dl2)
				break
			}
		}
	}

	exe, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("locate executable: %w", err)
	}
	cmd := exec.Command(exe, "daemon", "run", "--data-dir", dataDir)
	setDetachedProcAttr(cmd)
	var logFile *os.File
	if lf, lerr := openDaemonLog(dataDir); lerr == nil {
		logFile = lf
		cmd.Stdout = lf
		cmd.Stderr = lf
	}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		return nil, fmt.Errorf("spawn daemon: %w", err)
	}
	if logFile != nil {
		_ = logFile.Close()
	}
	_ = cmd.Process.Release()

	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if st := probe(); st != nil {
			return st, nil
		}
	}
	if tail := tailDaemonLog(dataDir, 8); tail != "" {
		return nil, fmt.Errorf("timed out waiting for tunno daemon to start (3s); recent daemon.log:\n%s", tail)
	}
	return nil, errors.New("timed out waiting for tunno daemon to start (3s)")
}

// IdleWatcher triggers a shutdown callback after a period of inactivity with zero active WS sessions.
type IdleWatcher struct {
	mu             sync.Mutex
	lastActivity   time.Time
	activeSessions atomic.Int64
	getTimeoutMin  func() int
	onIdle         func()
	stopCh         chan struct{}
	once           sync.Once
}

func NewIdleWatcher(getTimeoutMin func() int, onIdle func()) *IdleWatcher {
	return &IdleWatcher{lastActivity: time.Now(), getTimeoutMin: getTimeoutMin, onIdle: onIdle, stopCh: make(chan struct{})}
}

func (w *IdleWatcher) Touch() {
	w.mu.Lock()
	w.lastActivity = time.Now()
	w.mu.Unlock()
}

func (w *IdleWatcher) AddSession() {
	w.activeSessions.Add(1)
	w.Touch()
}

func (w *IdleWatcher) RemoveSession() {
	if w.activeSessions.Add(-1) < 0 {
		w.activeSessions.Store(0)
	}
	w.Touch()
}

func (w *IdleWatcher) ActiveSessions() int64 { return w.activeSessions.Load() }

func (w *IdleWatcher) Start(checkInterval time.Duration) {
	if checkInterval <= 0 {
		checkInterval = 30 * time.Second
	}
	go func() {
		ticker := time.NewTicker(checkInterval)
		defer ticker.Stop()
		for {
			select {
			case <-w.stopCh:
				return
			case <-ticker.C:
				if w.activeSessions.Load() > 0 || w.getTimeoutMin == nil {
					continue
				}
				timeoutMin := w.getTimeoutMin()
				if timeoutMin <= 0 {
					continue
				}
				w.mu.Lock()
				idleFor := time.Since(w.lastActivity)
				w.mu.Unlock()
				if idleFor >= time.Duration(timeoutMin)*time.Minute {
					if w.onIdle != nil {
						w.onIdle()
					}
					return
				}
			}
		}
	}()
}

func (w *IdleWatcher) Stop() { w.once.Do(func() { close(w.stopCh) }) }
