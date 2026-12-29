//go:build linux

package launcher

import "os/exec"

func openPlatform(url, profileDir string) (*LaunchResult, error) {
	for _, name := range []string{"google-chrome", "chromium", "microsoft-edge", "brave-browser"} {
		if bin, err := exec.LookPath(name); err == nil && launchChromiumApp(bin, url, profileDir) == nil {
			return &LaunchResult{Mode: "app", Browser: bin}, nil
		}
	}
	if err := startDetached("xdg-open", url); err != nil {
		return nil, err
	}
	return &LaunchResult{Mode: "browser", Browser: "xdg-open"}, nil
}
