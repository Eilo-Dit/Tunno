package guard

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/EiloPike/Tunno/internal/model"
)

func TestCheckSSH_ReadOnly(t *testing.T) {
	c, rules := NewChecker(), BuiltinRules()
	ro := model.Connection{ID: "c1", Alias: "prod-web", Type: model.ConnSSH, AccessMode: model.AccessReadOnly}

	for _, cmd := range []string{
		"ls -la /var/log", "cat /etc/nginx/nginx.conf | grep server_name", "ps aux | grep java",
		"df -h && free -m", "systemctl status nginx", "docker ps -a", "docker logs --tail 100 app",
		"grep 'a > b' /var/log/app.log", `echo "hello >> world"`,
		"find /var/log -name '*.log' 2>&1 | head -n 20", "git status && git log -n 5", "sed -n '1,10p' /etc/hosts",
	} {
		if dec := c.CheckSSH(ro, cmd, rules); !dec.Allowed {
			t.Errorf("expected allowed for %q, got blocked: %s", cmd, dec.Reason)
		}
	}
	for _, cmd := range []string{
		"", "   ", "echo hacked > /etc/hosts", "echo line >> /tmp/a.txt", "rm /tmp/foo",
		"sudo rm -f /tmp/foo", "mv a b", "cp a b", "chmod 777 /tmp/a", "chown root:root /tmp/a",
		"kill -9 1234", "systemctl restart nginx", "sudo systemctl stop mysql", "docker rm -f web",
		"docker stop web", "apt install -y curl", "apt-get remove nginx", "yum install vim",
		"sed -i 's/a/b/g' /etc/hosts", "ls /tmp && rm /tmp/x", "echo $(rm /tmp/x)",
		"echo `touch /tmp/x`", "bash -c 'echo hi > /tmp/x'", "cat /etc/hosts | tee /tmp/copy", "git push origin main",
	} {
		if dec := c.CheckSSH(ro, cmd, rules); dec.Allowed {
			t.Errorf("expected blocked for %q, got allowed", cmd)
		}
	}
}

func TestCheckSSH_ReadWriteAndBlacklist(t *testing.T) {
	c, rules := NewChecker(), BuiltinRules()
	rw := model.Connection{ID: "c2", Alias: "dev-web", Type: model.ConnSSH, AccessMode: model.AccessReadWrite}

	for _, cmd := range []string{"echo hi > /tmp/test.txt", "rm -f /tmp/test.txt", "systemctl restart nginx", "docker stop app"} {
		if dec := c.CheckSSH(rw, cmd, rules); !dec.Allowed {
			t.Errorf("expected allowed for %q, got blocked: %s", cmd, dec.Reason)
		}
	}
	for _, tc := range []struct{ cmd, ruleID string }{
		{"rm -rf /", "builtin-ssh-rm-rf-root"},
		{"sudo rm -fr /var", "builtin-ssh-rm-rf-root"},
		{"mkfs.ext4 /dev/sdb1", "builtin-ssh-mkfs"},
		{"dd if=/dev/zero of=/dev/sda", "builtin-ssh-dd"},
		{":(){ :|:& };:", "builtin-ssh-forkbomb"},
		{"sudo reboot", "builtin-ssh-power"},
		{"shutdown -h now", "builtin-ssh-power"},
		{"init 0", "builtin-ssh-power"},
		{"cat /dev/zero > /dev/sda", "builtin-ssh-devsd"},
	} {
		if dec := c.CheckSSH(rw, tc.cmd, rules); dec.Allowed || dec.RuleID != tc.ruleID {
			t.Errorf("cmd %q: want blocked by %q, got %+v", tc.cmd, tc.ruleID, dec)
		}
	}
}

func TestCheckSSH_ScopedAndDisabledRules(t *testing.T) {
	c := NewChecker()
	connA := model.Connection{ID: "conn-a", Alias: "a", Type: model.ConnSSH, AccessMode: model.AccessReadWrite}
	connB := model.Connection{ID: "conn-b", Alias: "b", Type: model.ConnSSH, AccessMode: model.AccessReadWrite}
	rules := []model.GuardRule{
		{ID: "r1", Scope: "conn-a", TargetType: "ssh", Pattern: `secret-script`, Enabled: true},
		{ID: "r2", Scope: "global", TargetType: "ssh", Pattern: `disabled-cmd`, Enabled: false},
		{ID: "r3", Scope: "global", TargetType: "all", Pattern: `forbidden-all`, Enabled: true},
	}
	for _, tc := range []struct {
		conn    model.Connection
		cmd     string
		allowed bool
		ruleID  string
	}{
		{connA, "./secret-script.sh", false, "r1"},
		{connB, "./secret-script.sh", true, ""},
		{connA, "disabled-cmd", true, ""},
		{connB, "run forbidden-all", false, "r3"},
	} {
		dec := c.CheckSSH(tc.conn, tc.cmd, rules)
		if dec.Allowed != tc.allowed || dec.RuleID != tc.ruleID {
			t.Errorf("%s %q: want allowed=%v rule=%q, got %+v", tc.conn.ID, tc.cmd, tc.allowed, tc.ruleID, dec)
		}
	}
}

func TestCheckSQL(t *testing.T) {
	c, rules := NewChecker(), BuiltinRules()
	ro := model.Connection{ID: "db1", Alias: "prod-ch", Type: model.ConnClickHouse, AccessMode: model.AccessReadOnly}
	rw := model.Connection{ID: "db2", Alias: "dev-pg", Type: model.ConnPostgres, AccessMode: model.AccessReadWrite}

	for _, q := range []string{
		"SELECT * FROM orders LIMIT 10", "  -- leading comment\n  SELECT 1;",
		"/* block comment */ SELECT 'a;b;c' AS s;", "SHOW TABLES", "DESCRIBE orders",
		"DESC orders", "EXPLAIN SELECT * FROM orders",
		"WITH cte AS (SELECT id, 'DELETE' AS verb FROM orders) SELECT * FROM cte;",
		`SELECT "DROP TABLE" FROM logs WHERE msg = 'a; DROP TABLE x'`,
	} {
		if dec := c.CheckSQL(ro, q, rules); !dec.Allowed {
			t.Errorf("RO SQL expected allowed %q, got %s", q, dec.Reason)
		}
	}
	for _, q := range []string{
		"", "   -- only comment", "INSERT INTO orders VALUES (1)", "UPDATE orders SET status = 'x'",
		"DELETE FROM orders WHERE id = 1", "CREATE TABLE t (id INT)", "ALTER TABLE orders ADD COLUMN x INT",
		"SELECT 1; SELECT 2", "SELECT 1; DROP TABLE orders;",
		"WITH d AS (DELETE FROM orders RETURNING *) SELECT * FROM d",
		"WITH u AS (UPDATE orders SET a = 1 RETURNING *) SELECT * FROM u",
		"WITH i AS (INSERT INTO orders VALUES (1) RETURNING *) SELECT * FROM i",
		"EXPLAIN ANALYZE DELETE FROM orders",
	} {
		if dec := c.CheckSQL(ro, q, rules); dec.Allowed {
			t.Errorf("RO SQL expected blocked %q", q)
		}
	}
	for _, q := range []string{
		"INSERT INTO orders (id) VALUES (1);", "UPDATE orders SET status = 'done' WHERE id = 1", "DELETE FROM orders WHERE id = 1",
	} {
		if dec := c.CheckSQL(rw, q, rules); !dec.Allowed {
			t.Errorf("RW SQL expected allowed %q, got %s", q, dec.Reason)
		}
	}
	for _, q := range []string{
		"DROP TABLE orders", "drop database prod", "DROP /* sneaky */ TABLE orders",
		"TRUNCATE TABLE orders", "ALTER TABLE orders DROP COLUMN secret",
		"ALTER TABLE orders DELETE WHERE id = 1", "INSERT INTO a VALUES (1); DELETE FROM a;",
	} {
		if dec := c.CheckSQL(rw, q, rules); dec.Allowed {
			t.Errorf("RW SQL expected blocked %q", q)
		}
	}
}

func TestCheckRedis(t *testing.T) {
	c, rules := NewChecker(), BuiltinRules()
	ro := model.Connection{ID: "r1", Alias: "prod-redis", Type: model.ConnRedis, AccessMode: model.AccessReadOnly}
	rw := model.Connection{ID: "r2", Alias: "dev-redis", Type: model.ConnRedis, AccessMode: model.AccessReadWrite}

	for _, args := range [][]string{
		{"PING"}, {"get", "user:1"}, {"MGET", "k1", "k2"}, {"HGETALL", "session:1"},
		{"LRANGE", "queue", "0", "10"}, {"ZRANGE", "scores", "0", "-1"},
		{"SCAN", "0", "MATCH", "user:*"}, {"INFO", "memory"}, {"DBSIZE"},
		{"CLUSTER", "INFO"}, {"cluster", "nodes"},
	} {
		if dec := c.CheckRedis(ro, args, rules); !dec.Allowed {
			t.Errorf("RO Redis expected allowed %v, got %s", args, dec.Reason)
		}
	}
	for _, args := range [][]string{
		{}, {"SET", "k", "v"}, {"DEL", "k"}, {"EXPIRE", "k", "10"}, {"LPUSH", "q", "v"},
		{"HSET", "h", "f", "v"}, {"CLUSTER", "RESET"}, {"CLUSTER"}, {"FLUSHALL"},
		{"CONFIG", "SET", "maxmemory", "0"},
	} {
		if dec := c.CheckRedis(ro, args, rules); dec.Allowed {
			t.Errorf("RO Redis expected blocked %v", args)
		}
	}
	if dec := c.CheckRedis(rw, []string{"SET", "k", "v"}, rules); !dec.Allowed {
		t.Errorf("RW Redis expected SET allowed, got %s", dec.Reason)
	}
	for _, args := range [][]string{
		{"FLUSHALL"}, {"flushdb"}, {"SHUTDOWN"}, {"DEBUG", "SEGFAULT"},
		{"SLAVEOF", "1.2.3.4", "6379"}, {"REPLICAOF", "NO", "ONE"}, {"CONFIG", "SET", "dir", "/tmp"},
	} {
		if dec := c.CheckRedis(rw, args, rules); dec.Allowed || dec.RuleID != "builtin-redis-danger" {
			t.Errorf("RW Redis expected %v blocked by builtin-redis-danger, got %+v", args, dec)
		}
	}
}

func TestCheckFileWrite(t *testing.T) {
	c := NewChecker()
	ro := model.Connection{ID: "s1", Alias: "prod-ssh", AccessMode: model.AccessReadOnly}
	rw := model.Connection{ID: "s2", Alias: "dev-ssh", AccessMode: model.AccessReadWrite}
	if c.CheckFileWrite(ro, "sftp_upload", "/etc/app.conf").Allowed {
		t.Error("expected CheckFileWrite blocked on read-only")
	}
	if dec := c.CheckFileWrite(rw, "sftp_upload", "/etc/app.conf"); !dec.Allowed {
		t.Errorf("expected CheckFileWrite allowed on read-write, got %s", dec.Reason)
	}
}

func TestTruncateSSH(t *testing.T) {
	c := NewChecker()
	if out, errOut, trunc, hint := c.TruncateSSH("hello", "err", 1024); trunc || hint != "" || out != "hello" || errOut != "err" {
		t.Fatalf("unexpected truncation: out=%q err=%q trunc=%v hint=%q", out, errOut, trunc, hint)
	}
	big := strings.Repeat("HEAD-", 200) + strings.Repeat("MID-", 500) + strings.Repeat("TAIL-", 200)
	out, _, trunc, hint := c.TruncateSSH(big, "", 500)
	if !trunc || hint == "" || !strings.HasPrefix(out, "HEAD-") || !strings.HasSuffix(out, "TAIL-") || !strings.Contains(out, "[omitted ") || len(out) > 520 {
		t.Errorf("unexpected head/tail truncation: len=%d trunc=%v hint=%q", len(out), trunc, hint)
	}
	if out, _, trunc, _ := c.TruncateSSH(strings.Repeat("中文日志输出测试", 200), "", 300); !trunc || !utf8.ValidString(out) {
		t.Errorf("expected valid UTF-8 after truncation")
	}
	if out, errOut, trunc, _ := c.TruncateSSH(strings.Repeat("A", 1000), strings.Repeat("B", 1000), 400); !trunc || len(out)+len(errOut) > 450 {
		t.Errorf("expected combined truncation, got len=%d+%d", len(out), len(errOut))
	}
}

func TestTruncateSQL(t *testing.T) {
	c := NewChecker()
	c.TruncateSQL(nil, 10, 1024)

	res := &model.SQLResult{Columns: []string{"id", "name"}, Rows: [][]any{{1, "a"}, {2, "b"}}, RowCount: 2}
	c.TruncateSQL(res, 10, 1024)
	if res.Truncated || res.RowCount != 2 || res.Hint != "" {
		t.Fatalf("unexpected SQL truncation: %+v", res)
	}

	rows := make([][]any, 250)
	for i := range rows {
		rows[i] = []any{i, "val"}
	}
	res2 := &model.SQLResult{Columns: []string{"id", "v"}, Rows: rows, RowCount: 250}
	c.TruncateSQL(res2, 200, 64*1024)
	if !res2.Truncated || res2.RowCount != 200 || len(res2.Rows) != 200 || res2.Hint == "" {
		t.Fatalf("expected row truncation to 200: %+v", res2)
	}

	bigRows := make([][]any, 50)
	for i := range bigRows {
		bigRows[i] = []any{i, strings.Repeat("x", 100)}
	}
	res3 := &model.SQLResult{Columns: []string{"id", "payload"}, Rows: bigRows, RowCount: 50}
	c.TruncateSQL(res3, 200, 500)
	if !res3.Truncated || len(res3.Rows) >= 50 || res3.RowCount != len(res3.Rows) || res3.Hint == "" {
		t.Fatalf("expected byte truncation: %+v", res3)
	}
}
