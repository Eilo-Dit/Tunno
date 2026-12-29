package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func jsonHandler(fn func(context.Context, mcp.CallToolRequest) (any, error)) server.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		v, err := fn(ctx, req)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("marshal result: %v", err)), nil
		}
		return mcp.NewToolResultText(string(b)), nil
	}
}

func reqStrings(req mcp.CallToolRequest, keys ...string) ([]string, error) {
	out := make([]string, len(keys))
	for i, k := range keys {
		v, err := req.RequireString(k)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func registerTools(s *server.MCPServer, backend Backend) {
	s.AddTool(
		mcp.NewTool("list_connections",
			mcp.WithDescription("List all configured Tunno connections (alias, type, env, access_mode, host, port, description). Never returns credentials."),
			mcp.WithString("type", mcp.Description("Optional connection type filter: ssh, ftp, clickhouse, mysql, postgres, redis")),
		),
		jsonHandler(func(ctx context.Context, req mcp.CallToolRequest) (any, error) {
			return backend.ListConnections(ctx, req.GetString("type", ""))
		}),
	)

	s.AddTool(
		mcp.NewTool("ssh_exec",
			mcp.WithDescription("Execute a shell command on a configured SSH connection and return stdout, stderr, and exit_code."),
			mcp.WithString("alias", mcp.Required(), mcp.Description("Connection alias or ID")),
			mcp.WithString("command", mcp.Required(), mcp.Description("Shell command to execute")),
			mcp.WithNumber("timeout", mcp.Description("Optional timeout in seconds (default 30, max 300)")),
		),
		jsonHandler(func(ctx context.Context, req mcp.CallToolRequest) (any, error) {
			a, err := reqStrings(req, "alias", "command")
			if err != nil {
				return nil, err
			}
			return backend.SSHExec(ctx, a[0], a[1], req.GetInt("timeout", 0))
		}),
	)

	s.AddTool(
		mcp.NewTool("ssh_upload",
			mcp.WithDescription("Upload a local file to a remote SSH server via SFTP."),
			mcp.WithString("alias", mcp.Required(), mcp.Description("SSH connection alias or ID")),
			mcp.WithString("local_path", mcp.Required(), mcp.Description("Path to the local file to upload")),
			mcp.WithString("remote_path", mcp.Required(), mcp.Description("Destination path on the remote server")),
		),
		jsonHandler(func(ctx context.Context, req mcp.CallToolRequest) (any, error) {
			a, err := reqStrings(req, "alias", "local_path", "remote_path")
			if err != nil {
				return nil, err
			}
			n, err := backend.SSHUpload(ctx, a[0], a[1], a[2])
			if err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "alias": a[0], "local_path": a[1], "remote_path": a[2], "bytes": n}, nil
		}),
	)

	s.AddTool(
		mcp.NewTool("ssh_download",
			mcp.WithDescription("Download a file from a remote SSH server to a local path via SFTP."),
			mcp.WithString("alias", mcp.Required(), mcp.Description("SSH connection alias or ID")),
			mcp.WithString("remote_path", mcp.Required(), mcp.Description("Path of the file on the remote server")),
			mcp.WithString("local_path", mcp.Required(), mcp.Description("Destination path on the local machine")),
		),
		jsonHandler(func(ctx context.Context, req mcp.CallToolRequest) (any, error) {
			a, err := reqStrings(req, "alias", "remote_path", "local_path")
			if err != nil {
				return nil, err
			}
			n, err := backend.SSHDownload(ctx, a[0], a[1], a[2])
			if err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "alias": a[0], "remote_path": a[1], "local_path": a[2], "bytes": n}, nil
		}),
	)

	s.AddTool(
		mcp.NewTool("sql_query",
			mcp.WithDescription("Execute a SQL query on a ClickHouse, MySQL, or PostgreSQL connection."),
			mcp.WithString("alias", mcp.Required(), mcp.Description("Database connection alias or ID")),
			mcp.WithString("query", mcp.Required(), mcp.Description("SQL query string to execute")),
			mcp.WithNumber("limit", mcp.Description("Optional maximum number of rows to return (default 200)")),
		),
		jsonHandler(func(ctx context.Context, req mcp.CallToolRequest) (any, error) {
			a, err := reqStrings(req, "alias", "query")
			if err != nil {
				return nil, err
			}
			return backend.SQLQuery(ctx, a[0], a[1], req.GetInt("limit", 0))
		}),
	)

	s.AddTool(
		mcp.NewTool("sql_schema",
			mcp.WithDescription("Inspect database metadata: list databases, list tables in a database, or inspect a table's DDL/columns/indexes."),
			mcp.WithString("alias", mcp.Required(), mcp.Description("Database connection alias or ID")),
			mcp.WithString("database", mcp.Description("Optional database name")),
			mcp.WithString("table", mcp.Description("Optional table name")),
		),
		jsonHandler(func(ctx context.Context, req mcp.CallToolRequest) (any, error) {
			alias, err := req.RequireString("alias")
			if err != nil {
				return nil, err
			}
			return backend.SQLSchema(ctx, alias, req.GetString("database", ""), req.GetString("table", ""))
		}),
	)

	s.AddTool(
		mcp.NewTool("redis_exec",
			mcp.WithDescription("Execute a Redis command on a configured Redis connection."),
			mcp.WithString("alias", mcp.Required(), mcp.Description("Redis connection alias or ID")),
			mcp.WithArray("args", mcp.Required(), mcp.Description("Redis command and arguments as a string array, e.g. [\"GET\", \"mykey\"]"), mcp.WithStringItems()),
		),
		jsonHandler(func(ctx context.Context, req mcp.CallToolRequest) (any, error) {
			alias, err := req.RequireString("alias")
			if err != nil {
				return nil, err
			}
			args, err := req.RequireStringSlice("args")
			if err != nil {
				return nil, err
			}
			if len(args) == 0 {
				return nil, errors.New("args must not be empty")
			}
			return backend.RedisExec(ctx, alias, args)
		}),
	)
}
