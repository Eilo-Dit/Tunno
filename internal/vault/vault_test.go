package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/EiloPike/Tunno/internal/guard"
	"github.com/EiloPike/Tunno/internal/model"
)

func newTestStore(t *testing.T) *SQLiteStore {
	t.Helper()
	s, err := NewStore(t.TempDir(), WithMemoryKeyring())
	mustNoErr(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func mustNoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func mustErrIs(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("got err %v, want %v", err, target)
	}
}

func mustCreateConn(t *testing.T, s *SQLiteStore, req model.ConnectionUpsertRequest) *model.Connection {
	t.Helper()
	c, err := s.CreateConnection(req)
	mustNoErr(t, err)
	return c
}

func TestCrypto_EncryptDecryptAndArgon2(t *testing.T) {
	key, err := generateRandomBytes(32)
	mustNoErr(t, err)
	plaintext := []byte(`{"password":"super-secret-value","private_key":"-----BEGIN KEY-----"}`)

	ct1, err := Encrypt(key, plaintext)
	mustNoErr(t, err)
	ct2, err := Encrypt(key, plaintext)
	mustNoErr(t, err)
	if bytes.Equal(ct1, ct2) {
		t.Fatal("expected different ciphertexts due to random 12-byte nonce")
	}

	got, err := Decrypt(key, ct1)
	mustNoErr(t, err)
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("decrypted mismatch: got %q, want %q", got, plaintext)
	}

	tampered := append([]byte(nil), ct1...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := Decrypt(key, tampered); err == nil {
		t.Fatal("expected error when decrypting tampered ciphertext")
	}

	wrongKey, _ := generateRandomBytes(32)
	if _, err := Decrypt(wrongKey, ct1); err == nil {
		t.Fatal("expected error when decrypting with wrong key")
	}

	salt1, _ := generateRandomBytes(16)
	salt2, _ := generateRandomBytes(16)
	k1 := DeriveKEK("correct-horse-battery", salt1)
	k1Again := DeriveKEK("correct-horse-battery", salt1)
	k2 := DeriveKEK("correct-horse-battery", salt2)
	if len(k1) != 32 || !bytes.Equal(k1, k1Again) || bytes.Equal(k1, k2) {
		t.Fatal("unexpected KEK derivation behavior")
	}
}

func TestKeyFileFallbackAndReopen(t *testing.T) {
	dir := t.TempDir()
	s1, err := NewStore(dir, WithKeyFile(dir))
	mustNoErr(t, err)

	if st := s1.VaultStatus(); st.Mode != "keyfile" || st.Locked || st.KeyWarning == "" {
		t.Fatalf("unexpected keyfile VaultStatus: %+v", st)
	}
	info, err := os.Stat(filepath.Join(dir, keyFileName))
	mustNoErr(t, err)
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("expected master.key perm 0600, got %o", perm)
	}

	mustCreateConn(t, s1, model.ConnectionUpsertRequest{
		Alias: "ssh-1", Type: model.ConnSSH, Host: "10.0.0.1", Port: 22,
		Secret: &model.ConnectionSecret{Password: "secret123"},
	})
	_ = s1.Close()

	s2, err := NewStore(dir, WithKeyFile(dir))
	mustNoErr(t, err)
	defer s2.Close()

	cws, err := s2.GetConnectionWithSecret("ssh-1")
	mustNoErr(t, err)
	if cws.Secret.Password != "secret123" {
		t.Fatalf("expected password secret123, got %q", cws.Secret.Password)
	}
}

func TestMasterKeyMigrationFromLegacyKeyring(t *testing.T) {
	dir := t.TempDir()
	legacyKey, err := generateRandomBytes(masterKeySize)
	mustNoErr(t, err)

	calls := 0
	p := &osKeyringProvider{
		file: newFileKeyProvider(dir),
		legacyGet: func() (string, error) {
			calls++
			return encodeKey(legacyKey), nil
		},
	}

	got, err := p.Get()
	mustNoErr(t, err)
	if !bytes.Equal(got, legacyKey) || calls != 1 {
		t.Fatalf("expected migrated legacy key on first call, calls=%d", calls)
	}
	info, err := os.Stat(filepath.Join(dir, keyFileName))
	mustNoErr(t, err)
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("expected migrated master.key perm 0600, got %o", perm)
	}

	// Subsequent reads must use master.key directly even when legacy keyring fails.
	p2 := &osKeyringProvider{
		file: newFileKeyProvider(dir),
		legacyGet: func() (string, error) {
			return "", errors.New("keychain denied")
		},
	}
	got2, err := p2.Get()
	mustNoErr(t, err)
	if !bytes.Equal(got2, legacyKey) {
		t.Fatal("expected subsequent read to return migrated key from master.key")
	}
	if p2.Mode() != "keyfile" || p2.Warning() != "" {
		t.Fatalf("expected keyfile mode with empty warning, got mode=%q warning=%q", p2.Mode(), p2.Warning())
	}
}

func TestMissingMasterKeyRefusesOverwriteWhenConnectionsExist(t *testing.T) {
	dir := t.TempDir()
	s1, err := NewStore(dir, WithKeyFile(dir))
	mustNoErr(t, err)
	mustCreateConn(t, s1, model.ConnectionUpsertRequest{
		Alias: "prod-ssh", Type: model.ConnSSH, Host: "10.0.0.2", Port: 22,
		Secret: &model.ConnectionSecret{Password: "keep-me"},
	})
	mustNoErr(t, s1.Close())

	// Simulate accidental deletion of master.key while tunno.db still has saved connections.
	keyPath := filepath.Join(dir, keyFileName)
	mustNoErr(t, os.Remove(keyPath))

	_, err = NewStore(dir, WithKeyFile(dir))
	if !errors.Is(err, ErrMasterKeyMissing) {
		t.Fatalf("expected ErrMasterKeyMissing, got %v", err)
	}
	if _, statErr := os.Stat(keyPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected master.key NOT to be silently regenerated, statErr=%v", statErr)
	}
}

func TestAuditLogRetentionPrune(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir, WithKeyFile(dir))
	mustNoErr(t, err)

	// Insert one old log (10 days ago) and one recent log (1 day ago).
	_, err = s.db.Exec(`INSERT INTO audit_logs (connection_id, connection_alias, connection_type, source, action, command, status, created_at) VALUES ('c1', 'old-box', 'ssh', 'cli', 'exec', 'ls', 'success', datetime('now', '-10 days'))`)
	mustNoErr(t, err)
	_, err = s.db.Exec(`INSERT INTO audit_logs (connection_id, connection_alias, connection_type, source, action, command, status, created_at) VALUES ('c1', 'new-box', 'ssh', 'cli', 'exec', 'pwd', 'success', datetime('now', '-1 days'))`)
	mustNoErr(t, err)

	// Default retention is 7 days: reopening store should prune the 10-day-old row and keep the 1-day-old row.
	mustNoErr(t, s.Close())
	s2, err := NewStore(dir, WithKeyFile(dir))
	mustNoErr(t, err)
	defer s2.Close()

	logs, total, err := s2.ListAuditLogs(model.AuditFilter{Limit: 10})
	mustNoErr(t, err)
	if total != 1 || len(logs) != 1 || logs[0].ConnectionAlias != "new-box" {
		t.Fatalf("expected only recent log after 7-day prune, got total=%d logs=%+v", total, logs)
	}

	// Setting audit_retention_days = 0 disables auto-pruning.
	st, err := s2.GetSettings()
	mustNoErr(t, err)
	st.AuditRetentionDays = 0
	mustNoErr(t, s2.SaveSettings(st))
	_, err = s2.db.Exec(`INSERT INTO audit_logs (connection_id, connection_alias, connection_type, source, action, command, status, created_at) VALUES ('c1', 'ancient-box', 'ssh', 'cli', 'exec', 'id', 'success', datetime('now', '-30 days'))`)
	mustNoErr(t, err)
	mustNoErr(t, s2.pruneAuditLogs())

	_, totalAfterZero, err := s2.ListAuditLogs(model.AuditFilter{Limit: 10})
	mustNoErr(t, err)
	if totalAfterZero != 2 {
		t.Fatalf("expected retention=0 to keep all logs, got total=%d", totalAfterZero)
	}
}

func TestMasterPasswordLockUnlock(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir, WithKeyFile(dir))
	mustNoErr(t, err)

	if err := s.Lock(); err == nil {
		t.Fatal("expected error calling Lock before EnableMasterPassword")
	}
	created := mustCreateConn(t, s, model.ConnectionUpsertRequest{
		Alias: "prod-db", Type: model.ConnPostgres, Env: model.EnvProd, Host: "db.internal", Port: 5432,
		Secret: &model.ConnectionSecret{Password: "top-secret-pw"},
	})

	mustNoErr(t, s.EnableMasterPassword("my-master-pass"))
	if st := s.VaultStatus(); st.Mode != "master_password" || st.Locked {
		t.Fatalf("expected mode=master_password locked=false, got %+v", st)
	}

	mustNoErr(t, s.Lock())
	if !s.VaultStatus().Locked {
		t.Fatal("expected vault to be locked")
	}

	_, err = s.GetConnectionWithSecret(created.ID)
	mustErrIs(t, err, ErrVaultLocked)
	_, err = s.CreateConnection(model.ConnectionUpsertRequest{Alias: "another", Type: model.ConnSSH, Host: "1.2.3.4", Port: 22})
	mustErrIs(t, err, ErrVaultLocked)
	_, err = s.UpdateConnection(created.ID, model.ConnectionUpsertRequest{Alias: "prod-db", Type: model.ConnPostgres, Host: "db.internal", Port: 5432})
	mustErrIs(t, err, ErrVaultLocked)

	if list, err := s.ListConnections("", ""); err != nil || len(list) != 1 || !list[0].HasSecret {
		t.Fatalf("expected metadata list to work while locked, got len=%d err=%v", len(list), err)
	}

	mustErrIs(t, s.Unlock("wrong-pass"), ErrInvalidPassword)
	if !s.VaultStatus().Locked {
		t.Fatal("expected vault to remain locked after wrong password")
	}

	mustNoErr(t, s.Unlock("my-master-pass"))
	if cws, err := s.GetConnectionWithSecret("prod-db"); err != nil || cws.Secret.Password != "top-secret-pw" {
		t.Fatalf("expected decrypted password after unlock, got %+v err=%v", cws, err)
	}
	_ = s.Close()

	s2, err := NewStore(dir, WithKeyFile(dir))
	mustNoErr(t, err)
	defer s2.Close()

	if st := s2.VaultStatus(); st.Mode != "master_password" || !st.Locked {
		t.Fatalf("expected reopened store to start locked in master_password mode, got %+v", st)
	}
	mustNoErr(t, s2.Unlock("my-master-pass"))
	mustErrIs(t, s2.DisableMasterPassword("wrong-pass"), ErrInvalidPassword)
	mustNoErr(t, s2.DisableMasterPassword("my-master-pass"))
	if st := s2.VaultStatus(); st.Mode != "keyfile" || st.Locked {
		t.Fatalf("expected mode=keyfile locked=false after disable, got %+v", st)
	}
}

func TestConnectionsCRUDAndSecretIsolation(t *testing.T) {
	s := newTestStore(t)

	c1 := mustCreateConn(t, s, model.ConnectionUpsertRequest{
		Alias: "prod-ch", Type: model.ConnClickHouse, Env: model.EnvProd, AccessMode: model.AccessReadOnly,
		Host: "10.1.1.10", Port: 9000, Username: "default", DatabaseName: "analytics",
		Options: map[string]any{"protocol": "native", "tls": true}, Description: "Production ClickHouse",
		Secret: &model.ConnectionSecret{Password: "ch-ultra-secret"},
	})
	if !c1.HasSecret || c1.Alias != "prod-ch" || c1.Options["protocol"] != "native" {
		t.Fatalf("unexpected created connection: %+v", c1)
	}
	if rawJSON, _ := json.Marshal(c1); strings.Contains(string(rawJSON), "ch-ultra-secret") {
		t.Fatalf("public Connection JSON leaked secret: %s", rawJSON)
	}

	_, err := s.CreateConnection(model.ConnectionUpsertRequest{Alias: "prod-ch", Type: model.ConnSSH, Host: "1.2.3.4", Port: 22})
	mustErrIs(t, err, ErrDuplicateAlias)

	mustCreateConn(t, s, model.ConnectionUpsertRequest{
		Alias: "dev-redis", Type: model.ConnRedis, Env: model.EnvDev, Host: "127.0.0.1", Port: 6379,
	})
	if list, err := s.ListConnections("clickhouse", "prod"); err != nil || len(list) != 1 || list[0].Alias != "prod-ch" {
		t.Fatalf("unexpected filtered list: %+v err=%v", list, err)
	}

	updated, err := s.UpdateConnection("prod-ch", model.ConnectionUpsertRequest{
		Alias: "prod-ch", Type: model.ConnClickHouse, Env: model.EnvProd, AccessMode: model.AccessReadOnly,
		Host: "10.1.1.11", Port: 9000, Description: "Updated desc",
	})
	if err != nil || updated.Host != "10.1.1.11" || !updated.HasSecret {
		t.Fatalf("unexpected updated connection: %+v err=%v", updated, err)
	}
	if cws, err := s.GetConnectionWithSecret(c1.ID); err != nil || cws.Secret.Password != "ch-ultra-secret" {
		t.Fatalf("expected preserved secret, got %+v err=%v", cws, err)
	}
	if toggled, err := s.UpdateAccessMode("prod-ch", model.AccessReadWrite); err != nil || toggled.AccessMode != model.AccessReadWrite {
		t.Fatalf("UpdateAccessMode failed: %+v err=%v", toggled, err)
	}
	mustNoErr(t, s.DeleteConnection("prod-ch"))
	_, err = s.GetConnection("prod-ch")
	mustErrIs(t, err, ErrNotFound)
}

func TestBastionValidationAndAliasPopulation(t *testing.T) {
	s := newTestStore(t)

	_, err := s.CreateConnection(model.ConnectionUpsertRequest{
		Alias: "bad-ref", Type: model.ConnSSH, Host: "10.0.0.1", Port: 22, BastionID: "does-not-exist",
	})
	mustErrIs(t, err, ErrInvalidBastion)

	mysqlConn := mustCreateConn(t, s, model.ConnectionUpsertRequest{
		Alias: "my-mysql", Type: model.ConnMySQL, Host: "10.0.0.2", Port: 3306,
	})
	_, err = s.CreateConnection(model.ConnectionUpsertRequest{
		Alias: "bad-type", Type: model.ConnSSH, Host: "10.0.0.3", Port: 22, BastionID: mysqlConn.ID,
	})
	mustErrIs(t, err, ErrInvalidBastion)

	var bastions []*model.Connection
	for i := 1; i <= 5; i++ {
		bid := ""
		if i > 1 {
			bid = bastions[i-2].ID
		}
		bastions = append(bastions, mustCreateConn(t, s, model.ConnectionUpsertRequest{
			Alias: fmt.Sprintf("b%d", i), Type: model.ConnSSH, Host: fmt.Sprintf("10.0.0.%d", 10+i), Port: 22, BastionID: bid,
		}))
	}
	b1, b3, b5 := bastions[0], bastions[2], bastions[4]

	target := mustCreateConn(t, s, model.ConnectionUpsertRequest{
		Alias: "target-ch", Type: model.ConnClickHouse, Host: "10.0.0.20", Port: 9000, BastionID: b5.ID,
	})
	if target.BastionAlias != "b5" {
		t.Fatalf("expected BastionAlias=b5, got %q", target.BastionAlias)
	}
	if listed, err := s.ListConnections("clickhouse", ""); err != nil || len(listed) != 1 || listed[0].BastionAlias != "b5" {
		t.Fatalf("expected BastionAlias=b5 on ListConnections, got %+v err=%v", listed, err)
	}

	b6 := mustCreateConn(t, s, model.ConnectionUpsertRequest{
		Alias: "b6", Type: model.ConnSSH, Host: "10.0.0.16", Port: 22, BastionID: b5.ID,
	})
	_, err = s.CreateConnection(model.ConnectionUpsertRequest{
		Alias: "too-deep", Type: model.ConnSSH, Host: "10.0.0.17", Port: 22, BastionID: b6.ID,
	})
	mustErrIs(t, err, ErrInvalidBastion)

	for _, req := range []model.ConnectionUpsertRequest{
		{Alias: "b1", Type: model.ConnSSH, Host: "10.0.0.11", Port: 22, BastionID: b1.ID},
		{Alias: "b1", Type: model.ConnSSH, Host: "10.0.0.11", Port: 22, BastionID: b3.ID},
		{Alias: "b1", Type: model.ConnMySQL, Host: "10.0.0.11", Port: 3306},
	} {
		_, err := s.UpdateConnection(b1.ID, req)
		mustErrIs(t, err, ErrInvalidBastion)
	}
}

func TestGuardRulesSeedingAndCRUD(t *testing.T) {
	dir := t.TempDir()
	s1, err := NewStore(dir, WithKeyFile(dir))
	mustNoErr(t, err)

	expectedBuiltins := len(guard.BuiltinRules())
	if rules, err := s1.ListGuardRules(); err != nil || len(rules) != expectedBuiltins {
		t.Fatalf("expected %d seeded builtin rules, got %d err=%v", expectedBuiltins, len(rules), err)
	}
	if _, err := s1.CreateGuardRule(model.GuardRule{TargetType: "ssh", Pattern: "[unclosed", Enabled: true}); err == nil {
		t.Fatal("expected error for invalid regex")
	}

	custom, err := s1.CreateGuardRule(model.GuardRule{
		Scope: "global", TargetType: "ssh", Pattern: `dangerous-custom`, Description: "Custom test rule", Enabled: true,
	})
	if err != nil || custom.ID == "" || !custom.Enabled {
		t.Fatalf("CreateGuardRule failed: %+v err=%v", custom, err)
	}

	disabled, newDesc := false, "Updated description"
	if updated, err := s1.UpdateGuardRule(custom.ID, &disabled, nil, &newDesc); err != nil || updated.Enabled || updated.Description != newDesc {
		t.Fatalf("UpdateGuardRule failed: %+v err=%v", updated, err)
	}
	mustNoErr(t, s1.DeleteGuardRule(custom.ID))
	mustErrIs(t, s1.DeleteGuardRule(custom.ID), ErrNotFound)
	_ = s1.Close()

	s2, err := NewStore(dir, WithKeyFile(dir))
	mustNoErr(t, err)
	defer s2.Close()
	if rules2, err := s2.ListGuardRules(); err != nil || len(rules2) != expectedBuiltins {
		t.Fatalf("expected %d rules after reopen, got %d err=%v", expectedBuiltins, len(rules2), err)
	}
}

func TestAuditLogsAndSettings(t *testing.T) {
	s := newTestStore(t)

	id1, err := s.InsertAuditLog(model.AuditLog{
		ConnectionID: "c1", ConnectionAlias: "prod-ssh", ConnectionType: "ssh", Source: "mcp",
		Action: "exec", Command: "ls -la", Status: "success", DurationMs: 42,
		OutputPreview: "total 16", OutputFull: "total 16\ndrwxr-xr-x ...",
	})
	if err != nil || id1 <= 0 {
		t.Fatalf("InsertAuditLog 1 failed: id=%d err=%v", id1, err)
	}
	_, err = s.InsertAuditLog(model.AuditLog{
		ConnectionID: "c2", ConnectionAlias: "prod-ch", ConnectionType: "clickhouse", Source: "cli",
		Action: "sql", Command: "DROP TABLE orders", Status: "blocked", BlockReason: "blocked by guard rule",
	})
	mustNoErr(t, err)

	if logs, total, err := s.ListAuditLogs(model.AuditFilter{Status: "blocked"}); err != nil || total != 1 || len(logs) != 1 || logs[0].ConnectionAlias != "prod-ch" {
		t.Fatalf("unexpected blocked logs: total=%d logs=%+v err=%v", total, logs, err)
	}
	if logs, total, err := s.ListAuditLogs(model.AuditFilter{Source: "mcp", Keyword: "ls -la"}); err != nil || total != 1 || len(logs) != 1 || logs[0].OutputFull != "" {
		t.Fatalf("unexpected mcp logs: total=%d logs=%+v err=%v", total, logs, err)
	}
	if fullLog, err := s.GetAuditLog(id1); err != nil || fullLog.OutputFull != "total 16\ndrwxr-xr-x ..." {
		t.Fatalf("expected full output in GetAuditLog, got %+v err=%v", fullLog, err)
	}
	_, err = s.GetAuditLog(999999)
	mustErrIs(t, err, ErrNotFound)

	if def, err := s.GetSettings(); err != nil || !reflect.DeepEqual(def, model.DefaultGuardSettings()) {
		t.Fatalf("expected default settings, got %+v err=%v", def, err)
	}
	customSettings := model.GuardSettings{
		SSHDefaultTimeoutSec: 45, SSHMaxTimeoutSec: 600, SSHMaxOutputBytes: 64 * 1024,
		SQLMaxRows: 500, SQLMaxOutputBytes: 128 * 1024, IdleTimeoutMin: 60,
		DefaultApprovalPolicy: "read-only", ApprovalTimeoutSec: 90, ApprovalAutoFocus: false,
		Language: "zh-CN", Theme: "light", CustomGroups: []string{"DEV", "MINE"},
		ConnOrder: []string{"c1", "c2"}, ViewMode: "flat",
	}
	mustNoErr(t, s.SaveSettings(customSettings))
	if loaded, err := s.GetSettings(); err != nil || !reflect.DeepEqual(loaded, customSettings) {
		t.Fatalf("expected %+v, got %+v err=%v", customSettings, loaded, err)
	}
}
