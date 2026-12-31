package daemon

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/EiloPike/Tunno/internal/guard"
	"github.com/EiloPike/Tunno/internal/model"
	"github.com/EiloPike/Tunno/internal/vault"
)

func TestTransferExportImportRoundTrip(t *testing.T) {
	srcStore, err := vault.NewStore(t.TempDir(), vault.WithMemoryKeyring())
	if err != nil {
		t.Fatalf("new src store: %v", err)
	}
	defer srcStore.Close()

	bastion, err := srcStore.CreateConnection(model.ConnectionUpsertRequest{
		Alias: "jump-1", Type: model.ConnSSH, Env: "DEV", AccessMode: model.AccessReadWrite,
		Host: "10.0.0.1", Port: 22, Username: "ops", Secret: &model.ConnectionSecret{Password: "bastion-pass"},
	})
	if err != nil {
		t.Fatalf("create bastion: %v", err)
	}
	if _, err := srcStore.CreateConnection(model.ConnectionUpsertRequest{
		Alias: "app-db", Type: model.ConnMySQL, Env: "DEV", AccessMode: model.AccessReadOnly,
		Host: "10.0.0.2", Port: 3306, Username: "readonly", BastionID: bastion.ID,
		Options: map[string]any{"dialect": "tidb"}, Secret: &model.ConnectionSecret{Password: "db-secret"},
	}); err != nil {
		t.Fatalf("create app-db: %v", err)
	}
	s, _ := srcStore.GetSettings()
	s.CustomGroups = []string{"DEV", "MINE"}
	_ = srcStore.SaveSettings(s)
	_, _ = srcStore.CreateGuardRule(model.GuardRule{Scope: "global", TargetType: "ssh", Pattern: "custom-danger-cmd", Description: "test rule", Enabled: true})

	srcSrv, err := NewServer(ServerConfig{Store: srcStore, Guard: guard.NewChecker(), Token: "test-token"})
	if err != nil {
		t.Fatalf("new src server: %v", err)
	}
	srcHandler := srcSrv.Handler()

	// 1. CLI source must be forbidden from exporting
	if rec := doReq(t, srcHandler, http.MethodPost, "/api/transfer/export", map[string]any{}, map[string]string{"X-Source": "cli"}); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cli export, got %d", rec.Code)
	}

	// 2. Web UI encrypted export
	recExp := doReq(t, srcHandler, http.MethodPost, "/api/transfer/export", map[string]any{
		"include_secrets": true, "include_rules": true, "include_settings": true, "passphrase": "migrate-pass",
	}, map[string]string{"X-Source": "web"})
	if recExp.Code != http.StatusOK {
		t.Fatalf("export failed: %d %s", recExp.Code, recExp.Body.String())
	}
	var expResp struct {
		Text            string `json:"text"`
		Encrypted       bool   `json:"encrypted"`
		ConnectionCount int    `json:"connection_count"`
	}
	if err := json.Unmarshal(recExp.Body.Bytes(), &expResp); err != nil || !expResp.Encrypted || !strings.HasPrefix(expResp.Text, "TUNNO-MIGRATION-V1:") || expResp.ConnectionCount != 2 {
		t.Fatalf("unexpected export response: err=%v resp=%+v", err, expResp)
	}

	// 3. Import into fresh destination store
	dstStore, err := vault.NewStore(t.TempDir(), vault.WithMemoryKeyring())
	if err != nil {
		t.Fatalf("new dst store: %v", err)
	}
	defer dstStore.Close()
	dstSrv, err := NewServer(ServerConfig{Store: dstStore, Guard: guard.NewChecker(), Token: "test-token"})
	if err != nil {
		t.Fatalf("new dst server: %v", err)
	}
	dstHandler := dstSrv.Handler()

	// Wrong passphrase fails with 401
	if rec := doReq(t, dstHandler, http.MethodPost, "/api/transfer/import", map[string]any{"text": expResp.Text, "passphrase": "wrong"}, map[string]string{"X-Source": "web"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong passphrase, got %d", rec.Code)
	}

	// Correct passphrase imports everything and remaps bastion_id
	if rec := doReq(t, dstHandler, http.MethodPost, "/api/transfer/import", map[string]any{"text": expResp.Text, "passphrase": "migrate-pass", "conflict": "skip"}, map[string]string{"X-Source": "web"}); rec.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", rec.Code, rec.Body.String())
	}
	importedDB, err := dstStore.GetConnectionWithSecret("app-db")
	if err != nil {
		t.Fatalf("get imported app-db: %v", err)
	}
	importedJump, err := dstStore.GetConnectionWithSecret("jump-1")
	if err != nil {
		t.Fatalf("get imported jump-1: %v", err)
	}
	if importedDB.Secret.Password != "db-secret" || importedDB.BastionID != importedJump.ID {
		t.Fatalf("unexpected imported db: pass=%q bastion=%q want=%q", importedDB.Secret.Password, importedDB.BastionID, importedJump.ID)
	}
}
