package connector

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/EiloPike/Tunno/internal/model"
)

var mysqlDialSeq uint64

func (m *Manager) openMySQL(conn model.ConnectionWithSecret, resolver func(string) (*model.ConnectionWithSecret, error)) (*sql.DB, func(), error) {
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd, cfg.DBName = conn.Username, conn.Secret.Password, conn.DatabaseName
	cfg.Addr, cfg.Timeout, cfg.ParseTime, cfg.AllowNativePasswords = targetAddr(conn.Connection), defaultDialTimeout, true, true
	if optBool(conn.Options, "tls", false) {
		cfg.TLSConfig = "true"
		if optBool(conn.Options, "insecure_skip_verify", true) {
			cfg.TLSConfig = "skip-verify"
		}
	}

	var dialerName string
	if conn.BastionID != "" || m.shouldUseProxy(conn) {
		dialerName = fmt.Sprintf("tunno-mysql-%d", atomic.AddUint64(&mysqlDialSeq, 1))
		mysql.RegisterDialContext(dialerName, func(dctx context.Context, addr string) (net.Conn, error) {
			return m.DialViaBastion(dctx, conn, resolver, "tcp", addr)
		})
		cfg.Net = dialerName
	} else {
		cfg.Net = "tcp"
	}

	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		if dialerName != "" {
			mysql.DeregisterDialContext(dialerName)
		}
		return nil, nil, fmt.Errorf("mysql open: %w", err)
	}
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(1)
	return db, func() {
		_ = db.Close()
		if dialerName != "" {
			mysql.DeregisterDialContext(dialerName)
		}
	}, nil
}

func (m *Manager) testMySQL(ctx context.Context, conn model.ConnectionWithSecret, resolver func(string) (*model.ConnectionWithSecret, error)) error {
	db, cleanup, err := m.openMySQL(conn, resolver)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("mysql ping: %w", err)
	}
	return nil
}

func (m *Manager) mysqlQuery(ctx context.Context, conn model.ConnectionWithSecret, query string, maxRows, maxBytes int, resolver func(string) (*model.ConnectionWithSecret, error)) (*model.SQLResult, error) {
	start := time.Now()
	db, cleanup, err := m.openMySQL(conn, resolver)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("mysql query: %w", err)
	}
	defer rows.Close()
	return scanStdSQLRows(rows, maxRows, maxBytes, start, "mysql")
}

func (m *Manager) mysqlSchema(ctx context.Context, conn model.ConnectionWithSecret, database, table string, resolver func(string) (*model.ConnectionWithSecret, error)) (*model.SchemaResult, error) {
	db, cleanup, err := m.openMySQL(conn, resolver)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	res := &model.SchemaResult{}
	if database == "" {
		res.Databases, err = queryStdList(ctx, db, "mysql show databases", "SHOW DATABASES", func(r *sql.Rows) (string, error) {
			var s string
			return s, r.Scan(&s)
		})
		return res, err
	}
	if table == "" {
		res.Tables, err = queryStdList(ctx, db, "mysql list tables",
			"SELECT TABLE_NAME, COALESCE(ENGINE, ''), COALESCE(TABLE_ROWS, 0), COALESCE(TABLE_COMMENT, '') FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME",
			func(r *sql.Rows) (model.TableInfo, error) {
				var t model.TableInfo
				return t, r.Scan(&t.Name, &t.Engine, &t.Rows, &t.Comment)
			}, database)
		return res, err
	}

	var tblName, createStmt string
	if db.QueryRowContext(ctx, fmt.Sprintf("SHOW CREATE TABLE %s.%s", quoteBacktick(database), quoteBacktick(table))).Scan(&tblName, &createStmt) == nil {
		res.CreateTable = createStmt
	}
	res.Columns, err = queryStdList(ctx, db, "mysql list columns",
		"SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COALESCE(COLUMN_DEFAULT, ''), COALESCE(COLUMN_COMMENT, ''), COALESCE(COLUMN_KEY, '') FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION",
		func(r *sql.Rows) (model.ColumnInfo, error) {
			var c model.ColumnInfo
			var isNull, key string
			err := r.Scan(&c.Name, &c.Type, &isNull, &c.Default, &c.Comment, &key)
			c.Nullable, c.PrimaryKey = strings.EqualFold(isNull, "YES"), strings.EqualFold(key, "PRI")
			return c, err
		}, database, table)
	return res, err
}
