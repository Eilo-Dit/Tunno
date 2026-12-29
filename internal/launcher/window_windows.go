//go:build windows

package launcher

import (
	"os"
	"os/exec"
	"path/filepath"
)

func windowsChromiumCandidates() []string {
	bases := []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LocalAppData")}
	specs := []struct {
		exe string
		rel []string
	}{
		{"msedge.exe", []string{"Microsoft", "Edge", "Application", "msedge.exe"}},
		{"chrome.exe", []string{"Google", "Chrome", "Application", "chrome.exe"}},
		{"brave.exe", []string{"BraveSoftware", "Brave-Browser", "Application", "brave.exe"}},
	}
	var out []string
	for _, s := range specs {
		if p, err := exec.LookPath(s.exe); err == nil {
			out = append(out, p)
		}
		for _, base := range bases {
			if base != "" {
				out = append(out, filepath.Join(append([]string{base}, s.rel...)...))
			}
		}
	}
	return out
}

func openPlatform(url, profileDir string) (*LaunchResult, error) {
	for _, bin := range windowsChromiumCandidates() {
		if fileExists(bin) && launchChromiumApp(bin, url, profileDir) == nil {
			return &LaunchResult{Mode: "app", Browser: bin}, nil
		}
	}
	if err := startDetached("rundll32", "url.dll,FileProtocolHandler", url); err != nil {
		return nil, err
	}
	return &LaunchResult{Mode: "browser", Browser: "rundll32"}, nil
}
