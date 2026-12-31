package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/EiloPike/Tunno/internal/model"
)

const (
	clickHouseHTTPSchemaMaxRows  = 10000
	clickHouseHTTPSchemaMaxBytes = 16 * 1024 * 1024
	clickHouseHTTPEOFHint        = "对端可能强制要求 HTTPS，请尝试开启 TLS 加密传输"
)

var clickHouseFormatRe = regexp.MustCompile(`(?i)\bFORMAT\s+[a-zA-Z0-9_]+\s*$`)

func isClickHouseHTTP(conn model.ConnectionWithSecret) bool {
	return strings.EqualFold(optString(conn.Options, "protocol", "native"), "http")
}

func (m *Manager) openClickHouse(
	conn model.ConnectionWithSecret,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) (driver.Conn, error) {
	dbName := conn.DatabaseName
	if dbName == "" {
		dbName = "default"
	}

	opts := &clickhouse.Options{
		Addr:         []string{targetAddr(conn.Connection)},
		Protocol:     clickhouse.Native,
		Auth:         clickhouse.Auth{Database: dbName, Username: conn.Username, Password: conn.Secret.Password},
		DialTimeout:  defaultDialTimeout,
		MaxOpenConns: 2,
		MaxIdleConns: 1,
	}
	if optBool(conn.Options, "tls", false) {
		opts.TLS = buildTLSConfig(conn.Options, conn.Host)
	}
	if conn.BastionID != "" || m.shouldUseProxy(conn) {
		opts.DialContext = func(dctx context.Context, addr string) (net.Conn, error) {
			return m.DialViaBastion(dctx, conn, resolver, "tcp", addr)
		}
	}
	return clickhouse.Open(opts)
}

func (m *Manager) newClickHouseHTTPClient(
	conn model.ConnectionWithSecret,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) (*http.Client, string, error) {
	dbName := conn.DatabaseName
	if dbName == "" {
		dbName = "default"
	}
	useTLS := optBool(conn.Options, "tls", false)
	scheme := "http"
	if useTLS {
		scheme = "https"
	}
	endpoint := (&url.URL{
		Scheme:   scheme,
		Host:     targetAddr(conn.Connection),
		Path:     "/",
		RawQuery: url.Values{"database": {dbName}}.Encode(),
	}).String()

	tr := &http.Transport{
		DialContext: (&net.Dialer{Timeout: defaultDialTimeout, KeepAlive: 30 * time.Second}).DialContext,
	}
	if useTLS {
		tr.TLSClientConfig = buildTLSConfig(conn.Options, conn.Host)
	}
	if conn.BastionID != "" {
		tr.Proxy = nil
		tr.DialContext = func(dctx context.Context, network, addr string) (net.Conn, error) {
			return m.DialViaBastion(dctx, conn, resolver, network, addr)
		}
	} else {
		useProxy, proxyURLStr := m.resolveProxy(conn)
		if !useProxy {
			tr.Proxy = nil
		} else if proxyURLStr != "" {
			if !strings.Contains(proxyURLStr, "://") {
				proxyURLStr = "http://" + proxyURLStr
			}
			parsedProxy, err := url.Parse(proxyURLStr)
			if err != nil || parsedProxy.Scheme == "" || parsedProxy.Host == "" {
				return nil, "", fmt.Errorf("invalid proxy_url %q", proxyURLStr)
			}
			tr.Proxy = http.ProxyURL(parsedProxy)
		} else {
			tr.Proxy = http.ProxyFromEnvironment
		}
	}
	return &http.Client{Transport: tr}, endpoint, nil
}

func (m *Manager) doClickHouseHTTP(
	ctx context.Context,
	conn model.ConnectionWithSecret,
	query string,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) ([]byte, error) {
	client, endpoint, err := m.newClickHouseHTTPClient(conn, resolver)
	if err != nil {
		return nil, err
	}
	defer client.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(query))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	if conn.Username != "" {
		req.Header.Set("X-ClickHouse-User", conn.Username)
	}
	if conn.Secret.Password != "" {
		req.Header.Set("X-ClickHouse-Key", conn.Secret.Password)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		msg := strings.TrimSpace(string(errBody))
		if msg == "" {
			msg = resp.Status
		}
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	return io.ReadAll(resp.Body)
}

func ensureClickHouseJSONFormat(query string) (string, bool) {
	trimmed := strings.TrimRight(strings.TrimSpace(query), "; \t\r\n")
	if trimmed == "" {
		return "", false
	}
	if clickHouseFormatRe.MatchString(trimmed) {
		return trimmed, false
	}
	return trimmed + "\nFORMAT JSON", true
}

func parseClickHouseJSON(body []byte, maxRows, maxBytes int, start time.Time, appendedJSON bool) (*model.SQLResult, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return &model.SQLResult{Columns: []string{}, Rows: [][]any{}, DurationMs: time.Since(start).Milliseconds()}, nil
	}

	var payload struct {
		Meta []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"meta"`
		Data []map[string]any `json:"data"`
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&payload); err == nil && payload.Meta != nil {
		cols := make([]string, len(payload.Meta))
		for i, meta := range payload.Meta {
			cols[i] = meta.Name
		}
		idx := -1
		return collectSQLRows(cols, maxRows, maxBytes, start, "clickhouse", func() bool {
			idx++
			return idx < len(payload.Data)
		}, func() ([]any, error) {
			rec := payload.Data[idx]
			row := make([]any, len(cols))
			for i, col := range cols {
				row[i] = normalizeValue(rec[col])
			}
			return row, nil
		}, func() error { return nil })
	} else if !appendedJSON {
		lines := strings.Split(strings.TrimRight(string(body), "\r\n"), "\n")
		idx := -1
		return collectSQLRows([]string{"result"}, maxRows, maxBytes, start, "clickhouse", func() bool {
			idx++
			return idx < len(lines)
		}, func() ([]any, error) {
			return []any{lines[idx]}, nil
		}, func() error { return nil })
	} else {
		return nil, fmt.Errorf("clickhouse json decode: %w", err)
	}
}

func isEOFError(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || strings.Contains(err.Error(), "EOF")
}

func (m *Manager) testClickHouse(
	ctx context.Context, conn model.ConnectionWithSecret,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) error {
	if isClickHouseHTTP(conn) {
		if _, err := m.doClickHouseHTTP(ctx, conn, "SELECT 1", resolver); err != nil {
			if !optBool(conn.Options, "tls", false) && isEOFError(err) {
				return fmt.Errorf("clickhouse ping: %w（%s）", err, clickHouseHTTPEOFHint)
			}
			return fmt.Errorf("clickhouse ping: %w", err)
		}
		return nil
	}

	chConn, err := m.openClickHouse(conn, resolver)
	if err != nil {
		return fmt.Errorf("clickhouse open: %w", err)
	}
	defer chConn.Close()
	if err := chConn.Ping(ctx); err != nil {
		return fmt.Errorf("clickhouse ping: %w", err)
	}
	return nil
}

func (m *Manager) clickhouseQuery(
	ctx context.Context, conn model.ConnectionWithSecret, query string, maxRows, maxBytes int,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) (*model.SQLResult, error) {
	start := time.Now()
	if isClickHouseHTTP(conn) {
		formatted, appended := ensureClickHouseJSONFormat(query)
		body, err := m.doClickHouseHTTP(ctx, conn, formatted, resolver)
		if err != nil {
			return nil, fmt.Errorf("clickhouse query: %w", err)
		}
		return parseClickHouseJSON(body, maxRows, maxBytes, start, appended)
	}

	chConn, err := m.openClickHouse(conn, resolver)
	if err != nil {
		return nil, fmt.Errorf("clickhouse open: %w", err)
	}
	defer chConn.Close()

	rows, err := chConn.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("clickhouse query: %w", err)
	}
	defer rows.Close()

	cols, colTypes := rows.Columns(), rows.ColumnTypes()
	return collectSQLRows(cols, maxRows, maxBytes, start, "clickhouse", rows.Next, func() ([]any, error) {
		dest := make([]any, len(cols))
		for i := range cols {
			if i < len(colTypes) && colTypes[i].ScanType() != nil {
				dest[i] = reflect.New(colTypes[i].ScanType()).Interface()
			} else {
				var v any
				dest[i] = &v
			}
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		for i, d := range dest {
			dest[i] = unwrapClickHouseValue(d)
		}
		return dest, nil
	}, rows.Err)
}

func unwrapClickHouseValue(ptr any) any {
	if ptr == nil {
		return nil
	}
	rv := reflect.ValueOf(ptr)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}
	return normalizeValue(rv.Interface())
}

func (m *Manager) clickhouseSchema(
	ctx context.Context, conn model.ConnectionWithSecret, database, table string,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) (*model.SchemaResult, error) {
	if isClickHouseHTTP(conn) {
		return m.clickhouseHTTPSchema(ctx, conn, database, table, resolver)
	}

	chConn, err := m.openClickHouse(conn, resolver)
	if err != nil {
		return nil, fmt.Errorf("clickhouse open: %w", err)
	}
	defer chConn.Close()

	res := &model.SchemaResult{}
	if database == "" {
		rows, err := chConn.Query(ctx, "SELECT name FROM system.databases ORDER BY name")
		if err != nil {
			return nil, fmt.Errorf("clickhouse list databases: %w", err)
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

	if table == "" {
		rows, err := chConn.Query(ctx,
			"SELECT name, engine, ifNull(toInt64(total_rows), toInt64(0)), comment FROM system.tables WHERE database = ? ORDER BY name", database)
		if err != nil {
			return nil, fmt.Errorf("clickhouse list tables: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var t model.TableInfo
			if err := rows.Scan(&t.Name, &t.Engine, &t.Rows, &t.Comment); err != nil {
				return nil, err
			}
			res.Tables = append(res.Tables, t)
		}
		return res, rows.Err()
	}

	var createStmt string
	if err := chConn.QueryRow(ctx, fmt.Sprintf("SHOW CREATE TABLE %s.%s", quoteBacktick(database), quoteBacktick(table))).Scan(&createStmt); err == nil {
		res.CreateTable = createStmt
	}
	rows, err := chConn.Query(ctx,
		"SELECT name, type, default_expression, comment FROM system.columns WHERE database = ? AND table = ? ORDER BY position", database, table)
	if err != nil {
		return nil, fmt.Errorf("clickhouse list columns: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c model.ColumnInfo
		if err := rows.Scan(&c.Name, &c.Type, &c.Default, &c.Comment); err != nil {
			return nil, err
		}
		c.Nullable = strings.HasPrefix(c.Type, "Nullable(")
		res.Columns = append(res.Columns, c)
	}
	return res, rows.Err()
}

func (m *Manager) clickhouseHTTPSchema(
	ctx context.Context, conn model.ConnectionWithSecret, database, table string,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) (*model.SchemaResult, error) {
	res := &model.SchemaResult{}
	if database == "" {
		qr, err := m.clickhouseQuery(ctx, conn, "SELECT name FROM system.databases ORDER BY name", clickHouseHTTPSchemaMaxRows, clickHouseHTTPSchemaMaxBytes, resolver)
		if err != nil {
			return nil, fmt.Errorf("clickhouse list databases: %w", err)
		}
		for _, row := range qr.Rows {
			if len(row) > 0 {
				res.Databases = append(res.Databases, chValueString(row[0]))
			}
		}
		return res, nil
	}

	if table == "" {
		q := fmt.Sprintf(
			"SELECT name, engine, ifNull(toInt64(total_rows), toInt64(0)), comment FROM system.tables WHERE database = %s ORDER BY name",
			quoteClickHouseString(database),
		)
		qr, err := m.clickhouseQuery(ctx, conn, q, clickHouseHTTPSchemaMaxRows, clickHouseHTTPSchemaMaxBytes, resolver)
		if err != nil {
			return nil, fmt.Errorf("clickhouse list tables: %w", err)
		}
		for _, row := range qr.Rows {
			if len(row) >= 4 {
				res.Tables = append(res.Tables, model.TableInfo{
					Name:    chValueString(row[0]),
					Engine:  chValueString(row[1]),
					Rows:    chValueInt64(row[2]),
					Comment: chValueString(row[3]),
				})
			}
		}
		return res, nil
	}

	if qr, err := m.clickhouseQuery(ctx, conn, fmt.Sprintf("SHOW CREATE TABLE %s.%s", quoteBacktick(database), quoteBacktick(table)), 1, clickHouseHTTPSchemaMaxBytes, resolver); err == nil && len(qr.Rows) > 0 && len(qr.Rows[0]) > 0 {
		res.CreateTable = chValueString(qr.Rows[0][0])
	}
	q := fmt.Sprintf(
		"SELECT name, type, default_expression, comment FROM system.columns WHERE database = %s AND table = %s ORDER BY position",
		quoteClickHouseString(database), quoteClickHouseString(table),
	)
	qr, err := m.clickhouseQuery(ctx, conn, q, clickHouseHTTPSchemaMaxRows, clickHouseHTTPSchemaMaxBytes, resolver)
	if err != nil {
		return nil, fmt.Errorf("clickhouse list columns: %w", err)
	}
	for _, row := range qr.Rows {
		if len(row) >= 4 {
			colType := chValueString(row[1])
			res.Columns = append(res.Columns, model.ColumnInfo{
				Name:     chValueString(row[0]),
				Type:     colType,
				Nullable: strings.HasPrefix(colType, "Nullable("),
				Default:  chValueString(row[2]),
				Comment:  chValueString(row[3]),
			})
		}
	}
	return res, nil
}

func chValueString(v any) string {
	if v == nil {
		return ""
	}
	switch s := v.(type) {
	case string:
		return s
	case json.Number:
		return s.String()
	default:
		return fmt.Sprintf("%v", v)
	}
}

func chValueInt64(v any) int64 {
	if v == nil {
		return 0
	}
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i
		}
		if f, err := n.Float64(); err == nil {
			return int64(f)
		}
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
			return i
		}
	}
	return 0
}

func quoteClickHouseString(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `'`, `\'`)
	return "'" + escaped + "'"
}

func quoteBacktick(ident string) string {
	return "`" + strings.ReplaceAll(ident, "`", "``") + "`"
}
