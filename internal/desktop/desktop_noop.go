//go:build !(darwin && cgo) && !windows

package desktop

import "context"

func supportedPlatform() bool {
	return false
}

func runPlatform(ctx context.Context, _ Config) {
	<-ctx.Done()
}

func showWindowPlatform() {}

func setThemePlatform(_ bool) {}

func setLanguagePlatform(_ string) {}

func quitPlatform() {}
