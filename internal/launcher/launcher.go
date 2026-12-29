package launcher

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

type LaunchResult struct {
	Mode    string // "app" or "browser"
	Browser string // path or command used
	Note    string // optional hint
}

func Open(url, dataDir string) (*LaunchResult, error) {
	profileDir := ""
	if dataDir != "" {
		profileDir = filepath.Join(dataDir, "ui-profile")
		_ = os.MkdirAll(profileDir, 0o700)
		disableChromiumPasswordManager(profileDir)
	}
	return openPlatform(url, profileDir)
}

func disableChromiumPasswordManager(profileDir string) {
	defaultDir := filepath.Join(profileDir, "Default")
	if os.MkdirAll(defaultDir, 0o700) != nil {
		return
	}
	prefsPath := filepath.Join(defaultDir, "Preferences")
	prefs := map[string]any{}
	if raw, err := os.ReadFile(prefsPath); err == nil {
		_ = json.Unmarshal(raw, &prefs)
	}
	prefs["credentials_enable_service"] = false
	prefs["credentials_enable_autosignin"] = false
	prefs["translate"] = map[string]any{"enabled": false}
	pm, _ := prefs["profile"].(map[string]any)
	if pm == nil {
		pm = map[string]any{}
	}
	pm["password_manager_enabled"] = false
	pm["password_manager_leak_detection"] = false
	prefs["profile"] = pm
	if data, err := json.Marshal(prefs); err == nil {
		_ = os.WriteFile(prefsPath, data, 0o600)
	}
}

func launchChromiumApp(binPath, url, profileDir string) error {
	args := []string{"--app=" + url, "--window-size=1200,800", "--disable-save-password-bubble", "--disable-features=Translate"}
	if profileDir != "" {
		args = append(args, "--user-data-dir="+profileDir)
	}
	cmd := exec.Command(binPath, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("launch %s: %w", binPath, err)
	}
	_ = cmd.Process.Release()
	return nil
}

func startDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open default browser: %w", err)
	}
	_ = cmd.Process.Release()
	return nil
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}
