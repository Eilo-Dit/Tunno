package mcp

import (
	"context"
	"net/http"

	"github.com/EiloPike/Tunno/internal/model"
	"github.com/mark3labs/mcp-go/server"
)

// Backend abstracts the operations required by the MCP server tools.
type Backend interface {
	ListConnections(ctx context.Context, connType string) ([]model.Connection, error)
	SSHExec(ctx context.Context, alias, command string, timeoutSec int) (*model.ExecResult, error)
	SSHUpload(ctx context.Context, alias, localPath, remotePath string) (int64, error)
	SSHDownload(ctx context.Context, alias, remotePath, localPath string) (int64, error)
	SQLQuery(ctx context.Context, alias, query string, limit int) (*model.SQLResult, error)
	SQLSchema(ctx context.Context, alias, database, table string) (*model.SchemaResult, error)
	RedisExec(ctx context.Context, alias string, args []string) (*model.RedisResult, error)
}

func NewServer(backend Backend, version string) *server.MCPServer {
	if version == "" {
		version = "0.1.0"
	}
	s := server.NewMCPServer("tunno", version, server.WithToolCapabilities(false))
	registerTools(s, backend)
	return s
}

func ServeStdio(backend Backend, version string) error {
	return server.ServeStdio(NewServer(backend, version))
}

func NewHTTPHandler(backend Backend, version string) http.Handler {
	return server.NewStreamableHTTPServer(NewServer(backend, version),
		server.WithEndpointPath("/mcp"),
		server.WithStateLess(true),
		server.WithDisableLocalhostProtection(true),
	)
}
