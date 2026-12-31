package api

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/EiloPike/Tunno/internal/model"
	"golang.org/x/crypto/argon2"
)

const migrationEncryptedPrefix = "TUNNO-MIGRATION-V1:"

type transferConnectionItem struct {
	Alias        string                  `json:"alias"`
	Type         model.ConnectionType    `json:"type"`
	Env          string                  `json:"env"`
	AccessMode   model.AccessMode        `json:"access_mode"`
	Host         string                  `json:"host"`
	Port         int                     `json:"port"`
	Username     string                  `json:"username,omitempty"`
	DatabaseName string                  `json:"database_name,omitempty"`
	BastionAlias string                  `json:"bastion_alias,omitempty"`
	Options      map[string]any          `json:"options,omitempty"`
	Description  string                  `json:"description,omitempty"`
	Secret       *model.ConnectionSecret `json:"secret,omitempty"`
}

type transferGuardRuleItem struct {
	Scope       string `json:"scope"`
	TargetType  string `json:"target_type"`
	Pattern     string `json:"pattern"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

// TransferBundle is the portable JSON format for migrating Tunno configuration between machines.
type TransferBundle struct {
	Version         int                      `json:"version"`
	ExportedAt      time.Time                `json:"exported_at"`
	IncludesSecrets bool                     `json:"includes_secrets"`
	Connections     []transferConnectionItem `json:"connections"`
	CustomGroups    []string                 `json:"custom_groups,omitempty"`
	GuardRules      []transferGuardRuleItem  `json:"guard_rules,omitempty"`
	Settings        *model.GuardSettings     `json:"settings,omitempty"`
}

func transferGCM(passphrase string, salt []byte) (cipher.AEAD, error) {
	key := argon2.IDKey([]byte(passphrase), salt, 2, 32*1024, 2, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func encryptTransferPayload(plain []byte, passphrase string) (string, error) {
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return "", err
	}
	gcm, err := transferGCM(passphrase, salt)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, nonce, plain, nil)
	buf := append(append(append(make([]byte, 0, len(salt)+len(nonce)+len(ct)), salt...), nonce...), ct...)
	return migrationEncryptedPrefix + base64.StdEncoding.EncodeToString(buf), nil
}

func decryptTransferPayload(encoded string, passphrase string) ([]byte, error) {
	rawB64 := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(encoded), migrationEncryptedPrefix))
	raw, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil {
		return nil, fmt.Errorf("invalid encrypted migration text: %w", err)
	}
	if len(raw) < 16+12+16 {
		return nil, errors.New("encrypted migration text is truncated or corrupted")
	}
	gcm, err := transferGCM(passphrase, raw[:16])
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	plain, err := gcm.Open(nil, raw[16:16+ns], raw[16+ns:], nil)
	if err != nil {
		return nil, errors.New("wrong passphrase or corrupted migration text")
	}
	return plain, nil
}

func mergeGroups(lists ...[]string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, list := range lists {
		for _, g := range list {
			if g = strings.TrimSpace(g); g == "" {
				continue
			}
			if _, ok := seen[g]; !ok {
				seen[g] = struct{}{}
				out = append(out, g)
			}
		}
	}
	return out
}

// POST /api/transfer/export (Web UI only — strictly forbidden for cli/mcp).
func (h *Handler) handleTransferExport(w http.ResponseWriter, r *http.Request) {
	if sourceFromRequest(r) != "web" {
		writeError(w, http.StatusForbidden, "migration export is only available from the Web UI", "FORBIDDEN")
		return
	}
	if !h.requireStore(w) {
		return
	}
	var req struct {
		IncludeSecrets  *bool  `json:"include_secrets"`
		IncludeRules    *bool  `json:"include_rules"`
		IncludeSettings *bool  `json:"include_settings"`
		Passphrase      string `json:"passphrase"`
	}
	_ = decodeJSON(r, &req)

	includeSecrets := req.IncludeSecrets == nil || *req.IncludeSecrets
	includeRules := req.IncludeRules == nil || *req.IncludeRules
	includeSettings := req.IncludeSettings == nil || *req.IncludeSettings

	conns, err := h.deps.Store.ListConnections("", "")
	if err != nil {
		writeMappedError(w, err)
		return
	}
	idToAlias := make(map[string]string, len(conns))
	for _, c := range conns {
		idToAlias[c.ID] = c.Alias
	}
	items := make([]transferConnectionItem, 0, len(conns))
	for _, c := range conns {
		bastionAlias := c.BastionAlias
		if bastionAlias == "" && c.BastionID != "" {
			bastionAlias = idToAlias[c.BastionID]
		}
		item := transferConnectionItem{
			Alias: c.Alias, Type: c.Type, Env: string(c.Env), AccessMode: c.AccessMode,
			Host: c.Host, Port: c.Port, Username: c.Username, DatabaseName: c.DatabaseName,
			BastionAlias: bastionAlias, Options: c.Options, Description: c.Description,
		}
		if includeSecrets {
			cws, err := h.deps.Store.GetConnectionWithSecret(c.ID)
			if err != nil {
				writeMappedError(w, err)
				return
			}
			sec := cws.Secret
			item.Secret = &sec
		}
		items = append(items, item)
	}

	settings, _ := h.deps.Store.GetSettings()
	bundle := TransferBundle{
		Version: 1, ExportedAt: time.Now().UTC(), IncludesSecrets: includeSecrets,
		Connections: items, CustomGroups: settings.CustomGroups,
	}
	if includeRules {
		if rules, err := h.deps.Store.ListGuardRules(); err == nil {
			for _, rl := range rules {
				if !rl.IsBuiltin {
					bundle.GuardRules = append(bundle.GuardRules, transferGuardRuleItem{
						Scope: rl.Scope, TargetType: rl.TargetType, Pattern: rl.Pattern, Description: rl.Description, Enabled: rl.Enabled,
					})
				}
			}
		}
	}
	if includeSettings {
		sCopy := settings
		bundle.Settings = &sCopy
	}

	plainBytes, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), "INTERNAL_ERROR")
		return
	}
	encrypted, text := false, string(plainBytes)
	if pass := strings.TrimSpace(req.Passphrase); pass != "" {
		enc, err := encryptTransferPayload(plainBytes, pass)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error(), "INTERNAL_ERROR")
			return
		}
		text, encrypted = enc, true
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"text": text, "encrypted": encrypted, "connection_count": len(items),
		"rule_count": len(bundle.GuardRules), "group_count": len(bundle.CustomGroups), "includes_secrets": includeSecrets,
	})
}

// POST /api/transfer/import (Web UI only — strictly forbidden for cli/mcp).
func (h *Handler) handleTransferImport(w http.ResponseWriter, r *http.Request) {
	if sourceFromRequest(r) != "web" {
		writeError(w, http.StatusForbidden, "migration import is only available from the Web UI", "FORBIDDEN")
		return
	}
	if !h.requireStore(w) {
		return
	}
	var req struct {
		Text       string `json:"text"`
		Passphrase string `json:"passphrase"`
		Conflict   string `json:"conflict"` // "skip" (default) | "overwrite"
	}
	if !decodeBody(w, r, &req) {
		return
	}
	trimmed := strings.TrimSpace(req.Text)
	if trimmed == "" {
		writeError(w, http.StatusBadRequest, "migration text is required", "BAD_REQUEST")
		return
	}

	plain := []byte(trimmed)
	if strings.HasPrefix(trimmed, migrationEncryptedPrefix) {
		pass := strings.TrimSpace(req.Passphrase)
		if pass == "" {
			writeError(w, http.StatusBadRequest, "passphrase is required for encrypted migration text", "PASSPHRASE_REQUIRED")
			return
		}
		var err error
		if plain, err = decryptTransferPayload(trimmed, pass); err != nil {
			writeError(w, http.StatusUnauthorized, err.Error(), "INVALID_PASSPHRASE")
			return
		}
	}

	var bundle TransferBundle
	if err := json.Unmarshal(plain, &bundle); err != nil {
		writeError(w, http.StatusBadRequest, "invalid migration JSON: "+err.Error(), "BAD_REQUEST")
		return
	}

	overwrite := strings.ToLower(strings.TrimSpace(req.Conflict)) == "overwrite"
	existingConns, err := h.deps.Store.ListConnections("", "")
	if err != nil {
		writeMappedError(w, err)
		return
	}
	aliasToConn := make(map[string]model.Connection, len(existingConns))
	for _, c := range existingConns {
		aliasToConn[c.Alias] = c
	}

	createdCount, updatedCount, skippedCount := 0, 0, 0
	pendingBastions := make(map[string]string)

	// Pass 1: create or update connections without bastion_id first.
	for _, item := range bundle.Connections {
		alias := strings.TrimSpace(item.Alias)
		if alias == "" {
			continue
		}
		if item.BastionAlias != "" {
			pendingBastions[alias] = strings.TrimSpace(item.BastionAlias)
		}
		upsert := model.ConnectionUpsertRequest{
			Alias: alias, Type: item.Type, Env: model.EnvType(item.Env), AccessMode: item.AccessMode,
			Host: item.Host, Port: item.Port, Username: item.Username, DatabaseName: item.DatabaseName,
			Options: item.Options, Description: item.Description, Secret: item.Secret,
		}
		if upsert.Env == "" {
			upsert.Env = "默认"
		}
		if upsert.AccessMode == "" {
			upsert.AccessMode = model.AccessReadOnly
		}
		normalizeSQLiteRequest(&upsert)

		if existing, exists := aliasToConn[alias]; exists {
			if !overwrite {
				skippedCount++
				continue
			}
			upsert.BastionID = existing.BastionID
			updated, err := h.deps.Store.UpdateConnection(existing.ID, upsert)
			if err != nil {
				writeMappedError(w, err)
				return
			}
			aliasToConn[alias] = *updated
			updatedCount++
		} else {
			if upsert.Secret == nil {
				upsert.Secret = &model.ConnectionSecret{}
			}
			created, err := h.deps.Store.CreateConnection(upsert)
			if err != nil {
				writeMappedError(w, err)
				return
			}
			aliasToConn[alias] = *created
			createdCount++
		}
	}

	// Pass 2: resolve bastion_alias -> bastion_id.
	for alias, bastionAlias := range pendingBastions {
		conn, ok := aliasToConn[alias]
		bastion, bOk := aliasToConn[bastionAlias]
		if !ok || !bOk || conn.ID == bastion.ID || conn.BastionID == bastion.ID {
			continue
		}
		_, _ = h.deps.Store.UpdateConnection(conn.ID, model.ConnectionUpsertRequest{
			Alias: conn.Alias, Type: conn.Type, Env: conn.Env, AccessMode: conn.AccessMode,
			Host: conn.Host, Port: conn.Port, Username: conn.Username, DatabaseName: conn.DatabaseName,
			BastionID: bastion.ID, Options: conn.Options, Description: conn.Description,
		})
	}

	// Merge custom groups & optional settings.
	curSettings, _ := h.deps.Store.GetSettings()
	settingsChanged := false
	if bundle.Settings != nil {
		merged := *bundle.Settings
		merged.CustomGroups = mergeGroups(curSettings.CustomGroups, merged.CustomGroups, bundle.CustomGroups)
		curSettings, settingsChanged = merged, true
	} else if len(bundle.CustomGroups) > 0 {
		curSettings.CustomGroups = mergeGroups(curSettings.CustomGroups, bundle.CustomGroups)
		settingsChanged = true
	}
	if settingsChanged {
		_ = h.deps.Store.SaveSettings(curSettings)
	}

	// Import custom guard rules (dedup by target_type + pattern).
	importedRules := 0
	if len(bundle.GuardRules) > 0 {
		existingRules, _ := h.deps.Store.ListGuardRules()
		ruleSet := make(map[string]struct{}, len(existingRules))
		for _, rl := range existingRules {
			ruleSet[rl.TargetType+"|"+rl.Pattern] = struct{}{}
		}
		for _, rl := range bundle.GuardRules {
			if strings.TrimSpace(rl.Pattern) == "" || strings.TrimSpace(rl.TargetType) == "" {
				continue
			}
			key := rl.TargetType + "|" + rl.Pattern
			if _, exists := ruleSet[key]; exists {
				continue
			}
			scope := rl.Scope
			if scope == "" {
				scope = "global"
			}
			if _, err := h.deps.Store.CreateGuardRule(model.GuardRule{
				Scope: scope, TargetType: rl.TargetType, Pattern: rl.Pattern, Description: rl.Description, Enabled: rl.Enabled,
			}); err == nil {
				ruleSet[key] = struct{}{}
				importedRules++
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"created_connections": createdCount, "updated_connections": updatedCount,
		"skipped_connections": skippedCount, "imported_rules": importedRules, "settings_updated": settingsChanged,
	})
}
