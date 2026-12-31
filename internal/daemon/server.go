package daemon

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	tunno "github.com/EiloPike/Tunno"
	"github.com/EiloPike/Tunno/internal/approval"
	"github.com/EiloPike/Tunno/internal/calleracl"
	"github.com/EiloPike/Tunno/internal/daemon/api"
	agentmcp "github.com/EiloPike/Tunno/internal/mcp"
	"github.com/EiloPike/Tunno/internal/model"
)

// ServerConfig configures the local Tunno Daemon HTTP/WS/MCP server.
type ServerConfig struct {
	Store         model.Store
	Guard         model.Guard
	Connector     model.ConnectorManager
	DataDir       string
	Token         string
	Version       string
	Port          int // 0 = pick ephemeral port on 127.0.0.1
	OnShowUI      func() bool
	OnSetTheme    func(isDark bool)
	OnSetLanguage func(lang string)
	OnReady       func(port int, token string)
}

// Server is the Tunno Daemon HTTP server.
type Server struct {
	cfg         ServerConfig
	startedAt   time.Time
	portMu      sync.RWMutex
	port        int
	apiHandler  *api.Handler
	idleWatcher *IdleWatcher
	httpServer  *http.Server
	stopOnce    sync.Once
	stopCh      chan struct{}
}

// NewServer constructs a Daemon Server ready to be served via ListenAndServe or Handler().
func NewServer(cfg ServerConfig) (*Server, error) {
	if cfg.Token == "" {
		tok, err := GenerateToken()
		if err != nil {
			return nil, err
		}
		cfg.Token = tok
	}
	if cfg.Version == "" {
		cfg.Version = "0.1.0"
	}

	s := &Server{cfg: cfg, startedAt: time.Now(), port: cfg.Port, stopCh: make(chan struct{})}
	getSettings := func() (model.GuardSettings, bool) {
		if cfg.Store == nil {
			return model.GuardSettings{}, false
		}
		st, err := cfg.Store.GetSettings()
		return st, err == nil
	}

	s.idleWatcher = NewIdleWatcher(func() int {
		if st, ok := getSettings(); ok {
			return st.IdleTimeoutMin
		}
		return 0
	}, s.RequestStop)

	approvalMgr := approval.NewManager(func(model.PendingApproval) {
		autoFocus := true
		if st, ok := getSettings(); ok {
			autoFocus = st.ApprovalAutoFocus
		}
		if autoFocus && cfg.OnShowUI != nil {
			cfg.OnShowUI()
		}
	})

	var initialACLRules []model.CallerACLRule
	if st, ok := getSettings(); ok {
		initialACLRules = st.CallerACLRules
	}
	callerACLMgr := calleracl.NewManager(initialACLRules, func(persisted []model.CallerACLRule) {
		if cfg.Store == nil {
			return
		}
		st, err := cfg.Store.GetSettings()
		if err != nil {
			st = model.DefaultGuardSettings()
		}
		st.CallerACLRules = persisted
		_ = cfg.Store.SaveSettings(st)
	})

	s.apiHandler = api.NewHandler(api.Deps{
		Store: cfg.Store, Guard: cfg.Guard, Connector: cfg.Connector,
		Approval: approvalMgr, CallerACL: callerACLMgr,
		Version: cfg.Version, DataDir: cfg.DataDir, Token: cfg.Token,
		Port: s.Port, StartedAt: s.startedAt,
		OnWSOpen: s.idleWatcher.AddSession, OnWSClose: s.idleWatcher.RemoveSession,
		OnStop: s.RequestStop, OnShowUI: cfg.OnShowUI,
		OnSetTheme: cfg.OnSetTheme, OnSetLanguage: cfg.OnSetLanguage,
	})
	return s, nil
}

func (s *Server) Port() int {
	s.portMu.RLock()
	defer s.portMu.RUnlock()
	return s.port
}

func (s *Server) Token() string { return s.cfg.Token }

func (s *Server) WritePTY(termID string, data []byte) bool {
	return s.apiHandler != nil && s.apiHandler.WritePTY(termID, data)
}

func (s *Server) RequestStop() { s.stopOnce.Do(func() { close(s.stopCh) }) }

// Handler builds the full HTTP handler chain (Host check -> Auth -> Routes + MCP + SPA).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.apiHandler.RegisterRoutes(mux)
	mux.Handle("/mcp", agentmcp.NewHTTPHandler(&inProcessMCPBackend{h: s.apiHandler}, s.cfg.Version))

	spa := newSPAHandler()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeAuthError(w, http.StatusNotFound, "endpoint not found", "NOT_FOUND")
			return
		}
		spa.ServeHTTP(w, r)
	})
	return RecoverMiddleware(HostCheckMiddleware(s.Port, AuthMiddleware(s.cfg.Token, s.idleWatcher.Touch, mux)))
}

const defaultPreferredPort = 19820

// ListenAndServe binds 127.0.0.1:<port>, writes daemon.json, and serves until ctx is cancelled or stop is requested.
func (s *Server) ListenAndServe(ctx context.Context) error {
	if s.cfg.DataDir != "" {
		dl, err := lockFile(DaemonLockPath(s.cfg.DataDir), true)
		if err != nil {
			if errors.Is(err, errLockBusy) {
				return ErrDaemonAlreadyRunning
			}
			return fmt.Errorf("acquire daemon lock: %w", err)
		}
		defer unlockFile(dl)
	}
	var ln net.Listener
	var err error
	if s.cfg.Port == 0 {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", defaultPreferredPort))
		if err != nil {
			ln, err = net.Listen("tcp", "127.0.0.1:0")
		}
	} else {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", s.cfg.Port))
	}
	if err != nil {
		return fmt.Errorf("listen 127.0.0.1:%d: %w", s.cfg.Port, err)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close()
		return errors.New("unexpected listener address type")
	}

	s.portMu.Lock()
	s.port = tcpAddr.Port
	s.portMu.Unlock()

	if s.cfg.DataDir != "" {
		if err := WriteState(s.cfg.DataDir, State{PID: os.Getpid(), Port: tcpAddr.Port, Token: s.cfg.Token, StartedAt: s.startedAt}); err != nil {
			_ = ln.Close()
			return fmt.Errorf("write daemon state: %w", err)
		}
		defer RemoveState(s.cfg.DataDir)
	}
	if s.cfg.OnReady != nil {
		s.cfg.OnReady(tcpAddr.Port, s.cfg.Token)
	}

	s.httpServer = &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 15 * time.Second}
	s.idleWatcher.Start(30 * time.Second)
	defer s.idleWatcher.Stop()

	errCh := make(chan error, 1)
	go func() {
		if err := s.httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
	case <-s.stopCh:
	case err := <-errCh:
		return err
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.httpServer.Shutdown(shutdownCtx)
	return nil
}

type inProcessMCPBackend struct{ h *api.Handler }

func (b *inProcessMCPBackend) ListConnections(ctx context.Context, connType string) ([]model.Connection, error) {
	return b.h.ListConnectionsForCaller(ctx, connType, "", "mcp")
}
func (b *inProcessMCPBackend) SSHExec(ctx context.Context, alias, command string, timeoutSec int) (*model.ExecResult, error) {
	return b.h.ExecSSH(ctx, alias, command, timeoutSec, "mcp")
}
func (b *inProcessMCPBackend) SSHUpload(ctx context.Context, alias, localPath, remotePath string) (int64, error) {
	return b.h.UploadLocalFile(ctx, alias, localPath, remotePath, "mcp")
}
func (b *inProcessMCPBackend) SSHDownload(ctx context.Context, alias, remotePath, localPath string) (int64, error) {
	return b.h.DownloadToLocalFile(ctx, alias, remotePath, localPath, "mcp")
}
func (b *inProcessMCPBackend) SQLQuery(ctx context.Context, alias, query string, limit int) (*model.SQLResult, error) {
	return b.h.QuerySQL(ctx, alias, query, limit, "mcp")
}
func (b *inProcessMCPBackend) SQLSchema(ctx context.Context, alias, database, table string) (*model.SchemaResult, error) {
	return b.h.GetSchema(ctx, alias, database, table, "mcp")
}
func (b *inProcessMCPBackend) RedisExec(ctx context.Context, alias string, args []string) (*model.RedisResult, error) {
	return b.h.ExecRedis(ctx, alias, args, "mcp")
}

func newSPAHandler() http.Handler {
	distFS, err := tunno.WebDistFS()
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "web UI not available", http.StatusNotFound)
		})
	}
	fileServer := http.FileServer(http.FS(distFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" || clean == "." {
			clean = "index.html"
		}
		if f, err := distFS.Open(clean); err == nil {
			stat, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !stat.IsDir() {
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		indexBytes, err := fs.ReadFile(distFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(indexBytes)
	})
}
