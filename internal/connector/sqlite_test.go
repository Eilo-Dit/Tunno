package connector

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/Eilo-Dit/Tunno/internal/model"
)

func createSampleSQLiteDB(t *testing.T, dir string) string {
	t.Helper()
	dbPath := filepath.Join(dir, "sample test.db")
	db, err := sql.Open("sqlite", dbPath)
	mustNoErr(t, err)
	defer db.Close()

	for _, s := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, email TEXT NOT NULL UNIQUE, name TEXT DEFAULT 'anon', age INTEGER)`,
		`CREATE INDEX idx_users_name ON users(name)`,
		`CREATE VIEW active_users AS SELECT id, email FROM users`,
		`INSERT INTO users (email, name, age) VALUES ('a@example.com', 'Alice', 30), ('b@example.com', 'Bob', 25), ('c@example.com', 'Carol', 40)`,
	} {
		_, err := db.Exec(s)
		mustNoErr(t, err)
	}
	return dbPath
}

func TestSQLiteConnector_TestQuerySchema(t *testing.T) {
	dir := t.TempDir()
	dbPath := createSampleSQLiteDB(t, dir)
	mgr, ctx := NewManager(), context.Background()
	defer mgr.Close()

	conn := model.ConnectionWithSecret{
		Connection: model.Connection{
			ID: "sqlite-1", Alias: "local-sqlite", Type: model.ConnSQLite,
			AccessMode: model.AccessReadOnly, Host: "local", DatabaseName: dbPath,
		},
	}

	_, err := mgr.TestConnection(ctx, conn, nil)
	mustNoErr(t, err)

	missingConn := conn
	missingConn.DatabaseName = filepath.Join(dir, "does-not-exist.db")
	if _, err := mgr.TestConnection(ctx, missingConn, nil); err == nil {
		t.Fatal("expected error for missing sqlite file in read-only mode")
	}

	hostPathConn := conn
	hostPathConn.DatabaseName, hostPathConn.Host = "", dbPath
	_, err = mgr.TestConnection(ctx, hostPathConn, nil)
	mustNoErr(t, err)

	if res, err := mgr.SQLQuery(ctx, conn, "SELECT id, email, name FROM users ORDER BY id", 10, 64*1024, nil); err != nil || len(res.Columns) != 3 || res.RowCount != 3 || res.Truncated {
		t.Fatalf("unexpected SELECT result: %+v err=%v", res, err)
	}
	if res, err := mgr.SQLQuery(ctx, conn, "SELECT id, email FROM users ORDER BY id", 2, 64*1024, nil); err != nil || res.RowCount != 2 || !res.Truncated {
		t.Fatalf("expected 2 rows truncated: %+v err=%v", res, err)
	}
	if _, err := mgr.SQLQuery(ctx, conn, "INSERT INTO users (email, name) VALUES ('ro@example.com', 'RO')", 10, 64*1024, nil); err == nil {
		t.Fatal("expected write query to fail in read-only sqlite mode")
	}

	rwConn := conn
	rwConn.AccessMode = model.AccessReadWrite
	_, err = mgr.SQLQuery(ctx, rwConn, "INSERT INTO users (email, name) VALUES ('d@example.com', 'Dave')", 10, 64*1024, nil)
	mustNoErr(t, err)
	if res, err := mgr.SQLQuery(ctx, conn, "SELECT COUNT(*) FROM users", 10, 64*1024, nil); err != nil || len(res.Rows) != 1 || res.Rows[0][0] != int64(4) {
		t.Fatalf("expected 4 rows after insert: %+v err=%v", res, err)
	}

	schemaList, err := mgr.SQLSchema(ctx, conn, "", "", nil)
	mustNoErr(t, err)
	if len(schemaList.Databases) != 1 || schemaList.Databases[0] != "main" || len(schemaList.Tables) != 2 {
		t.Fatalf("unexpected schema list: %+v", schemaList)
	}

	tbl, err := mgr.SQLSchema(ctx, conn, "main", "users", nil)
	mustNoErr(t, err)
	if !strings.Contains(tbl.CreateTable, "CREATE TABLE users") || len(tbl.Columns) != 4 ||
		tbl.Columns[0].Name != "id" || !tbl.Columns[0].PrimaryKey ||
		tbl.Columns[1].Name != "email" || tbl.Columns[1].Nullable || tbl.Columns[1].PrimaryKey ||
		tbl.Columns[3].Name != "age" || !tbl.Columns[3].Nullable {
		t.Fatalf("unexpected table schema: %+v", tbl)
	}
	foundIdx := false
	for _, idx := range tbl.Indexes {
		if idx.Name == "idx_users_name" && strings.Contains(idx.Definition, "CREATE INDEX") {
			foundIdx = true
		}
	}
	if !foundIdx {
		t.Fatalf("expected idx_users_name in indexes: %+v", tbl.Indexes)
	}
}
