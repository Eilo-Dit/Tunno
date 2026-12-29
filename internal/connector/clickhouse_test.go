package connector

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/Eilo-Dit/Tunno/internal/model"
)

func chHTTPConn(rawURL, db, user, pass string, tlsEnabled bool) model.ConnectionWithSecret {
	u, err := url.Parse(rawURL)
	if err != nil {
		panic(err)
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		panic(err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		panic(err)
	}
	return model.ConnectionWithSecret{
		Connection: model.Connection{
			ID:           "ch-http-test",
			Alias:        "bytehouse-test",
			Type:         model.ConnClickHouse,
			Host:         host,
			Port:         port,
			Username:     user,
			DatabaseName: db,
			Options: map[string]any{
				"protocol":   "http",
				"tls":        tlsEnabled,
				"proxy_mode": "direct",
			},
		},
		Secret: model.ConnectionSecret{Password: pass},
	}
}

func TestEnsureClickHouseJSONFormat(t *testing.T) {
	cases := []struct {
		name         string
		in           string
		wantQuery    string
		wantAppended bool
	}{
		{"plain select", "SELECT 1", "SELECT 1\nFORMAT JSON", true},
		{"trailing semicolon", "SELECT * FROM events;  ", "SELECT * FROM events\nFORMAT JSON", true},
		{"column named format", "SELECT format FROM logs", "SELECT format FROM logs\nFORMAT JSON", true},
		{"explicit JSON", "SELECT 1 FORMAT JSON", "SELECT 1 FORMAT JSON", false},
		{"explicit lowercase TabSeparated with semicolon", "SELECT 1 format TabSeparated;", "SELECT 1 format TabSeparated", false},
		{"explicit JSONEachRow multiline", "SELECT *\nFROM t\nFORMAT JSONEachRow", "SELECT *\nFROM t\nFORMAT JSONEachRow", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, appended := ensureClickHouseJSONFormat(tc.in)
			if got != tc.wantQuery || appended != tc.wantAppended {
				t.Fatalf("ensureClickHouseJSONFormat(%q) = (%q, %v), want (%q, %v)", tc.in, got, appended, tc.wantQuery, tc.wantAppended)
			}
		})
	}
}

func TestClickHouseHTTPAuthHeadersPingQueryAndSchema(t *testing.T) {
	const (
		wantUser = "2100001234::bytehouse_ro"
		wantPass = "p@ss:with:colons"
		wantDB   = "analytics_db"
	)

	var seenQueries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if r.URL.User != nil {
			t.Errorf("unexpected URL userinfo: %v", r.URL.User)
		}
		if got := r.URL.Query().Get("database"); got != wantDB {
			t.Errorf("database query param = %q, want %q", got, wantDB)
		}
		if got := r.Header.Get("X-ClickHouse-User"); got != wantUser {
			t.Errorf("X-ClickHouse-User = %q, want %q", got, wantUser)
		}
		if got := r.Header.Get("X-ClickHouse-Key"); got != wantPass {
			t.Errorf("X-ClickHouse-Key = %q, want %q", got, wantPass)
		}
		bodyBytes, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		q := strings.TrimSpace(string(bodyBytes))
		seenQueries = append(seenQueries, q)

		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		switch {
		case q == "SELECT 1":
			w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
			_, _ = io.WriteString(w, "1\n")
		case strings.HasPrefix(q, "SELECT id, name FROM users"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"meta": []map[string]string{
					{"name": "id", "type": "UInt64"},
					{"name": "name", "type": "Nullable(String)"},
				},
				"data": []map[string]any{
					{"id": "101", "name": "alice"},
					{"id": "102", "name": nil},
					{"id": "103", "name": "charlie"},
				},
			})
		case strings.HasPrefix(q, "SELECT 42 FORMAT TabSeparated"):
			w.Header().Set("Content-Type", "text/tab-separated-values")
			_, _ = io.WriteString(w, "42\n")
		case strings.HasPrefix(q, "SELECT name FROM system.databases"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"meta": []map[string]string{{"name": "name", "type": "String"}},
				"data": []map[string]any{{"name": "analytics_db"}, {"name": "default"}},
			})
		case strings.HasPrefix(q, "SELECT name, engine, ifNull(toInt64(total_rows), toInt64(0)), comment FROM system.tables"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"meta": []map[string]string{
					{"name": "name", "type": "String"},
					{"name": "engine", "type": "String"},
					{"name": "ifNull(toInt64(total_rows), toInt64(0))", "type": "Int64"},
					{"name": "comment", "type": "String"},
				},
				"data": []map[string]any{
					{
						"name":                                     "events",
						"engine":                                   "CnchMergeTree",
						"ifNull(toInt64(total_rows), toInt64(0))":  "987654",
						"comment":                                  "event log",
					},
				},
			})
		case strings.HasPrefix(q, "SHOW CREATE TABLE"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"meta": []map[string]string{{"name": "statement", "type": "String"}},
				"data": []map[string]any{{"statement": "CREATE TABLE analytics_db.events (id UInt64) ENGINE = CnchMergeTree"}},
			})
		case strings.HasPrefix(q, "SELECT name, type, default_expression, comment FROM system.columns"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"meta": []map[string]string{
					{"name": "name", "type": "String"},
					{"name": "type", "type": "String"},
					{"name": "default_expression", "type": "String"},
					{"name": "comment", "type": "String"},
				},
				"data": []map[string]any{
					{"name": "id", "type": "UInt64", "default_expression": "", "comment": "primary id"},
					{"name": "tag", "type": "Nullable(String)", "default_expression": "''", "comment": "optional tag"},
				},
			})
		default:
			http.Error(w, "unexpected query: "+q, http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	mgr, ctx := NewManager(), context.Background()
	defer mgr.Close()
	conn := chHTTPConn(srv.URL, wantDB, wantUser, wantPass, false)

	// 1. Ping
	if _, err := mgr.TestConnection(ctx, conn, nil); err != nil {
		t.Fatalf("TestConnection failed: %v", err)
	}

	// 2. Query with auto-appended FORMAT JSON + maxRows truncation
	res, err := mgr.SQLQuery(ctx, conn, "SELECT id, name FROM users;", 2, 1024*1024, nil)
	mustNoErr(t, err)
	if len(res.Columns) != 2 || res.Columns[0] != "id" || res.Columns[1] != "name" {
		t.Fatalf("unexpected columns: %+v", res.Columns)
	}
	if res.RowCount != 2 || !res.Truncated || res.Hint != sqlTruncatedHint {
		t.Fatalf("expected truncated 2-row result, got %+v", res)
	}
	if res.Rows[0][0] != "101" || res.Rows[0][1] != "alice" || res.Rows[1][1] != nil {
		t.Fatalf("unexpected rows: %+v", res.Rows)
	}

	// 3. Explicit FORMAT is not duplicated
	tsvRes, err := mgr.SQLQuery(ctx, conn, "SELECT 42 FORMAT TabSeparated;", 10, 1024, nil)
	mustNoErr(t, err)
	if tsvRes.RowCount != 1 || tsvRes.Rows[0][0] != "42" {
		t.Fatalf("unexpected TabSeparated result: %+v", tsvRes)
	}
	for _, q := range seenQueries {
		if strings.Contains(q, "FORMAT TabSeparated") && strings.Contains(q, "FORMAT JSON") {
			t.Fatalf("FORMAT JSON was duplicated on explicit format query: %q", q)
		}
	}

	// 4. Schema: databases
	dbs, err := mgr.SQLSchema(ctx, conn, "", "", nil)
	mustNoErr(t, err)
	if len(dbs.Databases) != 2 || dbs.Databases[0] != "analytics_db" {
		t.Fatalf("unexpected databases: %+v", dbs.Databases)
	}

	// 5. Schema: tables
	tbls, err := mgr.SQLSchema(ctx, conn, wantDB, "", nil)
	mustNoErr(t, err)
	if len(tbls.Tables) != 1 || tbls.Tables[0].Name != "events" || tbls.Tables[0].Engine != "CnchMergeTree" || tbls.Tables[0].Rows != 987654 {
		t.Fatalf("unexpected tables: %+v", tbls.Tables)
	}

	// 6. Schema: columns + SHOW CREATE TABLE
	cols, err := mgr.SQLSchema(ctx, conn, wantDB, "events", nil)
	mustNoErr(t, err)
	if !strings.Contains(cols.CreateTable, "CREATE TABLE analytics_db.events") {
		t.Fatalf("unexpected CreateTable: %q", cols.CreateTable)
	}
	if len(cols.Columns) != 2 || cols.Columns[0].Nullable || !cols.Columns[1].Nullable {
		t.Fatalf("unexpected columns: %+v", cols.Columns)
	}
}

func TestClickHouseHTTPPlaintextEOFHintAndHTTPS(t *testing.T) {
	// Raw TCP listener that closes immediately on plaintext HTTP request (simulating HTTPS-only port closing plaintext).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	mustNoErr(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				var buf [1024]byte
				_, _ = conn.Read(buf[:])
				_ = conn.Close()
			}(c)
		}
	}()

	mgr, ctx := NewManager(), context.Background()
	defer mgr.Close()

	plainConn := chHTTPConn("http://"+ln.Addr().String(), "default", "2100001234::user", "secret", false)
	_, err = mgr.TestConnection(ctx, plainConn, nil)
	if err == nil {
		t.Fatal("expected EOF error for plaintext HTTP against closed connection")
	}
	if !strings.Contains(err.Error(), clickHouseHTTPEOFHint) {
		t.Fatalf("expected TLS hint %q in error, got: %v", clickHouseHTTPEOFHint, err)
	}

	// HTTPS server with tls=true should succeed.
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-ClickHouse-User") != "2100001234::user" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, "1\n")
	}))
	defer tlsSrv.Close()

	tlsConn := chHTTPConn(tlsSrv.URL, "default", "2100001234::user", "secret", true)
	if _, err := mgr.TestConnection(ctx, tlsConn, nil); err != nil {
		t.Fatalf("expected HTTPS ClickHouse ping to succeed, got: %v", err)
	}
}
