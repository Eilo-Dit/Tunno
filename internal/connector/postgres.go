package connector

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/EiloPike/Tunno/internal/model"
)

func (m *Manager) openPostgres(
	ctx context.Context, conn model.ConnectionWithSecret,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) (*pgx.Conn, error) {
	cfg, err := pgx.ParseConfig("")
	if err != nil {
		return nil, fmt.Errorf("postgres parse default config: %w", err)
	}
	cfg.Host, cfg.Port, cfg.User, cfg.Password = conn.Host, uint16(defaultPort(conn.Connection)), conn.Username, conn.Secret.Password
	cfg.Database, cfg.ConnectTimeout = conn.DatabaseName, defaultDialTimeout
	if cfg.Database == "" {
		cfg.Database = "postgres"
	}

	sslMode := strings.ToLower(optString(conn.Options, "sslmode", ""))
	if sslMode == "disable" {
		cfg.TLSConfig = nil
	} else if optBool(conn.Options, "tls", false) || sslMode == "require" || sslMode == "verify-ca" || sslMode == "verify-full" {
		tlsCfg := buildTLSConfig(conn.Options, conn.Host)
		if sslMode == "verify-full" {
			tlsCfg.InsecureSkipVerify = false
		}
		cfg.TLSConfig = tlsCfg
	}
	if conn.BastionID != "" || m.shouldUseProxy(conn) {
		cfg.DialFunc = func(dctx context.Context, network, addr string) (net.Conn, error) {
			return m.DialViaBastion(dctx, conn, resolver, network, addr)
		}
	}

	pgConn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("postgres connect: %w", err)
	}
	return pgConn, nil
}

func (m *Manager) testPostgres(
	ctx context.Context, conn model.ConnectionWithSecret,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) error {
	pgConn, err := m.openPostgres(ctx, conn, resolver)
	if err != nil {
		return err
	}
	defer pgConn.Close(ctx)
	if err := pgConn.Ping(ctx); err != nil {
		return fmt.Errorf("postgres ping: %w", err)
	}
	return nil
}

func (m *Manager) postgresQuery(
	ctx context.Context, conn model.ConnectionWithSecret, query string, maxRows, maxBytes int,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) (*model.SQLResult, error) {
	start := time.Now()
	pgConn, err := m.openPostgres(ctx, conn, resolver)
	if err != nil {
		return nil, err
	}
	defer pgConn.Close(ctx)

	rows, err := pgConn.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("postgres query: %w", err)
	}
	defer rows.Close()

	descs := rows.FieldDescriptions()
	cols := make([]string, len(descs))
	for i, fd := range descs {
		cols[i] = string(fd.Name)
	}
	return collectSQLRows(cols, maxRows, maxBytes, start, "postgres", rows.Next, func() ([]any, error) {
		vals, err := rows.Values()
		if err != nil {
			return nil, err
		}
		for i, v := range vals {
			vals[i] = normalizeValue(v)
		}
		return vals, nil
	}, rows.Err)
}

func (m *Manager) postgresSchema(
	ctx context.Context, conn model.ConnectionWithSecret, database, table string,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) (*model.SchemaResult, error) {
	pgConn, err := m.openPostgres(ctx, conn, resolver)
	if err != nil {
		return nil, err
	}
	defer pgConn.Close(ctx)

	res := &model.SchemaResult{}
	if database == "" {
		rows, err := pgConn.Query(ctx, "SELECT datname FROM pg_database WHERE datistemplate = false ORDER BY datname")
		if err != nil {
			return nil, fmt.Errorf("postgres list databases: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return nil, err
			}
			res.Databases = append(res.Databases, name)
		}
		return res, rows.Err()
	}

	schemaName := database
	if schemaName == conn.DatabaseName {
		schemaName = optString(conn.Options, "schema", "public")
	}
	if table == "" {
		rows, err := pgConn.Query(ctx,
			"SELECT table_name, table_type FROM information_schema.tables WHERE table_schema = $1 ORDER BY table_name", schemaName)
		if err != nil {
			return nil, fmt.Errorf("postgres list tables: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var t model.TableInfo
			if err := rows.Scan(&t.Name, &t.Engine); err != nil {
				return nil, err
			}
			res.Tables = append(res.Tables, t)
		}
		return res, rows.Err()
	}

	pkSet := make(map[string]bool)
	if pkRows, err := pgConn.Query(ctx,
		"SELECT a.attname FROM pg_index i "+
			"JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey) "+
			"JOIN pg_class c ON c.oid = i.indrelid JOIN pg_namespace n ON n.oid = c.relnamespace "+
			"WHERE i.indisprimary AND n.nspname = $1 AND c.relname = $2", schemaName, table); err == nil {
		for pkRows.Next() {
			var pkCol string
			if pkRows.Scan(&pkCol) == nil {
				pkSet[pkCol] = true
			}
		}
		pkRows.Close()
	}

	colRows, err := pgConn.Query(ctx,
		"SELECT column_name, data_type, is_nullable, COALESCE(column_default, '') "+
			"FROM information_schema.columns WHERE table_schema = $1 AND table_name = $2 ORDER BY ordinal_position", schemaName, table)
	if err != nil {
		return nil, fmt.Errorf("postgres list columns: %w", err)
	}
	for colRows.Next() {
		var c model.ColumnInfo
		var isNullable string
		if err := colRows.Scan(&c.Name, &c.Type, &isNullable, &c.Default); err != nil {
			colRows.Close()
			return nil, err
		}
		c.Nullable, c.PrimaryKey = strings.EqualFold(isNullable, "YES"), pkSet[c.Name]
		res.Columns = append(res.Columns, c)
	}
	colErr := colRows.Err()
	colRows.Close()
	if colErr != nil {
		return nil, colErr
	}

	idxRows, err := pgConn.Query(ctx,
		"SELECT indexname, indexdef FROM pg_indexes WHERE schemaname = $1 AND tablename = $2 ORDER BY indexname", schemaName, table)
	if err != nil {
		return nil, fmt.Errorf("postgres list indexes: %w", err)
	}
	defer idxRows.Close()
	for idxRows.Next() {
		var idx model.IndexInfo
		if err := idxRows.Scan(&idx.Name, &idx.Definition); err != nil {
			return nil, err
		}
		res.Indexes = append(res.Indexes, idx)
	}
	return res, idxRows.Err()
}
