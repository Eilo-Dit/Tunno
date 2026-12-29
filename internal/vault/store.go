package vault

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"

	"github.com/Eilo-Dit/Tunno/internal/guard"
	"github.com/Eilo-Dit/Tunno/internal/model"
)

var _ model.Store = (*SQLiteStore)(nil)

var (
	ErrNotFound         = errors.New("not found")
	ErrVaultLocked      = errors.New("vault is locked")
	ErrInvalidBastion   = errors.New("invalid bastion")
	ErrDuplicateAlias   = errors.New("duplicate alias")
	ErrInvalidPassword  = errors.New("invalid master password")
	ErrMasterKeyMissing = errors.New("master key missing while encrypted connections exist")
)

const (
	maxBastionDepth              = 5
	maxOutputPreviewBytes        = 4 * 1024
	settingMasterPasswordEnabled = "vault.master_password_enabled"
	settingMasterPasswordSalt    = "vault.master_password_salt"
	settingEncryptedDEK          = "vault.encrypted_dek"
	settingBuiltinsSeeded        = "guard.builtins_seeded"
	settingGuardSettings         = "guard.settings"

	connSelectCols = `c.id, c.alias, c.type, c.env, c.access_mode, c.host, c.port, c.username, c.database_name, c.bastion_id, COALESCE(b.alias, ''), c.options_json, %s, c.description, c.created_at, c.updated_at`
	connFromClause = `FROM connections c LEFT JOIN connections b ON c.bastion_id = b.id`
	ruleSelectCols = `id, scope, target_type, pattern, description, enabled, is_builtin, created_at`
	auditBaseCols  = `id, connection_id, connection_alias, connection_type, source, action, command, status, block_reason, exit_code, duration_ms, output_preview`
	auditTailCols  = `caller_app, caller_path, caller_cwd, approval_status, created_at`
)

type Option func(*storeConfig)
type storeConfig struct{ keyProvider keyProvider }

func WithMemoryKeyring() Option        { return func(c *storeConfig) { c.keyProvider = newMemoryKeyProvider() } }
func WithKeyFile(dataDir string) Option { return func(c *storeConfig) { c.keyProvider = newFileKeyProvider(dataDir) } }

type SQLiteStore struct {
	db                 *sql.DB
	keys               keyProvider
	mu                 sync.RWMutex
	dek                []byte
	locked             bool
	masterPasswordMode bool
}

func NewStore(dataDir string, opts ...Option) (*SQLiteStore, error) {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	cfg := &storeConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	if cfg.keyProvider == nil {
		cfg.keyProvider = newOSKeyringProvider(dataDir)
	}
	db, err := sql.Open("sqlite", filepath.Join(dataDir, "tunno.db"))
	if err != nil {
		return nil, fmt.Errorf("open sqlite db: %w", err)
	}
	db.SetMaxOpenConns(1)
	for _, p := range []string{"PRAGMA journal_mode=WAL;", "PRAGMA busy_timeout=5000;", "PRAGMA foreign_keys=ON;"} {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("exec %s: %w", p, err)
		}
	}
	s := &SQLiteStore{db: db, keys: cfg.keyProvider}
	for _, step := range []struct {
		name string
		fn   func() error
	}{
		{"migrate schema", s.migrate},
		{"seed builtin guard rules", s.seedBuiltinRules},
		{"init vault keys", s.initKeys},
	} {
		if err := step.fn(); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("%s: %w", step.name, err)
		}
	}
	_ = s.pruneAuditLogs()
	return s, nil
}

func (s *SQLiteStore) Close() error {
	s.mu.Lock()
	zeroBytes(s.dek)
	s.dek, s.locked = nil, true
	s.mu.Unlock()
	return s.db.Close()
}

func (s *SQLiteStore) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS connections (id TEXT PRIMARY KEY, alias TEXT UNIQUE NOT NULL, type TEXT NOT NULL, env TEXT NOT NULL DEFAULT 'dev', access_mode TEXT NOT NULL DEFAULT 'read-only', host TEXT NOT NULL, port INTEGER NOT NULL, username TEXT DEFAULT '', database_name TEXT DEFAULT '', bastion_id TEXT DEFAULT '', options_json TEXT DEFAULT '{}', encrypted_secret BLOB NOT NULL, description TEXT DEFAULT '', created_at DATETIME DEFAULT CURRENT_TIMESTAMP, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE IF NOT EXISTS guard_rules (id TEXT PRIMARY KEY, scope TEXT NOT NULL DEFAULT 'global', target_type TEXT NOT NULL, pattern TEXT NOT NULL, description TEXT DEFAULT '', enabled INTEGER NOT NULL DEFAULT 1, is_builtin INTEGER NOT NULL DEFAULT 0, created_at DATETIME DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE IF NOT EXISTS audit_logs (id INTEGER PRIMARY KEY AUTOINCREMENT, connection_id TEXT NOT NULL, connection_alias TEXT NOT NULL, connection_type TEXT NOT NULL, source TEXT NOT NULL, action TEXT NOT NULL, command TEXT NOT NULL, status TEXT NOT NULL, block_reason TEXT DEFAULT '', exit_code INTEGER DEFAULT 0, duration_ms INTEGER DEFAULT 0, output_preview TEXT DEFAULT '', output_full TEXT DEFAULT '', caller_app TEXT DEFAULT '', caller_path TEXT DEFAULT '', caller_cwd TEXT DEFAULT '', approval_status TEXT DEFAULT '', created_at DATETIME DEFAULT CURRENT_TIMESTAMP);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_alias ON audit_logs(connection_alias);
CREATE INDEX IF NOT EXISTS idx_audit_logs_status ON audit_logs(status);
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP);`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}
	for _, col := range []string{"caller_app", "caller_path", "caller_cwd", "approval_status"} {
		if _, err := s.db.Exec(`ALTER TABLE audit_logs ADD COLUMN ` + col + ` TEXT DEFAULT ''`); err != nil &&
			!strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) seedBuiltinRules() error {
	if val, ok, err := s.getSettingRaw(settingBuiltinsSeeded); err != nil || (ok && val == "1") {
		return err
	}
	return s.withTx(func(tx *sql.Tx) error {
		stmt, err := tx.Prepare(`INSERT OR IGNORE INTO guard_rules (id, scope, target_type, pattern, description, enabled, is_builtin) VALUES (?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range guard.BuiltinRules() {
			if _, err := stmt.Exec(r.ID, r.Scope, r.TargetType, r.Pattern, r.Description, boolToInt(r.Enabled), boolToInt(r.IsBuiltin)); err != nil {
				return err
			}
		}
		return upsertSetting(tx, settingBuiltinsSeeded, "1")
	})
}

func (s *SQLiteStore) initKeys() error {
	enabled, ok, err := s.getSettingRaw(settingMasterPasswordEnabled)
	if err != nil {
		return err
	}
	if ok && enabled == "true" {
		s.mu.Lock()
		s.masterPasswordMode, s.locked, s.dek = true, true, nil
		s.mu.Unlock()
		return nil
	}
	dek, err := s.keys.Get()
	if errors.Is(err, errKeyNotFound) {
		var connCount int
		if qerr := s.db.QueryRow(`SELECT COUNT(*) FROM connections`).Scan(&connCount); qerr != nil {
			return fmt.Errorf("check existing connections: %w", qerr)
		}
		if connCount > 0 {
			return fmt.Errorf("%w: found %d saved connection(s) in database but master.key is missing; restore master.key or delete tunno.db to reset", ErrMasterKeyMissing, connCount)
		}
		if dek, err = generateRandomBytes(masterKeySize); err != nil {
			return err
		}
		if err := s.keys.Set(dek); err != nil {
			return fmt.Errorf("store new master key: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("load master key: %w", err)
	}
	s.mu.Lock()
	s.dek, s.locked, s.masterPasswordMode = dek, false, false
	s.mu.Unlock()
	return nil
}

func (s *SQLiteStore) VaultStatus() model.VaultStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.masterPasswordMode {
		return model.VaultStatus{Mode: "master_password", Locked: s.locked}
	}
	return model.VaultStatus{Mode: s.keys.Mode(), KeyWarning: s.keys.Warning()}
}

func (s *SQLiteStore) EnableMasterPassword(password string) error {
	if password == "" {
		return errors.New("master password cannot be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked || len(s.dek) != masterKeySize {
		return ErrVaultLocked
	}
	salt, err := generateRandomBytes(argonSaltSize)
	if err != nil {
		return err
	}
	kek := DeriveKEK(password, salt)
	defer zeroBytes(kek)
	encDEK, err := Encrypt(kek, s.dek)
	if err != nil {
		return fmt.Errorf("encrypt DEK: %w", err)
	}
	if err := s.withTx(func(tx *sql.Tx) error {
		for k, v := range map[string]string{
			settingMasterPasswordSalt:    base64.StdEncoding.EncodeToString(salt),
			settingEncryptedDEK:          base64.StdEncoding.EncodeToString(encDEK),
			settingMasterPasswordEnabled: "true",
		} {
			if err := upsertSetting(tx, k, v); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	_ = s.keys.Delete()
	s.masterPasswordMode = true
	return nil
}

func (s *SQLiteStore) Lock() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.masterPasswordMode {
		return errors.New("master password is not enabled; cannot lock vault")
	}
	zeroBytes(s.dek)
	s.dek, s.locked = nil, true
	return nil
}

func (s *SQLiteStore) Unlock(password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.masterPasswordMode {
		return nil
	}
	dek, err := s.decryptDEKWithPassword(password)
	if err != nil {
		return err
	}
	zeroBytes(s.dek)
	s.dek, s.locked = dek, false
	return nil
}

func (s *SQLiteStore) DisableMasterPassword(password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.masterPasswordMode {
		return nil
	}
	dek, err := s.decryptDEKWithPassword(password)
	if err != nil {
		return err
	}
	if err := s.keys.Set(dek); err != nil {
		zeroBytes(dek)
		return fmt.Errorf("store DEK back to keyring: %w", err)
	}
	if err := s.withTx(func(tx *sql.Tx) error {
		for _, k := range []string{settingMasterPasswordEnabled, settingMasterPasswordSalt, settingEncryptedDEK} {
			if _, err := tx.Exec(`DELETE FROM settings WHERE key = ?`, k); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		zeroBytes(dek)
		return err
	}
	zeroBytes(s.dek)
	s.dek, s.locked, s.masterPasswordMode = dek, false, false
	return nil
}

func (s *SQLiteStore) decryptDEKWithPassword(password string) ([]byte, error) {
	decodeSetting := func(key, label string) ([]byte, error) {
		raw, ok, err := s.getSettingRaw(key)
		if err != nil || !ok {
			return nil, fmt.Errorf("%s not found", label)
		}
		return base64.StdEncoding.DecodeString(raw)
	}
	salt, err := decodeSetting(settingMasterPasswordSalt, "master password salt")
	if err != nil {
		return nil, err
	}
	encDEK, err := decodeSetting(settingEncryptedDEK, "encrypted DEK")
	if err != nil {
		return nil, err
	}
	kek := DeriveKEK(password, salt)
	defer zeroBytes(kek)
	dek, err := Decrypt(kek, encDEK)
	if err != nil || len(dek) != masterKeySize {
		return nil, ErrInvalidPassword
	}
	return dek, nil
}

func (s *SQLiteStore) getDEKCopy() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.locked || len(s.dek) != masterKeySize {
		return nil, ErrVaultLocked
	}
	return append([]byte(nil), s.dek...), nil
}

// ---------------- Connections CRUD ----------------

func connSelectQuery(secretExpr, whereClause string) string {
	return fmt.Sprintf("SELECT "+connSelectCols+" "+connFromClause+" "+whereClause, secretExpr)
}

func (s *SQLiteStore) ListConnections(typeFilter, envFilter string) ([]model.Connection, error) {
	var conds []string
	var args []any
	if typeFilter != "" {
		conds, args = append(conds, "c.type = ?"), append(args, typeFilter)
	}
	if envFilter != "" {
		conds, args = append(conds, "c.env = ?"), append(args, envFilter)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	q := connSelectQuery("length(c.encrypted_secret) > 0", where+" ORDER BY c.created_at DESC, c.alias ASC")
	return queryList(s.db, q, args, func(sc rowScanner) (model.Connection, error) { return scanConnection(sc, nil) })
}

func (s *SQLiteStore) GetConnection(idOrAlias string) (*model.Connection, error) {
	q := connSelectQuery("length(c.encrypted_secret) > 0", "WHERE c.id = ? OR c.alias = ? LIMIT 1")
	conn, err := scanConnection(s.db.QueryRow(q, idOrAlias, idOrAlias), nil)
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &conn, nil
}

func (s *SQLiteStore) GetConnectionWithSecret(idOrAlias string) (*model.ConnectionWithSecret, error) {
	dek, err := s.getDEKCopy()
	if err != nil {
		return nil, err
	}
	defer zeroBytes(dek)

	var encSecret []byte
	q := connSelectQuery("c.encrypted_secret", "WHERE c.id = ? OR c.alias = ? LIMIT 1")
	conn, err := scanConnection(s.db.QueryRow(q, idOrAlias, idOrAlias), &encSecret)
	if err != nil {
		return nil, mapNoRows(err)
	}
	var secret model.ConnectionSecret
	if len(encSecret) > 0 {
		plain, err := Decrypt(dek, encSecret)
		if err != nil {
			return nil, fmt.Errorf("decrypt connection secret: %w", err)
		}
		defer zeroBytes(plain)
		if err := json.Unmarshal(plain, &secret); err != nil {
			return nil, fmt.Errorf("unmarshal connection secret: %w", err)
		}
	}
	return &model.ConnectionWithSecret{Connection: conn, Secret: secret}, nil
}

func (s *SQLiteStore) CreateConnection(req model.ConnectionUpsertRequest) (*model.Connection, error) {
	return s.upsertConnection("", req)
}

func (s *SQLiteStore) UpdateConnection(idOrAlias string, req model.ConnectionUpsertRequest) (*model.Connection, error) {
	return s.upsertConnection(idOrAlias, req)
}

func (s *SQLiteStore) upsertConnection(idOrAlias string, req model.ConnectionUpsertRequest) (*model.Connection, error) {
	dek, err := s.getDEKCopy()
	if err != nil {
		return nil, err
	}
	defer zeroBytes(dek)

	isUpdate := idOrAlias != ""
	var id string
	var existingSecret []byte
	if isUpdate {
		if err := s.db.QueryRow(`SELECT id, encrypted_secret FROM connections WHERE id = ? OR alias = ? LIMIT 1`, idOrAlias, idOrAlias).
			Scan(&id, &existingSecret); err != nil {
			return nil, mapNoRows(err)
		}
	} else {
		id = uuid.NewString()
	}

	req, err = normalizeAndValidateUpsert(req)
	if err != nil {
		return nil, err
	}
	if isUpdate && req.Type != model.ConnSSH {
		var childCount int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM connections WHERE bastion_id = ?`, id).Scan(&childCount); err != nil {
			return nil, err
		}
		if childCount > 0 {
			return nil, fmt.Errorf("%w: connection is referenced as a bastion and must remain type ssh", ErrInvalidBastion)
		}
	}
	if req.BastionID != "" {
		if err := s.validateBastion(id, req.BastionID); err != nil {
			return nil, err
		}
	}

	encSecret := existingSecret
	if !isUpdate || req.Secret != nil {
		if encSecret, err = encryptSecret(dek, req.Secret); err != nil {
			return nil, err
		}
	}
	optsJSON := marshalOptions(req.Options)
	if isUpdate {
		_, err = s.db.Exec(`UPDATE connections SET alias=?, type=?, env=?, access_mode=?, host=?, port=?, username=?, database_name=?, bastion_id=?, options_json=?, encrypted_secret=?, description=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`,
			req.Alias, req.Type, req.Env, req.AccessMode, req.Host, req.Port, req.Username, req.DatabaseName, req.BastionID, optsJSON, encSecret, req.Description, id)
	} else {
		_, err = s.db.Exec(`INSERT INTO connections (id, alias, type, env, access_mode, host, port, username, database_name, bastion_id, options_json, encrypted_secret, description) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, req.Alias, req.Type, req.Env, req.AccessMode, req.Host, req.Port, req.Username, req.DatabaseName, req.BastionID, optsJSON, encSecret, req.Description)
	}
	if err != nil {
		if isUniqueConstraintErr(err) {
			return nil, ErrDuplicateAlias
		}
		return nil, err
	}
	return s.GetConnection(id)
}

func (s *SQLiteStore) UpdateAccessMode(idOrAlias string, mode model.AccessMode) (*model.Connection, error) {
	if mode != model.AccessReadOnly && mode != model.AccessReadWrite {
		return nil, fmt.Errorf("invalid access mode %q", mode)
	}
	if err := execExpectRow(s.db, `UPDATE connections SET access_mode = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? OR alias = ?`, mode, idOrAlias, idOrAlias); err != nil {
		return nil, err
	}
	return s.GetConnection(idOrAlias)
}

func (s *SQLiteStore) DeleteConnection(idOrAlias string) error {
	var id string
	if err := s.db.QueryRow(`SELECT id FROM connections WHERE id = ? OR alias = ? LIMIT 1`, idOrAlias, idOrAlias).Scan(&id); err != nil {
		return mapNoRows(err)
	}
	return s.withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE connections SET bastion_id = '' WHERE bastion_id = ?`, id); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM connections WHERE id = ?`, id)
		return err
	})
}

func (s *SQLiteStore) validateBastion(selfID, bastionID string) error {
	if bastionID == selfID {
		return fmt.Errorf("%w: connection cannot reference itself as bastion", ErrInvalidBastion)
	}
	type node struct {
		connType  model.ConnectionType
		bastionID string
	}
	rows, err := s.db.Query(`SELECT id, type, bastion_id FROM connections`)
	if err != nil {
		return err
	}
	defer rows.Close()
	graph, children := make(map[string]node), make(map[string][]string)
	for rows.Next() {
		var id, ctype, bid string
		if err := rows.Scan(&id, &ctype, &bid); err != nil {
			return err
		}
		graph[id] = node{model.ConnectionType(ctype), bid}
		if bid != "" && id != selfID {
			children[bid] = append(children[bid], id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	target, ok := graph[bastionID]
	if !ok {
		return fmt.Errorf("%w: bastion %q does not exist", ErrInvalidBastion, bastionID)
	}
	if target.connType != model.ConnSSH {
		return fmt.Errorf("%w: bastion %q must be of type ssh (got %q)", ErrInvalidBastion, bastionID, target.connType)
	}
	ancestorDepth, visited := 0, map[string]bool{selfID: true}
	for curr := bastionID; curr != ""; {
		if visited[curr] {
			return fmt.Errorf("%w: cycle detected in bastion chain", ErrInvalidBastion)
		}
		visited[curr] = true
		ancestorDepth++
		if ancestorDepth > maxBastionDepth {
			return fmt.Errorf("%w: bastion chain exceeds maximum depth of %d", ErrInvalidBastion, maxBastionDepth)
		}
		n, exists := graph[curr]
		if !exists {
			break
		}
		curr = n.bastionID
	}
	if ancestorDepth+maxDescendantDepth(selfID, children, map[string]bool{}) > maxBastionDepth {
		return fmt.Errorf("%w: bastion chain for dependent connections exceeds maximum depth of %d", ErrInvalidBastion, maxBastionDepth)
	}
	return nil
}

func maxDescendantDepth(id string, children map[string][]string, seen map[string]bool) int {
	if seen[id] {
		return 0
	}
	seen[id] = true
	best := 0
	for _, ch := range children[id] {
		best = max(best, 1+maxDescendantDepth(ch, children, seen))
	}
	return best
}

// ---------------- Guard Rules CRUD ----------------

func (s *SQLiteStore) ListGuardRules() ([]model.GuardRule, error) {
	return queryList(s.db, `SELECT `+ruleSelectCols+` FROM guard_rules ORDER BY is_builtin DESC, created_at ASC, id ASC`, nil, scanGuardRule)
}

func (s *SQLiteStore) CreateGuardRule(rule model.GuardRule) (*model.GuardRule, error) {
	if err := validateRegexPattern(rule.Pattern); err != nil {
		return nil, err
	}
	if rule.ID == "" {
		rule.ID = uuid.NewString()
	}
	if rule.Scope == "" {
		rule.Scope = "global"
	}
	if rule.TargetType == "" {
		rule.TargetType = "all"
	}
	if _, err := s.db.Exec(
		`INSERT INTO guard_rules (id, scope, target_type, pattern, description, enabled, is_builtin) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		rule.ID, rule.Scope, rule.TargetType, rule.Pattern, rule.Description, boolToInt(rule.Enabled), boolToInt(rule.IsBuiltin),
	); err != nil {
		return nil, err
	}
	return s.getGuardRule(rule.ID)
}

func (s *SQLiteStore) UpdateGuardRule(id string, enabled *bool, pattern *string, description *string) (*model.GuardRule, error) {
	existing, err := s.getGuardRule(id)
	if err != nil {
		return nil, err
	}
	if enabled != nil {
		existing.Enabled = *enabled
	}
	if pattern != nil {
		if err := validateRegexPattern(*pattern); err != nil {
			return nil, err
		}
		existing.Pattern = *pattern
	}
	if description != nil {
		existing.Description = *description
	}
	if _, err := s.db.Exec(`UPDATE guard_rules SET enabled = ?, pattern = ?, description = ? WHERE id = ?`,
		boolToInt(existing.Enabled), existing.Pattern, existing.Description, id); err != nil {
		return nil, err
	}
	return s.getGuardRule(id)
}

func (s *SQLiteStore) DeleteGuardRule(id string) error {
	return execExpectRow(s.db, `DELETE FROM guard_rules WHERE id = ?`, id)
}

func (s *SQLiteStore) getGuardRule(id string) (*model.GuardRule, error) {
	r, err := scanGuardRule(s.db.QueryRow(`SELECT `+ruleSelectCols+` FROM guard_rules WHERE id = ?`, id))
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &r, nil
}

// ---------------- Audit Logs & Settings ----------------

func (s *SQLiteStore) InsertAuditLog(log model.AuditLog) (int64, error) {
	preview := log.OutputPreview
	if len(preview) > maxOutputPreviewBytes {
		preview = preview[:maxOutputPreviewBytes]
	}
	res, err := s.db.Exec(`INSERT INTO audit_logs (connection_id, connection_alias, connection_type, source, action, command, status, block_reason, exit_code, duration_ms, output_preview, output_full, caller_app, caller_path, caller_cwd, approval_status) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		log.ConnectionID, log.ConnectionAlias, log.ConnectionType, log.Source, log.Action,
		log.Command, log.Status, log.BlockReason, log.ExitCode, log.DurationMs,
		preview, log.OutputFull, log.CallerApp, log.CallerPath, log.CallerCwd, log.ApprovalStatus)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *SQLiteStore) ListAuditLogs(filter model.AuditFilter) ([]model.AuditLog, int, error) {
	var where []string
	var args []any
	for _, f := range []struct{ col, val string }{
		{"connection_alias", filter.ConnectionAlias}, {"status", filter.Status},
		{"source", filter.Source}, {"caller_app", filter.CallerApp},
	} {
		if f.val != "" {
			where, args = append(where, f.col+" = ?"), append(args, f.val)
		}
	}
	if filter.Keyword != "" {
		kw := "%" + filter.Keyword + "%"
		where = append(where, "(command LIKE ? OR connection_alias LIKE ? OR block_reason LIKE ? OR output_preview LIKE ? OR caller_app LIKE ? OR caller_path LIKE ?)")
		args = append(args, kw, kw, kw, kw, kw, kw)
	}
	whereClause := ""
	if len(where) > 0 {
		whereClause = "WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM audit_logs "+whereClause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := filter.Limit, max(0, filter.Offset)
	if limit <= 0 {
		limit = 50
	}
	q := fmt.Sprintf("SELECT %s, %s FROM audit_logs %s ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", auditBaseCols, auditTailCols, whereClause)
	logs, err := queryList(s.db, q, append(append([]any{}, args...), limit, offset), func(sc rowScanner) (model.AuditLog, error) {
		return scanAuditLog(sc, false)
	})
	return logs, total, err
}

func (s *SQLiteStore) GetAuditLog(id int64) (*model.AuditLog, error) {
	q := fmt.Sprintf("SELECT %s, output_full, %s FROM audit_logs WHERE id = ?", auditBaseCols, auditTailCols)
	l, err := scanAuditLog(s.db.QueryRow(q, id), true)
	if err != nil {
		return nil, mapNoRows(err)
	}
	return &l, nil
}

func (s *SQLiteStore) GetSettings() (model.GuardSettings, error) {
	defaults := model.DefaultGuardSettings()
	raw, ok, err := s.getSettingRaw(settingGuardSettings)
	if err != nil || !ok {
		return defaults, err
	}
	if err := json.Unmarshal([]byte(raw), &defaults); err != nil {
		return model.DefaultGuardSettings(), fmt.Errorf("unmarshal guard settings: %w", err)
	}
	return defaults, nil
}

func (s *SQLiteStore) SaveSettings(settings model.GuardSettings) error {
	if settings.AuditRetentionDays < 0 {
		settings.AuditRetentionDays = 0
	}
	b, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	if err := upsertSetting(s.db, settingGuardSettings, string(b)); err != nil {
		return err
	}
	if settings.AuditRetentionDays > 0 {
		_ = s.pruneAuditLogs()
	}
	return nil
}

func (s *SQLiteStore) pruneAuditLogs() error {
	st, err := s.GetSettings()
	if err != nil || st.AuditRetentionDays <= 0 {
		return nil
	}
	res, err := s.db.Exec(
		`DELETE FROM audit_logs WHERE created_at < datetime('now', ?)`,
		fmt.Sprintf("-%d days", st.AuditRetentionDays),
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		_, _ = s.db.Exec(`VACUUM;`)
	}
	return nil
}

// ---------------- Internal Helpers ----------------

type sqlExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}
type rowScanner interface{ Scan(dest ...any) error }

func queryList[T any](db *sql.DB, query string, args []any, scan func(rowScanner) (T, error)) ([]T, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]T, 0)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func execExpectRow(db *sql.DB, query string, args ...any) error {
	res, err := db.Exec(query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLiteStore) withTx(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLiteStore) getSettingRaw(key string) (string, bool, error) {
	var val string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return val, err == nil, err
}

func upsertSetting(exec sqlExecer, key, value string) error {
	_, err := exec.Exec(`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP) ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`, key, value)
	return err
}

func mapNoRows(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func scanConnection(sc rowScanner, encSecret *[]byte) (model.Connection, error) {
	var conn model.Connection
	var optsJSON, createdAt, updatedAt string
	var hasSecretInt int
	secretDest := any(&hasSecretInt)
	if encSecret != nil {
		secretDest = encSecret
	}
	if err := sc.Scan(
		&conn.ID, &conn.Alias, &conn.Type, &conn.Env, &conn.AccessMode, &conn.Host, &conn.Port,
		&conn.Username, &conn.DatabaseName, &conn.BastionID, &conn.BastionAlias,
		&optsJSON, secretDest, &conn.Description, &createdAt, &updatedAt,
	); err != nil {
		return conn, err
	}
	conn.Options = unmarshalOptions(optsJSON)
	if encSecret != nil {
		conn.HasSecret = len(*encSecret) > 0
	} else {
		conn.HasSecret = hasSecretInt != 0
	}
	conn.CreatedAt, conn.UpdatedAt = parseSQLiteTime(createdAt), parseSQLiteTime(updatedAt)
	return conn, nil
}

func scanGuardRule(sc rowScanner) (model.GuardRule, error) {
	var r model.GuardRule
	var enabledInt, builtinInt int
	var createdAt string
	if err := sc.Scan(&r.ID, &r.Scope, &r.TargetType, &r.Pattern, &r.Description, &enabledInt, &builtinInt, &createdAt); err != nil {
		return r, err
	}
	r.Enabled, r.IsBuiltin, r.CreatedAt = enabledInt != 0, builtinInt != 0, parseSQLiteTime(createdAt)
	return r, nil
}

func scanAuditLog(sc rowScanner, withFull bool) (model.AuditLog, error) {
	var l model.AuditLog
	var createdAt string
	dest := []any{
		&l.ID, &l.ConnectionID, &l.ConnectionAlias, &l.ConnectionType, &l.Source, &l.Action,
		&l.Command, &l.Status, &l.BlockReason, &l.ExitCode, &l.DurationMs, &l.OutputPreview,
	}
	if withFull {
		dest = append(dest, &l.OutputFull)
	}
	dest = append(dest, &l.CallerApp, &l.CallerPath, &l.CallerCwd, &l.ApprovalStatus, &createdAt)
	if err := sc.Scan(dest...); err != nil {
		return l, err
	}
	l.CreatedAt = parseSQLiteTime(createdAt)
	return l, nil
}

func validateRegexPattern(pattern string) error {
	if pattern == "" {
		return errors.New("guard rule pattern is required")
	}
	if _, err := regexp.Compile(pattern); err != nil {
		return fmt.Errorf("invalid regex pattern: %w", err)
	}
	return nil
}

func normalizeAndValidateUpsert(req model.ConnectionUpsertRequest) (model.ConnectionUpsertRequest, error) {
	req.Alias, req.Host, req.DatabaseName = strings.TrimSpace(req.Alias), strings.TrimSpace(req.Host), strings.TrimSpace(req.DatabaseName)
	if req.Type == model.ConnSQLite && req.Host == "" {
		req.Host = "local"
	}
	if req.Env = model.EnvType(strings.TrimSpace(string(req.Env))); req.Env == "" {
		req.Env = model.EnvDev
	}
	if req.AccessMode == "" {
		req.AccessMode = model.AccessReadOnly
	}
	switch {
	case req.Alias == "":
		return req, errors.New("connection alias is required")
	case req.Type == "":
		return req, errors.New("connection type is required")
	case req.Host == "":
		return req, errors.New("connection host is required")
	}
	return req, nil
}

func encryptSecret(dek []byte, secret *model.ConnectionSecret) ([]byte, error) {
	if secret == nil || *secret == (model.ConnectionSecret{}) {
		return []byte{}, nil
	}
	plain, err := json.Marshal(secret)
	if err != nil {
		return nil, fmt.Errorf("marshal secret: %w", err)
	}
	defer zeroBytes(plain)
	return Encrypt(dek, plain)
}

func marshalOptions(opts map[string]any) string {
	if b, err := json.Marshal(opts); len(opts) > 0 && err == nil {
		return string(b)
	}
	return "{}"
}

func unmarshalOptions(raw string) map[string]any {
	out := make(map[string]any)
	if raw != "" && raw != "{}" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

func parseSQLiteTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05Z"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isUniqueConstraintErr(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "UNIQUE constraint failed") || strings.Contains(err.Error(), "constraint failed: UNIQUE"))
}
