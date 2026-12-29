package connector

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Eilo-Dit/Tunno/internal/model"
)

const (
	maxBastionHops     = 5
	defaultDialTimeout = 15 * time.Second
	keepAliveInterval  = 30 * time.Second
	keepAliveTimeout   = 10 * time.Second
	sqlTruncatedHint   = "结果已截断，请添加 LIMIT 或缩小查询条件"
)

type Resolver func(id string) (*model.ConnectionWithSecret, error)

var (
	_                model.ConnectorManager = (*Manager)(nil)
	timeZero         time.Time
	errManagerClosed = errors.New("connector manager is closed")
)

type sshPoolEntry struct {
	client *ssh.Client
	cancel context.CancelFunc
}

type inflightDial struct {
	done   chan struct{}
	client *ssh.Client
	err    error
}

type Manager struct {
	mu             sync.Mutex
	sshPool        map[string]*sshPoolEntry
	inflight       map[string]*inflightDial
	defaultProxyFn func() (bool, string)
	ctx            context.Context
	cancel         context.CancelFunc
	closed         bool
}

func NewManager() *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		sshPool: make(map[string]*sshPoolEntry), inflight: make(map[string]*inflightDial),
		ctx: ctx, cancel: cancel,
	}
}

func (m *Manager) ActiveTunnels() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sshPool)
}

func (m *Manager) InvalidateConnection(connID string) {
	if connID == "" {
		return
	}
	m.mu.Lock()
	entry, ok := m.sshPool[connID]
	delete(m.sshPool, connID)
	m.mu.Unlock()
	if ok && entry != nil {
		entry.cancel()
		_ = entry.client.Close()
	}
}

func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	m.cancel()
	entries := make([]*sshPoolEntry, 0, len(m.sshPool))
	for id, e := range m.sshPool {
		entries = append(entries, e)
		delete(m.sshPool, id)
	}
	m.mu.Unlock()

	var firstErr error
	for _, e := range entries {
		e.cancel()
		if err := e.client.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (m *Manager) DialViaBastion(
	ctx context.Context, conn model.ConnectionWithSecret,
	resolver func(id string) (*model.ConnectionWithSecret, error), network, addr string,
) (net.Conn, error) {
	visited := make(map[string]bool)
	if conn.ID != "" {
		visited[conn.ID] = true
	}
	return m.dialViaBastion(ctx, conn, resolver, network, addr, visited, 0)
}

func (m *Manager) dialViaBastion(
	ctx context.Context, conn model.ConnectionWithSecret,
	resolver func(id string) (*model.ConnectionWithSecret, error),
	network, addr string, visited map[string]bool, depth int,
) (net.Conn, error) {
	if conn.BastionID == "" {
		return m.dialDirectOrProxy(ctx, conn, network, addr)
	}
	if depth >= maxBastionHops {
		return nil, fmt.Errorf("bastion chain exceeds maximum depth of %d hops", maxBastionHops)
	}
	if visited[conn.BastionID] {
		return nil, fmt.Errorf("bastion cycle detected at connection %q", conn.BastionID)
	}
	if resolver == nil {
		return nil, fmt.Errorf("bastion %q configured but no connection resolver provided", conn.BastionID)
	}

	bastionConn, err := resolver(conn.BastionID)
	if err != nil {
		return nil, fmt.Errorf("resolve bastion %q: %w", conn.BastionID, err)
	}
	if bastionConn == nil {
		return nil, fmt.Errorf("bastion %q not found", conn.BastionID)
	}
	if bastionConn.Type != model.ConnSSH {
		return nil, fmt.Errorf("bastion %q must be of type ssh, got %q", bastionConn.ID, bastionConn.Type)
	}

	nextVisited := make(map[string]bool, len(visited)+1)
	for k, v := range visited {
		nextVisited[k] = v
	}
	nextVisited[conn.BastionID] = true

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		client, ephemeral, err := m.getOrDialSSH(ctx, *bastionConn, resolver, nextVisited, depth+1)
		if err != nil {
			if attempt == 0 {
				return nil, fmt.Errorf("connect to bastion %q: %w", bastionConn.Alias, err)
			}
			break
		}
		if netConn, err := client.DialContext(ctx, network, addr); err == nil {
			return &tunneledConn{Conn: netConn, client: ephemeralClient(client, ephemeral)}, nil
		} else {
			lastErr = err
		}
		if ephemeral {
			_ = client.Close()
			break
		}
		m.evictIfSame(bastionConn.ID, client)
	}
	return nil, fmt.Errorf("dial %s via bastion %q: %w", addr, bastionConn.Alias, lastErr)
}

func ephemeralClient(c *ssh.Client, ephemeral bool) *ssh.Client {
	if ephemeral {
		return c
	}
	return nil
}

type tunneledConn struct {
	net.Conn
	client *ssh.Client
	once   sync.Once
}

func (c *tunneledConn) SetDeadline(time.Time) error      { return nil }
func (c *tunneledConn) SetReadDeadline(time.Time) error  { return nil }
func (c *tunneledConn) SetWriteDeadline(time.Time) error { return nil }

func (c *tunneledConn) Close() error {
	var err error
	c.once.Do(func() {
		err = c.Conn.Close()
		if c.client != nil {
			_ = c.client.Close()
		}
	})
	return err
}

func (m *Manager) evictIfSame(connID string, client *ssh.Client) {
	if connID == "" {
		return
	}
	m.mu.Lock()
	entry, ok := m.sshPool[connID]
	if ok && entry.client == client {
		delete(m.sshPool, connID)
		m.mu.Unlock()
		entry.cancel()
		_ = entry.client.Close()
		return
	}
	m.mu.Unlock()
}

func (m *Manager) startKeepAlive(connID string, client *ssh.Client, ctx context.Context) {
	waitCh := make(chan error, 1)
	go func() { waitCh <- client.Wait() }()
	ticker := time.NewTicker(keepAliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-waitCh:
			m.evictIfSame(connID, client)
			return
		case <-ticker.C:
			errCh := make(chan error, 1)
			go func() {
				_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
				errCh <- err
			}()
			select {
			case <-ctx.Done():
				return
			case err := <-errCh:
				if err != nil {
					m.evictIfSame(connID, client)
					return
				}
			case <-time.After(keepAliveTimeout):
				m.evictIfSame(connID, client)
				return
			}
		}
	}
}

func (m *Manager) TestConnection(ctx context.Context, conn model.ConnectionWithSecret, resolver func(string) (*model.ConnectionWithSecret, error)) (int64, error) {
	start := time.Now()
	var err error
	switch conn.Type {
	case model.ConnSSH:
		err = m.testSSH(ctx, conn, resolver)
	case model.ConnFTP:
		err = m.testFTP(ctx, conn, resolver)
	case model.ConnClickHouse:
		err = m.testClickHouse(ctx, conn, resolver)
	case model.ConnMySQL:
		err = m.testMySQL(ctx, conn, resolver)
	case model.ConnPostgres:
		err = m.testPostgres(ctx, conn, resolver)
	case model.ConnSQLite:
		err = m.testSQLite(ctx, conn)
	case model.ConnRedis:
		err = m.testRedis(ctx, conn, resolver)
	default:
		err = fmt.Errorf("unsupported connection type: %q", conn.Type)
	}
	return time.Since(start).Milliseconds(), err
}

func (m *Manager) OpenFileOperator(ctx context.Context, conn model.ConnectionWithSecret, resolver func(string) (*model.ConnectionWithSecret, error)) (model.FileOperator, error) {
	switch conn.Type {
	case model.ConnSSH:
		return m.openSFTPOperator(ctx, conn, resolver)
	case model.ConnFTP:
		return m.openFTPOperator(ctx, conn, resolver)
	default:
		return nil, fmt.Errorf("file operations are not supported for connection type %q", conn.Type)
	}
}

func (m *Manager) SQLQuery(ctx context.Context, conn model.ConnectionWithSecret, query string, maxRows, maxBytes int, resolver func(string) (*model.ConnectionWithSecret, error)) (*model.SQLResult, error) {
	if maxRows <= 0 {
		maxRows = model.DefaultGuardSettings().SQLMaxRows
	}
	if maxBytes <= 0 {
		maxBytes = model.DefaultGuardSettings().SQLMaxOutputBytes
	}
	switch conn.Type {
	case model.ConnClickHouse:
		return m.clickhouseQuery(ctx, conn, query, maxRows, maxBytes, resolver)
	case model.ConnMySQL:
		return m.mysqlQuery(ctx, conn, query, maxRows, maxBytes, resolver)
	case model.ConnPostgres:
		return m.postgresQuery(ctx, conn, query, maxRows, maxBytes, resolver)
	case model.ConnSQLite:
		return m.querySQLite(ctx, conn, query, maxRows, maxBytes)
	default:
		return nil, fmt.Errorf("SQL queries are not supported for connection type %q", conn.Type)
	}
}

func (m *Manager) SQLSchema(ctx context.Context, conn model.ConnectionWithSecret, database, table string, resolver func(string) (*model.ConnectionWithSecret, error)) (*model.SchemaResult, error) {
	switch conn.Type {
	case model.ConnClickHouse:
		return m.clickhouseSchema(ctx, conn, database, table, resolver)
	case model.ConnMySQL:
		return m.mysqlSchema(ctx, conn, database, table, resolver)
	case model.ConnPostgres:
		return m.postgresSchema(ctx, conn, database, table, resolver)
	case model.ConnSQLite:
		return m.schemaSQLite(ctx, conn, database, table)
	default:
		return nil, fmt.Errorf("SQL schema inspection is not supported for connection type %q", conn.Type)
	}
}

// --- Shared SQL, File, Option & Formatting Helpers ---

func collectSQLRows(
	cols []string, maxRows, maxBytes int, start time.Time, driverName string,
	next func() bool, readRow func() ([]any, error), rowsErr func() error,
) (*model.SQLResult, error) {
	if cols == nil {
		cols = []string{}
	}
	res := &model.SQLResult{Columns: cols, Rows: make([][]any, 0)}
	if len(cols) > 0 {
		totalBytes := 0
		for next() {
			if len(res.Rows) >= maxRows {
				res.Truncated, res.Hint = true, sqlTruncatedHint
				break
			}
			row, err := readRow()
			if err != nil {
				return nil, fmt.Errorf("%s scan: %w", driverName, err)
			}
			rowBytes := estimateRowBytes(row)
			if len(res.Rows) > 0 && totalBytes+rowBytes > maxBytes {
				res.Truncated, res.Hint = true, sqlTruncatedHint
				break
			}
			totalBytes += rowBytes
			res.Rows = append(res.Rows, row)
		}
	}
	if err := rowsErr(); err != nil {
		return nil, fmt.Errorf("%s rows: %w", driverName, err)
	}
	res.RowCount, res.DurationMs = len(res.Rows), time.Since(start).Milliseconds()
	return res, nil
}

func scanStdSQLRows(rows *sql.Rows, maxRows, maxBytes int, start time.Time, driverName string) (*model.SQLResult, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("%s columns: %w", driverName, err)
	}
	return collectSQLRows(cols, maxRows, maxBytes, start, driverName, rows.Next, func() ([]any, error) {
		raw, dest := make([]any, len(cols)), make([]any, len(cols))
		for i := range raw {
			dest[i] = &raw[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		for i, v := range raw {
			raw[i] = normalizeValue(v)
		}
		return raw, nil
	}, rows.Err)
}

func queryStdList[T any](ctx context.Context, db *sql.DB, label, query string, scan func(*sql.Rows) (T, error), args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func sortFileEntries(entries []model.FileEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
}

func readAllLimited(ctx context.Context, r io.Reader, maxBytes int64, opPrefix, remotePath string) ([]byte, error) {
	var src io.Reader = &ctxReader{ctx: ctx, r: r}
	if maxBytes > 0 {
		src = io.LimitReader(src, maxBytes+1)
	}
	data, err := io.ReadAll(src)
	if err != nil {
		return nil, fmt.Errorf("%s read %q: %w", opPrefix, remotePath, err)
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file %q exceeds maximum allowed size (%d bytes)", remotePath, maxBytes)
	}
	return data, nil
}

func ctxWrap(ctx context.Context, errFmt string, fn func() error, args ...any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := fn(); err != nil {
		return fmt.Errorf(errFmt, append(args, err)...)
	}
	return nil
}

var defaultPorts = map[model.ConnectionType]int{
	model.ConnSSH: 22, model.ConnMySQL: 3306, model.ConnPostgres: 5432, model.ConnRedis: 6379,
}

func defaultPort(conn model.Connection) int {
	if conn.Port > 0 {
		return conn.Port
	}
	if p, ok := defaultPorts[conn.Type]; ok {
		return p
	}
	switch conn.Type {
	case model.ConnFTP:
		if optBool(conn.Options, "tls", false) && strings.EqualFold(optString(conn.Options, "tls_mode", "explicit"), "implicit") {
			return 990
		}
		return 21
	case model.ConnClickHouse:
		if strings.EqualFold(optString(conn.Options, "protocol", "native"), "http") {
			return 8123
		}
		return 9000
	}
	return 0
}

func targetAddr(conn model.Connection) string {
	return net.JoinHostPort(conn.Host, strconv.Itoa(defaultPort(conn)))
}

func optString(opts map[string]any, key, def string) string {
	v, ok := opts[key]
	if !ok || v == nil {
		return def
	}
	switch s := v.(type) {
	case string:
		if s != "" {
			return s
		}
		return def
	case fmt.Stringer:
		return s.String()
	default:
		return fmt.Sprintf("%v", v)
	}
}

func optBool(opts map[string]any, key string, def bool) bool {
	v, ok := opts[key]
	if !ok || v == nil {
		return def
	}
	switch b := v.(type) {
	case bool:
		return b
	case string:
		if parsed, err := strconv.ParseBool(b); err == nil {
			return parsed
		}
	case float64:
		return b != 0
	case int:
		return b != 0
	}
	return def
}

func optInt(opts map[string]any, key string, def int) int {
	v, ok := opts[key]
	if !ok || v == nil {
		return def
	}
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
	case string:
		if i, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return i
		}
	}
	return def
}

func buildTLSConfig(opts map[string]any, serverName string) *tls.Config {
	return &tls.Config{ServerName: serverName, InsecureSkipVerify: optBool(opts, "insecure_skip_verify", true)} //nolint:gosec
}

func normalizeValue(v any) any {
	switch val := v.(type) {
	case []byte:
		return string(val)
	case time.Time:
		return val.Format(time.RFC3339Nano)
	default:
		return val
	}
}

func estimateRowBytes(row []any) int {
	if b, err := json.Marshal(row); err == nil {
		return len(b) + 2
	}
	return len(row) * 16
}
