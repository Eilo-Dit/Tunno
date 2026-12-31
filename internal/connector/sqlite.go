package connector

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/EiloPike/Tunno/internal/model"
)

func resolveSQLitePath(conn model.Connection) (string, error) {
	raw := strings.TrimSpace(conn.DatabaseName)
	if raw == "" {
		if host := strings.TrimSpace(conn.Host); host != "" && !strings.EqualFold(host, "local") && !strings.EqualFold(host, "localhost") {
			raw = host
		}
	}
	if raw == "" {
		return "", errors.New("sqlite database file path is required")
	}
	if raw == ":memory:" {
		return raw, nil
	}
	if raw == "~" || strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		if raw == "~" {
			raw = home
		} else {
			raw = filepath.Join(home, raw[2:])
		}
	}
	return filepath.Clean(raw), nil
}

func sqliteDSN(dbPath string, readOnly bool) string {
	if dbPath == ":memory:" {
		return ":memory:"
	}
	q := url.Values{"_pragma": {"busy_timeout(5000)"}}
	if readOnly {
		q.Set("mode", "ro")
		q.Add("_pragma", "query_only(1)")
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(dbPath), RawQuery: q.Encode()}).String()
}

func (m *Manager) openSQLite(conn model.ConnectionWithSecret) (*sql.DB, error) {
	dbPath, err := resolveSQLitePath(conn.Connection)
	if err != nil {
		return nil, err
	}
	readOnly := conn.AccessMode == model.AccessReadOnly
	if dbPath != ":memory:" && readOnly {
		info, err := os.Stat(dbPath)
		if err != nil {
			return nil, fmt.Errorf("sqlite file not accessible: %w", err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("sqlite path %q is a directory", dbPath)
		}
	}
	db, err := sql.Open("sqlite", sqliteDSN(dbPath, readOnly))
	if err != nil {
		return nil, fmt.Errorf("sqlite open: %w", err)
	}
	db.SetMaxOpenConns(1)
	if dbPath == ":memory:" && readOnly {
		if _, err := db.Exec("PRAGMA query_only = ON"); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite set query_only: %w", err)
		}
	}
	return db, nil
}

func (m *Manager) testSQLite(ctx context.Context, conn model.ConnectionWithSecret) error {
	db, err := m.openSQLite(conn)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("sqlite ping: %w", err)
	}
	var one int
	if err := db.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
		return fmt.Errorf("sqlite test query: %w", err)
	}
	return nil
}

func (m *Manager) querySQLite(ctx context.Context, conn model.ConnectionWithSecret, query string, maxRows, maxBytes int) (*model.SQLResult, error) {
	start := time.Now()
	db, err := m.openSQLite(conn)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("sqlite query: %w", err)
	}
	defer rows.Close()
	return scanStdSQLRows(rows, maxRows, maxBytes, start, "sqlite")
}

func quoteDoubleIdent(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func (m *Manager) schemaSQLite(ctx context.Context, conn model.ConnectionWithSecret, database, table string) (*model.SchemaResult, error) {
	db, err := m.openSQLite(conn)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	res := &model.SchemaResult{}
	if table == "" {
		res.Databases = []string{"main"}
		res.Tables, err = queryStdList(ctx, db, "sqlite list tables",
			"SELECT name, type FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%' ORDER BY name",
			func(r *sql.Rows) (model.TableInfo, error) {
				var t model.TableInfo
				return t, r.Scan(&t.Name, &t.Engine)
			})
		return res, err
	}

	var createStmt sql.NullString
	_ = db.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE type IN ('table','view') AND name = ?", table).Scan(&createStmt)
	res.CreateTable = createStmt.String

	res.Columns, err = queryStdList(ctx, db, "sqlite table_info", fmt.Sprintf("PRAGMA table_info(%s)", quoteDoubleIdent(table)),
		func(r *sql.Rows) (model.ColumnInfo, error) {
			var cid, notNull, pk int
			var name, colType string
			var dflt sql.NullString
			err := r.Scan(&cid, &name, &colType, &notNull, &dflt, &pk)
			return model.ColumnInfo{Name: name, Type: colType, Nullable: notNull == 0, PrimaryKey: pk > 0, Default: dflt.String}, err
		})
	if err != nil {
		return nil, err
	}

	type rawIdx struct {
		name, origin string
		unique       int
	}
	rawIdxs, err := queryStdList(ctx, db, "sqlite index_list", fmt.Sprintf("PRAGMA index_list(%s)", quoteDoubleIdent(table)),
		func(r *sql.Rows) (rawIdx, error) {
			var seq, partial int
			var idx rawIdx
			return idx, r.Scan(&seq, &idx.name, &idx.unique, &idx.origin, &partial)
		})
	if err != nil {
		return nil, err
	}
	for _, idx := range rawIdxs {
		var idxSQL sql.NullString
		_ = db.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE type = 'index' AND name = ?", idx.name).Scan(&idxSQL)
		def := idxSQL.String
		if def == "" {
			prefix := "INDEX"
			if idx.unique != 0 {
				prefix = "UNIQUE"
			}
			def = fmt.Sprintf("%s (%s)", prefix, idx.origin)
		}
		res.Indexes = append(res.Indexes, model.IndexInfo{Name: idx.name, Definition: def})
	}
	return res, nil
}
