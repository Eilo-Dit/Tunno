//go:build darwin

package launcher

var macChromiumCandidates = []string{
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
	"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	"/Applications/Arc.app/Contents/MacOS/Arc",
}

func openPlatform(url, profileDir string) (*LaunchResult, error) {
	for _, bin := range macChromiumCandidates {
		if fileExists(bin) && launchChromiumApp(bin, url, profileDir) == nil {
			return &LaunchResult{Mode: "app", Browser: bin}, nil
		}
	}
	if err := startDetached("open", url); err != nil {
		return nil, err
	}
	return &LaunchResult{
		Mode: "browser", Browser: "open",
		Note: "Opened in default browser. Tip: in Safari, use File -> Add to Dock to create a standalone PWA window.",
	}, nil
}
